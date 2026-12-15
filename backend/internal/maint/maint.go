// Package maint holds the maintenance operations shared by the background
// housekeeping job, the admin API and the admin commands (cmd/api): purge,
// account deletion.
package maint

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"atscan/internal/storage"
	"atscan/internal/store"
)

// Report says what a housekeeping pass did.
type Report struct {
	RequeuedRuns int64 `json:"requeued_runs"` // runs whose runner vanished, back in the queue
	FailedRuns   int64 `json:"failed_runs"`   // the same, out of attempts
	OrphanScans  int   `json:"orphan_scans"`  // scans with no run, requeued or failed
	PurgedScans  int   `json:"purged_scans"`  // expired scans deleted with their PDF
	OrphanFiles  int   `json:"orphan_files"`  // PDFs no scan needs any more
}

// Housekeep runs one maintenance pass: stuck runs, orphan scans, expired
// scans, orphan files, then old sessions, tokens, counters, captchas and
// audit entries past their retention. Safe to run at any time, and twice.
func Housekeep(ctx context.Context, st *store.Store, files *storage.Store, log *slog.Logger) (Report, error) {
	var rep Report
	var err error
	// 3 attempts, then the PDF is considered hostile.
	if rep.RequeuedRuns, rep.FailedRuns, err = st.RequeueExpired(ctx, 3); err != nil {
		return rep, err
	}
	// Before the sweep of orphan files.
	orphans, err := st.OrphanScans(ctx, 2*time.Minute)
	if err != nil {
		return rep, err
	}
	rep.OrphanScans = len(orphans)
	for _, id := range orphans {
		if files.Exists(id) {
			if _, err := st.QueueRun(ctx, id); err != nil {
				log.Warn("requeue orphan scan", "scan_ref", store.ScanAuditTarget(id), "error_type", fmt.Sprintf("%T", err))
			}
		} else {
			_ = st.FailScan(ctx, id, "file_missing")
		}
	}
	ids, err := st.PurgeExpired(ctx)
	if err != nil {
		return rep, err
	}
	rep.PurgedScans = len(ids)
	for _, id := range ids {
		_ = files.Delete(id)
	}
	rep.OrphanFiles, _ = files.Sweep(func(id string) bool { return st.PDFWanted(ctx, id) })
	if err := st.PurgeHousekeeping(ctx); err != nil {
		return rep, err
	}
	return rep, st.PurgeCaptcha(ctx)
}

// DeleteAccount removes an account and everything attached: PDFs on disk,
// scans, projects, sessions, tokens. The audit log keeps its entries about
// the account.
func DeleteAccount(ctx context.Context, st *store.Store, files *storage.Store, u *store.User) error {
	ids, _ := st.UserScanIDs(ctx, u.ID)
	for _, id := range ids {
		_ = files.Delete(id)
	}
	return st.DeleteUser(ctx, u.ID)
}
