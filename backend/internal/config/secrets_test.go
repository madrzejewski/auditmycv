package config

import (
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
	c2, err := Load()
	if err != nil || string(c2.StorageKey) != string(c.StorageKey) {
		t.Fatal("second start must read the same keys")
	}
}
