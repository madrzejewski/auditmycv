package sandbox

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestProcessTimeoutKillsTheGroup(t *testing.T) {
	// The child forks a grandchild: the whole group must go.
	p := &Process{Command: []string{"sh", "-c", "sleep 30 & sleep 30"}, Timeout: 300 * time.Millisecond}
	start := time.Now()
	_, err := p.Run(context.Background(), Job{PDF: []byte("%PDF")})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("want ErrTimeout, got %v", err)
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
