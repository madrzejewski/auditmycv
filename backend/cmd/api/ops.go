package main

// Operator commands for maintenance and heavy or sensitive operations, run
// on the server (docker compose exec api api …). Each action that changes
// something is written to the audit log, with "cli:<system user>" as actor.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"strconv"
	"strings"
	"time"

	"atscan/internal/auth"
	"atscan/internal/config"
	"atscan/internal/maint"
	"atscan/internal/storage"
	"atscan/internal/store"
)

const opsUsage = `usage:
  api users list [QUERY]                   accounts (email contains QUERY)
  api users show EMAIL|ID                  account, scans and last audit entries
  api users export EMAIL|ID [FILE]         everything stored about it, as JSON (GDPR); stdout by default
  api users delete EMAIL --confirm EMAIL   delete the account, its scans and PDFs
  api users set-email EMAIL NEW_EMAIL      change the address (to verify again; sessions end)
  api users set-password EMAIL [PASSWORD]  set a password (random one printed if omitted; sessions end)
  api users revoke EMAIL                   log the account out everywhere
  api runs list [queued|running|failed|done|stuck] [LIMIT]
  api runs requeue RUN_ID                  run again (fresh attempts)
  api runs cancel RUN_ID                   give up a queued or running run
  api runs requeue-stuck [MINUTES]         requeue runs waiting or leased for too long (default 5)
  api purge                                housekeeping now: expired scans, orphan files and scans,
                                           stuck runs, old sessions/tokens/captchas, audit > 1 year
  api audit [-user EMAIL|ID] [-ip IP] [-action PREFIX] [-target ID] [-limit N]`

type ops struct {
	ctx   context.Context
	cfg   *config.Config
	st    *store.Store
	files *storage.Store
	log   *slog.Logger
	out   *json.Encoder
	actor string
}

func runOps(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx, cfg.Limits.Retention); err != nil {
		return err
	}
	files, err := storage.New(cfg.StorageDir, cfg.StorageKey)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	actor := "cli"
	if u, err := user.Current(); err == nil {
		actor = "cli:" + u.Username
	}
	o := &ops{ctx: ctx, cfg: cfg, st: st, files: files, log: slog.New(slog.NewTextHandler(os.Stderr, nil)), out: enc, actor: actor}
	switch args[0] {
	case "users":
		return o.users(args[1:])
	case "runs":
		return o.runs(args[1:])
	case "purge":
		return o.purge()
	case "audit":
		return o.audit(args[1:])
	}
	return errors.New(opsUsage)
}

func (o *ops) record(action, userID, target string, details map[string]any) {
	e := store.AuditEntry{Action: action, ActorEmail: &o.actor}
	if userID != "" {
		e.UserID = &userID
	}
	if target != "" {
		e.Target = &target
	}
	if details != nil {
		e.Details, _ = json.Marshal(details)
	}
	if err := o.st.Audit(o.ctx, e); err != nil {
		fmt.Fprintln(os.Stderr, "warning: audit log:", err)
	}
}

// account finds an account by email or id.
func (o *ops) account(ref string) (*store.User, error) {
	if ref == "" {
		return nil, errors.New(opsUsage)
	}
	var u *store.User
	var err error
	if strings.Contains(ref, "@") {
		u, err = o.st.UserByEmail(o.ctx, strings.ToLower(strings.TrimSpace(ref)))
	} else {
		u, err = o.st.UserByID(o.ctx, ref)
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, fmt.Errorf("no account %q", ref)
	}
	return u, err
}

func at(args []string, i int) string {
	if i < len(args) {
		return args[i]
	}
	return ""
}

