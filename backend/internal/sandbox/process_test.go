package sandbox

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestProcessTimeoutKillsTheGroup(t *testing.T) {
	// A timeout must remove files left by the child and stop every grandchild.
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	p := &Process{Command: []string{"sh", "-c", "touch sample.pdf && sleep 30 & sleep 30"}, Timeout: 300 * time.Millisecond}
	start := time.Now()
	_, err := p.Run(context.Background(), Job{PDF: []byte("%PDF")})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("want ErrTimeout, got %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files after timeout: %v, %v", entries, err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("timeout did not kill the process group")
	}
}

func TestProcessKilledIsTooComplex(t *testing.T) {
	p := &Process{Command: []string{"sh", "-c", "kill -9 $$"}, Timeout: 5 * time.Second}
	if _, err := p.Run(context.Background(), Job{PDF: []byte("%PDF")}); !errors.Is(err, ErrTooComplex) {
		t.Fatalf("want ErrTooComplex, got %v", err)
	}
}

func TestProcessFailure(t *testing.T) {
	p := &Process{Command: []string{"sh", "-c", "echo boom >&2; exit 3"}, Timeout: 5 * time.Second}
	_, err := p.Run(context.Background(), Job{PDF: []byte("%PDF")})
	if err == nil || errors.Is(err, ErrTooComplex) || errors.Is(err, ErrTimeout) {
		t.Fatalf("want a plain error, got %v", err)
	}
}
