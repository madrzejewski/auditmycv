// Command runner is the analysis agent of a worker machine.
//
//	runner register     register this machine with the API (once), writes the token file
//	runner run          pull jobs and analyze PDFs in sandboxes, until stopped
//	runner start        register if needed, then run (containers: one command)
//	runner healthcheck  container health check (GET /healthz on RUNNER_METRICS_ADDR)
//
// Settings (environment):
//
//	RUNNER_API_URL             https://atscan.example (required)
//	RUNNER_TOKEN_FILE          /etc/atscan/runner.json
//	RUNNER_NAME                name shown to operators (default: hostname)
//	RUNNER_LABELS              key=value,key=value (e.g. zone=fr-par,driver=kata)
//	RUNNER_REGISTRATION_TOKEN  register only: the API's RUNNER_REGISTRATION_TOKEN
//	                           (or, self-hosting, read from ATSCAN_REGISTRATION_DIR)
//	RUNNER_SLOTS               parallel sandboxes (default 2)
//	RUNNER_POLL                idle poll interval (default 3s)
//	RUNNER_IMAGES              docker driver: engine images held here, comma-separated
//	RUNNER_VERSION_FILE        process driver: the installed engine's version (/opt/atscan/VERSION)
//	RUNNER_METRICS_ADDR        /metrics and /healthz listener (default :9103, empty: off)
//	CLAMAV_ADDR                SaaS: scan every PDF with clamd first (unix:///run/clamav/clamd.sock
//	                           or tcp://host:3310); empty: no scan
//	SANDBOX_DRIVER, SANDBOX_RUNTIME, SANDBOX_TIMEOUT, SANDBOX_MEMORY_MB, SANDBOX_COMMAND,
//	DOCKER_BIN                 (see .env.example)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"atscan/internal/antivirus"
	"atscan/internal/metrics"
	"atscan/internal/runner"
	"atscan/internal/runnerapi"
	"atscan/internal/sandbox"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

func list(key string) []string {
	var out []string
	for _, v := range strings.Split(os.Getenv(key), ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cmd := "run"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "register":
		err = register()
	case "run":
		err = run(log)
	case "start":
		if err = register(); err == nil {
			err = run(log)
		}
	case "healthcheck":
		err = metrics.Probe(metricsAddr(), "/healthz")
	default:
		err = errors.New("usage: runner [register|run|start|healthcheck]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "runner:", err)
		os.Exit(1)
	}
}

func register() error {
	api, tokenFile := os.Getenv("RUNNER_API_URL"), env("RUNNER_TOKEN_FILE", "/etc/atscan/runner.json")
	if _, err := os.Stat(tokenFile); err == nil && os.Getenv("RUNNER_FORCE_REGISTER") != "true" {
		fmt.Println("already registered:", tokenFile)
		return nil
	}
	regToken := os.Getenv("RUNNER_REGISTRATION_TOKEN")
	if dir := env("ATSCAN_REGISTRATION_DIR", os.Getenv("ATSCAN_SECRETS_DIR")); regToken == "" && dir != "" {
		// Self-hosting: the API generated it into its dedicated registration volume.
		for range 60 {
			if b, err := os.ReadFile(filepath.Join(dir, "runner_registration_token")); err == nil && len(b) > 32 {
				regToken = strings.TrimSpace(string(b))
				break
			}
			time.Sleep(time.Second)
		}
	}
	if api == "" || regToken == "" {
		return errors.New("RUNNER_API_URL and RUNNER_REGISTRATION_TOKEN are required")
	}
	host, _ := os.Hostname()
	labels := map[string]string{}
	for _, kv := range list("RUNNER_LABELS") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			labels[k] = v
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var err error
	var res *runnerapi.RegisterResponse
	for attempt := 0; ; attempt++ {
		// The API may still be starting (docker compose up starts everything at once).
		res, err = runner.Register(ctx, api, regToken, env("RUNNER_NAME", host), labels)
		if err == nil || attempt >= 20 || ctx.Err() != nil || strings.Contains(err.Error(), "status 4") {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(tokenFile), 0o700); err != nil {
		return err
	}
	data, _ := json.Marshal(map[string]string{"id": res.ID, "token": res.Token, "api_url": api})
	if err := os.WriteFile(tokenFile, data, 0o600); err != nil {
		return err
	}
	fmt.Println("registered as", res.ID, "->", tokenFile)
	return nil
}

func run(log *slog.Logger) error {
	api := os.Getenv("RUNNER_API_URL")
	token, err := runner.LoadToken(env("RUNNER_TOKEN_FILE", "/etc/atscan/runner.json"))
	if api == "" || err != nil {
		return fmt.Errorf("RUNNER_API_URL and a token file are required (run 'runner register' first): %w", err)
	}
	timeout, err := time.ParseDuration(env("SANDBOX_TIMEOUT", "60s"))
	if err != nil {
		return err
	}
	poll, err := time.ParseDuration(env("RUNNER_POLL", "3s"))
	if err != nil {
		return err
	}
	sc := sandbox.Config{
		Driver: env("SANDBOX_DRIVER", "docker"), Timeout: timeout, MemoryMB: envInt("SANDBOX_MEMORY_MB", 512),
		DockerBin: env("DOCKER_BIN", "docker"), Runtime: os.Getenv("SANDBOX_RUNTIME"), Command: os.Getenv("SANDBOX_COMMAND"),
	}
	sb, err := sandbox.New(sc)
	if err != nil {
		return err
	}
	var av *antivirus.ClamAV
	if addr := os.Getenv("CLAMAV_ADDR"); addr != "" {
		if av, err = antivirus.New(addr, 30*time.Second); err != nil {
			return err
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	r := runner.New(runner.Config{
		APIURL: api, Token: token, Slots: envInt("RUNNER_SLOTS", 2), Images: list("RUNNER_IMAGES"),
		Poll: poll, VersionFile: env("RUNNER_VERSION_FILE", "/opt/atscan/VERSION"),
		Antivirus: av,
	}, sb, sc.Driver, sc.DockerBin, log)
	metrics.Build("runner")
	metrics.RegisterRunner(av != nil)
	metrics.Serve(ctx, metricsAddr(), r.Health, log)
	return r.Run(ctx)
}

func metricsAddr() string {
	if v, ok := os.LookupEnv("RUNNER_METRICS_ADDR"); ok {
		return v
	}
	return ":9103"
}
