package config

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestSecretFileCreatedOnceUnderRace(t *testing.T) {
	dir := t.TempDir()
	var wg sync.WaitGroup
	got := make([]string, 16)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := SecretFile(dir, "IP_HASH_KEY", randomKey)
			if err != nil {
				t.Error(err)
			}
			got[i] = v
		}()
	}
	wg.Wait()
	for _, v := range got {
		if v == "" || v != got[0] {
			t.Fatalf("processes disagree on the secret: %q vs %q", v, got[0])
		}
	}
	again, _ := SecretFile(dir, "IP_HASH_KEY", randomKey)
	if again != got[0] {
		t.Fatal("secret changed on second read")
	}
}

func TestLoadGeneratesMissingKeys(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ATSCAN_SECRETS_DIR", dir)
	registration := t.TempDir()
	t.Setenv("ATSCAN_REGISTRATION_DIR", registration)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("IP_HASH_KEY", "")
	t.Setenv("STORAGE_KEY", "")
	t.Setenv("RUNNER_REGISTRATION_TOKEN", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.IPHashKey) != 32 || len(c.StorageKey) != 32 || len(c.RunnerRegistrationToken) != 64 {
		t.Fatalf("keys not generated: %d %d %d", len(c.IPHashKey), len(c.StorageKey), len(c.RunnerRegistrationToken))
	}
	entries, err := os.ReadDir(registration)
	if err != nil || len(entries) != 1 || entries[0].Name() != "runner_registration_token" {
		t.Fatalf("unexpected registration volume contents: %v, %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "runner_registration_token")); !os.IsNotExist(err) {
		t.Fatal("registration credential was written to the control-key volume")
	}
	c2, err := Load()
	if err != nil || string(c2.StorageKey) != string(c.StorageKey) {
		t.Fatal("second start must read the same keys")
	}
}

func TestRegistrationVolumeKeepsExistingCredential(t *testing.T) {
	control, registration := t.TempDir(), t.TempDir()
	t.Setenv("ATSCAN_SECRETS_DIR", control)
	t.Setenv("ATSCAN_REGISTRATION_DIR", registration)
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("RUNNER_REGISTRATION_TOKEN", "")
	t.Setenv("IP_HASH_KEY", "")
	t.Setenv("STORAGE_KEY", "")
	token, err := SecretFile(control, "RUNNER_REGISTRATION_TOKEN", randomToken)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	shared, err := os.ReadFile(filepath.Join(registration, "runner_registration_token"))
	if err != nil || cfg.RunnerRegistrationToken != token || string(shared) != token+"\n" {
		t.Fatal("old registration credential did not migrate")
	}
}
