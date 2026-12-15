package mail

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"atscan/internal/config"
)

func TestSenderRequiresSMTPOutsideDevelopment(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	for _, env := range []string{"prod", "staging", ""} {
		sender, err := New(&config.Config{Env: env}, log)
		if err == nil || sender != nil || out.Len() != 0 {
			t.Fatalf("missing SMTP accepted in %q", env)
		}
	}
	sender, err := New(&config.Config{Env: "dev"}, log)
	if err != nil {
		t.Fatal(err)
	}
	if err = sender.Send(context.Background(), "test@example.invalid", "test", "development marker"); err != nil || !strings.Contains(out.String(), "development marker") {
		t.Fatalf("development mail unavailable: %v", err)
	}
	sender, err = New(&config.Config{Env: "prod", SMTP: config.SMTP{Host: "mail.example.invalid"}}, log)
	if _, ok := sender.(*smtpSender); err != nil || !ok {
		t.Fatalf("production SMTP unavailable: %v", err)
	}
}

func TestControlPlaneRequiresMailBeforeMigration(t *testing.T) {
	t.Setenv("ATSCAN_ENV", "prod")
	t.Setenv("SMTP_HOST", " ")
	t.Setenv("ATSCAN_SECRETS_DIR", "")
	if _, err := config.Load(); err == nil || !strings.Contains(err.Error(), "SMTP_HOST") {
		t.Fatal("control plane accepted an upgrade without email recovery")
	}
}
