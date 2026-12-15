// Package config reads the settings of every binary from the environment
// (twelve-factor). Secrets never have a default; missing ones fail at start.
package config

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env         string // "dev" or "prod"
	HTTPAddr    string
	PublicURL   string // https://atscan.example, no trailing slash
	DatabaseURL string

	// QuotasDisabled lifts every daily limit (scans, AI, shares). For local
	// testing only: refused when ATSCAN_ENV=prod.
	QuotasDisabled bool

	// Runners: the token a new runner presents to register, and (dev only)
	// whether engines reported by runners are published automatically.
	RunnerRegistrationToken string
	AutoPublishEngines      bool

	// MetricsAddr is the private listener of /metrics and /healthz (empty: off).
	MetricsAddr string

	// AntivirusRequired: every PDF must have been scanned by a runner's ClamAV
	// before analysis (SaaS). Runners without an antivirus get no job.
	AntivirusRequired bool

	// Keyed hash of client IPs (anonymous quotas) and encryption of stored PDFs.
	IPHashKey      []byte
	StorageKey     []byte // 32 bytes, AES-256-GCM
	StorageDir     string
	TrustedProxies []netip.Prefix

	Limits Limits

	AI   AI
	SMTP SMTP
}

// Limits are the security caps, enforced on the host and again in the sandbox.
type Limits struct {
	MaxUploadBytes int64
	MaxPages       int
	MaxChars       int // characters of text kept from the PDF
	MaxJobChars    int // characters of a pasted job ad
	Retention      time.Duration
}

type AI struct {
	APIKey           string
	Model            string
	MaxInputChars    int
	DailyTokenBudget int64 // all users together, input+output
}

type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

func Load() (*Config, error) {
	var errs []error
	req := func(key string) string {
		v := os.Getenv(key)
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", key))
		}
		return v
	}
	c := &Config{
		Env:                     env("ATSCAN_ENV", "dev"),
		HTTPAddr:                env("HTTP_ADDR", ":8080"),
		PublicURL:               strings.TrimRight(env("PUBLIC_URL", "http://localhost:8080"), "/"),
		DatabaseURL:             req("DATABASE_URL"),
		QuotasDisabled:          os.Getenv("DISABLE_QUOTAS") == "true",
		RunnerRegistrationToken: os.Getenv("RUNNER_REGISTRATION_TOKEN"),
		AutoPublishEngines:      os.Getenv("AUTO_PUBLISH_ENGINES") == "true",
		MetricsAddr:             env("METRICS_ADDR", ":9101"),
		AntivirusRequired:       os.Getenv("ANTIVIRUS_REQUIRED") == "true",
		StorageDir:              env("STORAGE_DIR", "/var/lib/atscan/uploads"),
		Limits: Limits{
			MaxUploadBytes: int64(envInt("MAX_UPLOAD_BYTES", 5<<20)),
			MaxPages:       envInt("MAX_PAGES", 10),
			MaxChars:       envInt("MAX_CHARS", 60_000),
			MaxJobChars:    envInt("MAX_JOB_CHARS", 15_000),
			Retention:      envDuration("RETENTION", 7*24*time.Hour),
		},
		AI: AI{
			APIKey:           os.Getenv("ANTHROPIC_API_KEY"),
			Model:            env("AI_MODEL", "claude-opus-5-5"),
			MaxInputChars:    envInt("AI_MAX_INPUT_CHARS", 20_000),
			DailyTokenBudget: int64(envInt("AI_DAILY_TOKEN_BUDGET", 5_000_000)),
		},
		SMTP: SMTP{
			Host:     os.Getenv("SMTP_HOST"),
			Port:     envInt("SMTP_PORT", 587),
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     env("SMTP_FROM", "AuditMyCV <no-reply@localhost>"),
		},
	}

	// Self-hosting: keys left empty are generated once into ATSCAN_SECRETS_DIR
	// (a volume shared by the API and the worker) and read back afterwards.
	if dir := os.Getenv("ATSCAN_SECRETS_DIR"); dir != "" {
		for _, k := range []struct {
			name string
			gen  func() string
		}{
			{"IP_HASH_KEY", randomKey}, {"STORAGE_KEY", randomKey}, {"RUNNER_REGISTRATION_TOKEN", randomToken},
		} {
			if os.Getenv(k.name) != "" {
				continue
			}
			v, err := SecretFile(dir, k.name, k.gen)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			_ = os.Setenv(k.name, v)
			if k.name == "RUNNER_REGISTRATION_TOKEN" {
				c.RunnerRegistrationToken = v
			}
		}
	}
	c.IPHashKey = decodeKey(req("IP_HASH_KEY"), 32, "IP_HASH_KEY", &errs)
	c.StorageKey = decodeKey(req("STORAGE_KEY"), 32, "STORAGE_KEY", &errs)
	for _, cidr := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if cidr = strings.TrimSpace(cidr); cidr == "" {
			continue
		}
		p, err := netip.ParsePrefix(cidr)
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %w", err))
			continue
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	if c.AutoPublishEngines && c.Prod() {
		errs = append(errs, errors.New("AUTO_PUBLISH_ENGINES=true is refused when ATSCAN_ENV=prod: publish engines explicitly"))
	}
	if t := c.RunnerRegistrationToken; t != "" && len(t) < 32 {
		errs = append(errs, errors.New("RUNNER_REGISTRATION_TOKEN must be at least 32 characters"))
	}
	if c.QuotasDisabled && c.Prod() {
		errs = append(errs, errors.New("DISABLE_QUOTAS=true is refused when ATSCAN_ENV=prod"))
	}
	if c.Limits.MaxPages < 1 || c.Limits.MaxPages > 50 {
		errs = append(errs, errors.New("MAX_PAGES must be between 1 and 50"))
	}
	return c, errors.Join(errs...)
}

func (c *Config) Prod() bool      { return c.Env == "prod" }
func (c *Config) AIEnabled() bool { return c.AI.APIKey != "" }

// SecretFile returns the secret stored in dir/name, creating it with gen
// the first time. Safe when several processes start together: the file is
// created exclusively, written to a temporary name and renamed.
func SecretFile(dir, name string, gen func() string) (string, error) {
	path := filepath.Join(dir, strings.ToLower(name))
	for range 50 {
		if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) > 0 {
			return strings.TrimSpace(string(b)), nil
		}
		tmp := path + ".new"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			if st, e := os.Stat(tmp); e == nil && time.Since(st.ModTime()) > 10*time.Second {
				_ = os.Remove(tmp) // left by a crash
			}
			time.Sleep(100 * time.Millisecond) // another process is writing it
			continue
		}
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		_, werr := f.WriteString(gen() + "\n")
		cerr := f.Close()
		if werr == nil && cerr == nil {
			if err := os.Link(tmp, path); err != nil && !errors.Is(err, os.ErrExist) {
				_ = os.Remove(tmp)
				return "", fmt.Errorf("%s: %w", name, err)
			}
		}
		_ = os.Remove(tmp)
	}
	return "", fmt.Errorf("%s: could not read or create %s", name, path)
}

func randomKey() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func decodeKey(v string, size int, name string, errs *[]error) []byte {
	if v == "" {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(v)
	if err != nil || len(key) != size {
		*errs = append(*errs, fmt.Errorf("%s must be %d random bytes in base64 (openssl rand -base64 %d)", name, size, size))
	}
	return key
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil {
		return v
	}
	return def
}

func envDuration(key string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(key)); err == nil {
		return v
	}
	return def
}
