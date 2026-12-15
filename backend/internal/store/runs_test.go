package store

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Each PostgreSQL regression uses a disposable schema in the test database.
func newTestStore(t *testing.T, ctx context.Context) *Store {
	t.Helper()
	rawURL := os.Getenv("TEST_DATABASE_URL")
	if rawURL == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable PostgreSQL database")
	}

	conn, err := pgx.Connect(ctx, rawURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	schema := pgx.Identifier{fmt.Sprintf("store_test_%d", time.Now().UnixNano())}.Sanitize()
	if _, err = conn.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS citext WITH SCHEMA public"); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema+",public")
	u.RawQuery = q.Encode()
	st, err := Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func TestLeaseExpiryAndGeneration(t *testing.T) {
	ctx := t.Context()
	st := newTestStore(t, ctx)
	if err := st.Migrate(ctx, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	const version = "1.0.0"
	if err := st.PublishEngine(ctx, version, "test-engine", ""); err != nil {
		t.Fatal(err)
	}
	rn, err := st.CreateRunner(ctx, "sample", []byte("{}"), "test-runner")
	if err != nil {
		t.Fatal(err)
	}
	scan, err := st.CreateScan(ctx, NewScan{Filename: "sample.pdf", FileSHA256: make([]byte, 32), Retention: time.Hour, TermsAt: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.QueueRun(ctx, scan)
	if err != nil {
		t.Fatal(err)
	}
	claim := func() *Run {
		t.Helper()
		run, err := st.ClaimRun(ctx, rn.ID, []string{version}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if run.LeaseID == nil || *run.LeaseID == run.ID {
			t.Fatal("missing generation ID")
		}
		return run
	}
	rejected := func(id string) {
		t.Helper()
		_, read := st.RunnerRun(ctx, id, rn.ID)
		_, finish := st.CompleteRun(ctx, id, rn.ID, RunResult{ErrorCode: "timeout"})
		for _, err := range []error{read, finish, st.ExtendLease(ctx, id, rn.ID, time.Minute), st.ReleaseLease(ctx, id, rn.ID)} {
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("expected expired lease refusal, got %v", err)
			}
		}
	}

	first := claim()
	if err := st.ExtendLease(ctx, *first.LeaseID, rn.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, `UPDATE analysis_runs SET lease_until=clock_timestamp() WHERE id=$1`, first.ID); err != nil {
		t.Fatal(err)
	}
	rejected(*first.LeaseID)
	if n, _, err := st.RequeueExpired(ctx, 4); err != nil || n != 1 {
		t.Fatalf("requeue: %d %v", n, err)
	}

	next := claim()
	if next.ID != first.ID || *next.LeaseID == *first.LeaseID {
		t.Fatal("reassignment did not rotate the lease")
	}
	rejected(*first.LeaseID)
	if _, err := st.RunnerRun(ctx, *next.LeaseID, rn.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseLease(ctx, *next.LeaseID, rn.ID); err != nil {
		t.Fatal(err)
	}
	rejected(*next.LeaseID)
	if n, _, err := st.RequeueExpired(ctx, 4); err != nil || n != 1 {
		t.Fatalf("requeue: %d %v", n, err)
	}
	last := claim()
	result := RunResult{OK: true, Report: []byte("{}"), Tools: []byte(`{"reader":"1"}`), ImageDigest: "sample-digest"}
	if _, err := st.CompleteRun(ctx, *first.LeaseID, rn.ID, result); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stale result: %v", err)
	}
	engine, err := st.CurrentEngine(ctx)
	if err != nil || engine.Digest != nil {
		t.Fatalf("stale lease recorded engine metadata: %v", err)
	}
	if _, err := st.CompleteRun(ctx, *last.LeaseID, rn.ID, result); err != nil {
		t.Fatal(err)
	}
	engine, err = st.CurrentEngine(ctx)
	if err != nil || engine.Digest == nil || *engine.Digest != result.ImageDigest {
		t.Fatalf("missing engine metadata: %v", err)
	}
	rejected(*last.LeaseID)
}
