package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Work in a fresh schema so we can exercise the upgrade with old data present.
func TestRetentionAndAuditUpgrade(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	st := newTestStore(t, ctx)
	var err error
	goose.SetBaseFS(migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDBFromPool(st.Pool)
	err = goose.UpToContext(ctx, db, "migrations", 2)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}

	const lifetime = 31 * time.Hour
	var owner string
	if err := st.Pool.QueryRow(ctx, `INSERT INTO users (email) VALUES ('owner@example.invalid') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	project, err := st.CreateProject(ctx, owner, "Example")
	if err != nil {
		t.Fatal(err)
	}
	newScan := func() string {
		t.Helper()
		id, err := st.CreateScan(ctx, NewScan{UserID: &owner, ProjectID: &project.ID, Filename: "cv.pdf", FileSHA256: make([]byte, 32), Retention: lifetime, TermsAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Pool.Exec(ctx, `UPDATE scans SET status='done' WHERE id=$1`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	checkExpiry := func(id string, wantDeadline bool) {
		t.Helper()
		sc, err := st.ScanByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sc.ExpiresAt == nil && wantDeadline || sc.ExpiresAt != nil && (!wantDeadline || !sc.ExpiresAt.Equal(sc.CreatedAt.Add(lifetime))) {
			t.Fatalf("unexpected expiry %v; created %v; finite=%v", sc.ExpiresAt, sc.CreatedAt, wantDeadline)
		}
	}
	orphan := newScan()
	if _, err := st.Pool.Exec(ctx, `UPDATE scans SET expires_at=NULL WHERE id=$1`, orphan); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `INSERT INTO audit_log(action,target) VALUES('upload',$1)`, orphan); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `INSERT INTO audit_log(action,details) VALUES('admin_run_cancel',jsonb_build_object('scan',$1::text))`, orphan); err != nil {
		t.Fatal(err)
	}
	// A historical standalone "keep" also needs repairing if it still has a deadline.
	var legacyKept string
	if err := st.Pool.QueryRow(ctx, `INSERT INTO scans (user_id, filename,file_sha256,file_size,keep,expires_at)
  VALUES ($1,'kept.pdf','test',1,true,now()) RETURNING id`, owner).Scan(&legacyKept); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(ctx, lifetime); err != nil {
		t.Fatal(err)
	}
	checkExpiry(orphan, true)
	checkExpiry(legacyKept, false)
	events, err := st.AuditLog(ctx, AuditFilter{Target: orphan})
	if err != nil || len(events) != 1 || events[0].Target == nil || *events[0].Target != ScanAuditTarget(orphan) {
		t.Fatalf("historical audit reference unavailable: %v", err)
	}
	if err := st.Audit(ctx, AuditEntry{Action: "scan_delete", Target: &orphan}); err != nil {
		t.Fatal(err)
	}
	events, err = st.AuditLog(ctx, AuditFilter{Target: orphan, Action: "scan_delete"})
	if err != nil || len(events) != 1 || events[0].Target == nil || *events[0].Target != ScanAuditTarget(orphan) {
		t.Fatalf("new scan event contains wrong reference: %v", err)
	}
	events, err = st.AuditLog(ctx, AuditFilter{Action: "admin_run_cancel"})
	if err != nil || len(events) != 1 || strings.Contains(string(events[0].Details), orphan) {
		t.Fatalf("historical run details contain a scan ID: %v", err)
	}

	shared, other, kept := newScan(), newScan(), newScan()
	slug := "shared"
	if err := st.SetShare(ctx, shared, owner, &slug, lifetime); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKeep(ctx, kept, owner, true, lifetime); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKeep(ctx, other, owner, false, lifetime); err != nil {
		t.Fatal(err)
	}
	checkExpiry(other, false)
	if err := st.DeleteScan(ctx, shared, Owner{}, lifetime); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-owner delete returned %v", err)
	}
	checkExpiry(other, false)
	if err := st.DeleteScan(ctx, shared, Owner{UserID: owner}, lifetime); err != nil {
		t.Fatal(err)
	}
	checkExpiry(other, true)
	checkExpiry(kept, false)

	// Two simultaneous changes of the last shares must both observe their
	// committed predecessor and leave the sibling at its original deadline.
	for range 4 {
		one, two := newScan(), newScan()
		if err := st.SetShare(ctx, one, owner, &one, lifetime); err != nil {
			t.Fatal(err)
		}
		if err := st.SetShare(ctx, two, owner, &two, lifetime); err != nil {
			t.Fatal(err)
		}
		checkExpiry(other, false)
		start := make(chan struct{})
		done := make(chan error, 2)
		go func() { <-start; done <- st.DeleteScan(ctx, one, Owner{UserID: owner}, lifetime) }()
		go func() { <-start; done <- st.SetShare(ctx, two, owner, nil, lifetime) }()
		close(start)
		for range 2 {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		checkExpiry(other, true)
	}

	// Detaching a sibling, then removing the project, restores its members'
	// individual rules. Expired ordinary reports can now be purged.
	last := newScan()
	if err := st.SetShare(ctx, last, owner, &last, lifetime); err != nil {
		t.Fatal(err)
	}
	if err := st.MoveScan(ctx, orphan, owner, nil, lifetime); err != nil {
		t.Fatal(err)
	}
	checkExpiry(orphan, true)
	checkExpiry(other, false)
	if _, err := st.Pool.Exec(ctx, `UPDATE scans SET created_at=now()-interval '3 days' WHERE id=$1`, other); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteProject(ctx, project.ID, owner, lifetime); err != nil {
		t.Fatal(err)
	}
	checkExpiry(other, true)
	checkExpiry(kept, false)
	checkExpiry(last, false)
	purged, err := st.PurgeExpired(ctx)
	if err != nil || len(purged) != 1 || purged[0] != other {
		t.Fatalf("purge removed incorrect reports: %v %v", purged, err)
	}
}
