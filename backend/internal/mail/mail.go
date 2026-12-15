// Package mail sends the few transactional emails (verification, magic
// link). Without SMTP settings, emails are logged instead (development).
package mail

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"atscan/internal/config"
)

type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

func New(cfg *config.Config, log *slog.Logger) (Sender, error) {
	if err := cfg.ValidateMail(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.SMTP.Host) == "" {
		return logSender{log: log}, nil
	}
	return &smtpSender{cfg: cfg.SMTP}, nil
}

type logSender struct{ log *slog.Logger }

func (l logSender) Send(_ context.Context, to, subject, body string) error {
	l.log.Info("email (SMTP not configured)", "to", to, "subject", subject, "body", body)
	return nil
}

type smtpSender struct{ cfg config.SMTP }

func (s *smtpSender) Send(_ context.Context, to, subject, body string) error {
	if strings.ContainsAny(to, "\r\n") {
		return fmt.Errorf("mail: invalid recipient")
	}
	msg := strings.Join([]string{
		"From: " + s.cfg.From,
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"Content-Transfer-Encoding: 8bit",
		"Auto-Submitted: auto-generated",
		"", body,
	}, "\r\n")
	var auth smtp.Auth
	if s.cfg.Username != "" {
		auth = smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)
	}
	from := s.cfg.From
	if i := strings.LastIndex(from, "<"); i >= 0 {
		from = strings.Trim(from[i:], "<>")
	}
	// net/smtp uses STARTTLS when the server offers it, and refuses PLAIN
	// auth over an unencrypted connection to a remote host.
	return smtp.SendMail(s.cfg.Host+":"+strconv.Itoa(s.cfg.Port), auth, from, []string{to}, []byte(msg))
}
