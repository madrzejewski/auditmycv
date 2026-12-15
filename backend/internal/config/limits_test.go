package config

import (
	"strings"
	"testing"
)

func TestLoadAnalysisLimits(t *testing.T) {
	t.Setenv("ATSCAN_ENV", "dev")
	t.Setenv("ATSCAN_SECRETS_DIR", "")
	t.Setenv("DATABASE_URL", "postgres://test")
	t.Setenv("IP_HASH_KEY", randomKey())
	t.Setenv("STORAGE_KEY", randomKey())
	for _, tc := range []struct {
		name, pages, chars, invalid string
		wantPages, wantChars        int
	}{
		{"defaults", "", "", "", 10, 60000},
		{"minimum", "1", "1", "", 1, 1},
		{"maximum", "50", "2097152", "", 50, 2097152},
		{"too many pages", "51", "60000", "MAX_PAGES", 0, 0},
		{"empty page budget", "0", "60000", "MAX_PAGES", 0, 0},
		{"too much text", "10", "2097153", "MAX_CHARS", 0, 0},
		{"empty text budget", "10", "0", "MAX_CHARS", 0, 0},
		{"malformed text budget", "10", "many", "MAX_CHARS", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("MAX_PAGES", tc.pages)
			t.Setenv("MAX_CHARS", tc.chars)
			cfg, err := Load()
			if tc.invalid != "" {
				if err == nil || !strings.Contains(err.Error(), tc.invalid) {
					t.Fatalf("expected error naming %s, got %v", tc.invalid, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Limits.MaxPages != tc.wantPages || cfg.Limits.MaxChars != tc.wantChars {
				t.Fatalf("unexpected limits: %+v", cfg.Limits)
			}
		})
	}
}