func (o *ops) users(args []string) error {
	switch at(args, 0) {
	case "list":
		list, err := o.st.AdminUsers(o.ctx, at(args, 1), 200)
		if err != nil {
			return err
		}
		for _, u := range list {
			flags := ""
			if u.Admin {
				flags += " admin"
			}
			if !u.Verified {
				flags += " unverified"
			}
			fmt.Printf("%s  %-40s  %3d scans  %s%s\n", u.ID, u.Email, u.Scans, u.CreatedAt.Format("2006-01-02"), flags)
		}
		return nil
	case "show":
		u, err := o.account(at(args, 1))
		if err != nil {
			return err
		}
		au, err := o.st.AdminUser(o.ctx, u.ID)
		if err != nil {
			return err
		}
		entries, _ := o.st.AuditLog(o.ctx, store.AuditFilter{UserID: u.ID, Limit: 20})
		return o.out.Encode(map[string]any{"user": au, "audit": entries})
	case "export":
		u, err := o.account(at(args, 1))
		if err != nil {
			return err
		}
		data, err := o.st.ExportUser(o.ctx, u.ID)
		if err != nil {
			return err
		}
		var w io.Writer = os.Stdout
		if file := at(args, 2); file != "" {
			f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			defer f.Close()
			w = f
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(data); err != nil {
			return err
		}
		o.record("admin_user_export", u.ID, "", nil)
		return nil
	case "delete":
		u, err := o.account(at(args, 1))
		if err != nil {
			return err
		}
		fs := flag.NewFlagSet("users delete", flag.ContinueOnError)
		confirm := fs.String("confirm", "", "the account's email, again")
		if err := fs.Parse(args[min(2, len(args)):]); err != nil {
			return err
		}
		if !strings.EqualFold(*confirm, u.Email) {
			return fmt.Errorf("refused: repeat the address with --confirm %s", u.Email)
		}
		if err := maint.DeleteAccount(o.ctx, o.st, o.files, u); err != nil {
			return err
		}
		o.record("admin_user_delete", u.ID, "", map[string]any{"email": u.Email})
		fmt.Println("deleted", u.Email)
		return nil
	case "set-email":
		u, err := o.account(at(args, 1))
		if err != nil {
			return err
		}
		email, err := auth.NormalizeEmail(at(args, 2))
		if err != nil {
			return err
		}
		if err := o.st.SetEmail(o.ctx, u, email); err != nil {
			return err
		}
		o.record("admin_user_email", u.ID, "", map[string]any{"from": u.Email, "to": email})
		fmt.Println("email changed:", u.Email, "->", email, "(to verify again: the user can request a login link)")
		return nil
	case "set-password":
		u, err := o.account(at(args, 1))
		if err != nil {
			return err
		}
		pw := at(args, 2)
		if pw == "" {
			pw = auth.RandomToken()[:20]
		}
		hash, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		if !u.Verified() {
			return errors.New("confirm the email address before setting a password")
		}
		if _, err := o.st.SetPassword(o.ctx, u, hash); err != nil {
			return err
		}
		o.record("admin_user_password", u.ID, "", nil)
		fmt.Println("password set for", u.Email)
		if at(args, 2) == "" {
			fmt.Println("password:", pw)
		}
		return nil
	case "revoke":
		u, err := o.account(at(args, 1))
		if err != nil {
			return err
		}
		if _, err := o.st.RevokeSessions(o.ctx, u.ID); err != nil {
			return err
		}
		o.record("admin_user_revoke", u.ID, "", nil)
		fmt.Println("sessions revoked for", u.Email)
		return nil
	}
	return errors.New(opsUsage)
}

func (o *ops) runs(args []string) error {
	switch at(args, 0) {
	case "list":
		limit, _ := strconv.Atoi(at(args, 2))
		runs, err := o.st.AdminRuns(o.ctx, at(args, 1), "", limit)
		if err != nil {
			return err
		}
		for _, r := range runs {
			who := "anonymous"
			if r.UserEmail != nil {
				who = *r.UserEmail
			}
			fmt.Printf("%s  %-8s %-14s att=%d  %s  scan_ref=%s  %s  %s\n", r.ID, r.Status, deref(r.ErrorCode), r.Attempts,
				r.CreatedAt.Format(time.DateTime), store.ScanAuditTarget(r.ScanID), deref(r.RunnerName), who)
		}
		return nil
	case "requeue":
		id := at(args, 1)
		run, _, err := o.st.AdminRunDetail(o.ctx, id)
		if err != nil {
			return fmt.Errorf("no run %q", id)
		}
		if !o.files.Exists(run.ScanID) {
			return errors.New("the PDF is no longer stored: cannot run again")
		}
		if _, err := o.st.RequeueRun(o.ctx, id); err != nil {
			return errors.New("run already done")
		}
		o.record("admin_run_requeue", deref(run.UserID), id, nil)
		fmt.Println("requeued", id)
		return nil
	case "cancel":
		id := at(args, 1)
		run, _, err := o.st.AdminRunDetail(o.ctx, id)
		if err != nil {
			return fmt.Errorf("no run %q", id)
		}
		if err := o.st.CancelRun(o.ctx, id); err != nil {
			return errors.New("run is neither queued nor running")
		}
		o.record("admin_run_cancel", deref(run.UserID), id, nil)
		fmt.Println("cancelled", id)
		return nil
	case "requeue-stuck":
		minutes := 5
		if v := at(args, 1); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return errors.New("MINUTES must be a positive number")
			}
			minutes = n
		}
		n, err := o.st.RequeueStuck(o.ctx, time.Duration(minutes)*time.Minute)
		if err != nil {
			return err
		}
		o.record("admin_runs_requeue_stuck", "", "", map[string]any{"requeued": n, "minutes": minutes})
		fmt.Println("requeued", n, "runs")
		return nil
	}
	return errors.New(opsUsage)
}

func (o *ops) purge() error {
	rep, err := maint.Housekeep(o.ctx, o.st, o.files, o.log)
	if err != nil {
		return err
	}
	o.record("admin_purge", "", "", map[string]any{"report": rep})
	return o.out.Encode(rep)
}

func (o *ops) audit(args []string) error {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	userRef := fs.String("user", "", "account email or id")
	ip := fs.String("ip", "", "IP address")
	action := fs.String("action", "", "action prefix (login, upload, admin_…)")
	target := fs.String("target", "", "scan, run or runner id")
	limit := fs.Int("limit", 100, "entries")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f := store.AuditFilter{IP: *ip, Action: *action, Target: *target, Limit: *limit}
	if *userRef != "" {
		u, err := o.account(*userRef)
		if err != nil {
			// A deleted account: its id still matches its entries.
			if strings.Contains(*userRef, "@") {
				return err
			}
			f.UserID = *userRef
		} else {
			f.UserID = u.ID
		}
	}
	entries, err := o.st.AuditLog(o.ctx, f)
	if err != nil {
		return err
	}
	for _, e := range entries {
		fmt.Printf("%s  %-24s %-15s actor=%s user=%s target=%s %s\n", e.CreatedAt.Format(time.DateTime), e.Action,
			deref(e.IP), deref(e.ActorEmail), deref(e.UserID), deref(e.Target), string(e.Details))
	}
	return nil
}

func deref(p *string) string {
	if p == nil {
		return "-"
	}
	return *p
}
