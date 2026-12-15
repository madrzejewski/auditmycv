package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"atscan/internal/skills"
)

// ErrNoEngine means no engine version is published: nothing can be analyzed.
var ErrNoEngine = errors.New("no engine version published")

// --- engine versions ---------------------------------------------------------

type EngineVersion struct {
	Version     string          `json:"version"`
	Image       string          `json:"image"`
	Digest      *string         `json:"digest"`
	Tools       json.RawMessage `json:"tools"`
	Changelog   string          `json:"changelog"`
	PublishedAt time.Time       `json:"published_at"`
	RetiredAt   *time.Time      `json:"retired_at"`
}

// semverOrder sorts "2.10.0" after "2.9.1" (numeric, not lexical).
const semverOrder = `string_to_array(regexp_replace(version, '[^0-9.]', '', 'g'), '.')::int[] DESC`

func scanEngine(row pgx.Row) (*EngineVersion, error) {
	var e EngineVersion
	err := row.Scan(&e.Version, &e.Image, &e.Digest, &e.Tools, &e.Changelog, &e.PublishedAt, &e.RetiredAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &e, nil
}

const engineCols = `version, image, digest, tools, changelog, published_at, retired_at`

// CurrentEngine is the highest published, not retired, version.
func (s *Store) CurrentEngine(ctx context.Context) (*EngineVersion, error) {
	e, err := scanEngine(s.Pool.QueryRow(ctx, `SELECT `+engineCols+` FROM engine_versions
		WHERE retired_at IS NULL ORDER BY `+semverOrder+` LIMIT 1`))
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNoEngine
	}
	return e, err
}

func (s *Store) ListEngines(ctx context.Context) ([]*EngineVersion, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+engineCols+` FROM engine_versions ORDER BY `+semverOrder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*EngineVersion
	for rows.Next() {
		e, err := scanEngine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PublishEngine records a new engine version (or updates its image and
// changelog). Runs then use it as soon as a runner can run it.
func (s *Store) PublishEngine(ctx context.Context, version, image, changelog string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO engine_versions (version, image, changelog) VALUES ($1, $2, $3)
		ON CONFLICT (version) DO UPDATE SET image = excluded.image,
		changelog = CASE WHEN excluded.changelog = '' THEN engine_versions.changelog ELSE excluded.changelog END,
		retired_at = NULL`, version, image, changelog)
	return err
}

// AutoPublishEngine registers an engine reported by a runner (development
// only). Unlike PublishEngine it never touches a known version, so a retired
// engine stays retired.
func (s *Store) AutoPublishEngine(ctx context.Context, version, image string) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO engine_versions (version, image) VALUES ($1, $2) ON CONFLICT (version) DO NOTHING`,
		version, image)
	return err
}

// RetireEngine stops new analyses with a version. Its queued runs move to
// the current version: no job waits for an engine that is going away.
func (s *Store) RetireEngine(ctx context.Context, version string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE engine_versions SET retired_at = now() WHERE version = $1`, version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	cur, err := s.CurrentEngine(ctx)
	if errors.Is(err, ErrNoEngine) {
		return nil // nothing left to move them to; they wait for a new version
	} else if err != nil {
		return err
	}
	_, err = s.Pool.Exec(ctx, `UPDATE analysis_runs SET engine_version = $2 WHERE status = 'queued' AND engine_version = $1`,
		version, cur.Version)
	return err
}

// --- runners ------------------------------------------------------------------

type Runner struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Labels       json.RawMessage `json:"labels"`
	Capabilities json.RawMessage `json:"capabilities"`
	Enabled      bool            `json:"enabled"`
	CreatedAt    time.Time       `json:"created_at"`
	LastSeenAt   *time.Time      `json:"last_seen_at"`
	LastIP       *string         `json:"last_ip"`
}

const runnerCols = `id, name, labels, capabilities, enabled, created_at, last_seen_at, last_ip`

func scanRunner(row pgx.Row) (*Runner, error) {
	var r Runner
	if err := row.Scan(&r.ID, &r.Name, &r.Labels, &r.Capabilities, &r.Enabled, &r.CreatedAt, &r.LastSeenAt, &r.LastIP); err != nil {
		return nil, notFound(err)
	}
	return &r, nil
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) CreateRunner(ctx context.Context, name string, labels json.RawMessage, token string) (*Runner, error) {
	return scanRunner(s.Pool.QueryRow(ctx, `INSERT INTO runners (name, labels, token_hash) VALUES ($1, $2, $3)
		RETURNING `+runnerCols, name, labels, tokenHash(token)))
}

// RunnerByToken authenticates a runner; disabled runners are refused.
func (s *Store) RunnerByToken(ctx context.Context, token string) (*Runner, error) {
	return scanRunner(s.Pool.QueryRow(ctx, `SELECT `+runnerCols+` FROM runners WHERE token_hash = $1 AND enabled`,
		tokenHash(token)))
}

func (s *Store) TouchRunner(ctx context.Context, id, ip string, capabilities json.RawMessage) {
	_, _ = s.Pool.Exec(ctx, `UPDATE runners SET last_seen_at = now(), last_ip = $2, capabilities = $3 WHERE id = $1`,
		id, ip, capabilities)
}

func (s *Store) ListRunners(ctx context.Context) ([]*Runner, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+runnerCols+` FROM runners ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Runner
	for rows.Next() {
		r, err := scanRunner(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) SetRunnerEnabled(ctx context.Context, idOrName string, enabled bool) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE runners SET enabled = $2 WHERE id::text = $1 OR name = $1`, idOrName, enabled)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// --- analysis runs ------------------------------------------------------------------

type Run struct {
	ID            string          `json:"id"`
	ScanID        string          `json:"scan_id"`
	EngineVersion string          `json:"engine_version"`
	Status        string          `json:"status"`
	LeaseID       *string         `json:"-"`
	RunnerID      *string         `json:"-"`
	Attempts      int             `json:"attempts"`
	ErrorCode     *string         `json:"error_code"`
	Report        json.RawMessage `json:"-"`
	Score         *int            `json:"score"`
	ImageDigest   *string         `json:"image_digest"`
	DurationMS    *int            `json:"duration_ms"`
	CreatedAt     time.Time       `json:"created_at"`
	FinishedAt    *time.Time      `json:"finished_at"`
}

const runCols = `id, scan_id, engine_version, status, lease_id, runner_id, attempts, error_code, report, score, image_digest,
	duration_ms, created_at, finished_at`

func scanRun(row pgx.Row) (*Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.ScanID, &r.EngineVersion, &r.Status, &r.LeaseID, &r.RunnerID, &r.Attempts, &r.ErrorCode, &r.Report,
		&r.Score, &r.ImageDigest, &r.DurationMS, &r.CreatedAt, &r.FinishedAt)
	if err != nil {
		return nil, notFound(err)
	}
	return &r, nil
}

// QueueRun asks for an analysis of a scan with the current engine. Returns
// ErrNoEngine when nothing is published. A queued or running run for the
// same version is reused (double clicks).
func (s *Store) QueueRun(ctx context.Context, scanID string) (*Run, error) {
	eng, err := s.CurrentEngine(ctx)
	if err != nil {
		return nil, err
	}
	if r, err := scanRun(s.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM analysis_runs
		WHERE scan_id = $1 AND engine_version = $2 AND status IN ('queued', 'running')`, scanID, eng.Version)); err == nil {
		return r, nil
	}
	return scanRun(s.Pool.QueryRow(ctx, `INSERT INTO analysis_runs (scan_id, engine_version) VALUES ($1, $2)
		RETURNING `+runCols, scanID, eng.Version))
}

// ClaimRun gives the oldest queued run that the runner can execute, under a
// lease. FOR UPDATE SKIP LOCKED: runners never get the same job.
func (s *Store) ClaimRun(ctx context.Context, runnerID string, versions []string, lease time.Duration) (*Run, error) {
	r, err := scanRun(s.Pool.QueryRow(ctx, `UPDATE analysis_runs SET status = 'running', runner_id = $1, lease_id = gen_random_uuid(),
		attempts = attempts + 1, lease_until = now() + $3::interval, started_at = now()
		WHERE id = (SELECT id FROM analysis_runs WHERE status = 'queued' AND engine_version = ANY($2)
		            ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING `+runCols, runnerID, versions, lease.String()))
	if err != nil {
		return nil, err
	}
	_, _ = s.Pool.Exec(ctx, `UPDATE scans SET status = 'running' WHERE id = $1 AND status = 'queued'`, r.ScanID)
	return r, nil
}

// RunnerRun returns a running run only to the runner holding its lease.
func (s *Store) RunnerRun(ctx context.Context, leaseID, runnerID string) (*Run, error) {
	return scanRun(s.Pool.QueryRow(ctx, `SELECT `+runCols+` FROM analysis_runs
		WHERE lease_id = $1 AND runner_id = $2 AND status = 'running' AND lease_until > clock_timestamp()`, leaseID, runnerID))
}

// Lock this generation first. Check the wall clock after the lock is acquired,
// including when another request held the row until after the lease expired.
const lockRunnerLease = `WITH locked AS MATERIALIZED (
	SELECT id, lease_until FROM analysis_runs
	WHERE lease_id = $1 AND runner_id = $2 AND status = 'running' FOR UPDATE
) `
const liveRunnerLease = ` WHERE id = (SELECT id FROM locked WHERE lease_until > clock_timestamp())`

func (s *Store) ExtendLease(ctx context.Context, leaseID, runnerID string, lease time.Duration) error {
	tag, err := s.Pool.Exec(ctx, lockRunnerLease+`UPDATE analysis_runs SET lease_until = clock_timestamp() + $3::interval`+
		liveRunnerLease, leaseID, runnerID, lease.String())
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) ReleaseLease(ctx context.Context, leaseID, runnerID string) error {
	tag, err := s.Pool.Exec(ctx, lockRunnerLease+`UPDATE analysis_runs SET lease_until = clock_timestamp(), lease_id = NULL`+
		liveRunnerLease, leaseID, runnerID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// RunResult is what a runner sends back.
type RunResult struct {
	Report      json.RawMessage
	Tools       json.RawMessage
	OK          bool
	ErrorCode   string
	Pages       int
	Chars       int
	Score       int
	ImageDigest string
	DurationMS  int
	// Keywords and job family of the CV (internal/skills), computed by the API.
	Skills       []skills.Hit
	Family       string
	FamilyScores []skills.FamilyScore
}

// CompleteRun stores the result and, if this run is the newest finished one
// of its scan, makes it the scan's current report. One transaction.
func (s *Store) CompleteRun(ctx context.Context, leaseID, runnerID string, res RunResult) (*Run, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status := "done"
	var errCode, report, score any = nil, res.Report, res.Score
	if !res.OK {
		status, errCode, report, score = "failed", res.ErrorCode, nil, nil
	}
	run, err := scanRun(tx.QueryRow(ctx, lockRunnerLease+`UPDATE analysis_runs SET status = $3, error_code = $4, report = $5, score = $6,
		image_digest = nullif($7, ''), duration_ms = $8, finished_at = now(), lease_until = NULL, lease_id = NULL`+
		liveRunnerLease+` RETURNING `+runCols,
		leaseID, runnerID, status, errCode, report, score, res.ImageDigest, res.DurationMS))
	if err != nil {
		return nil, err
	}
	if res.OK {
		_, err = tx.Exec(ctx, `UPDATE engine_versions SET digest = coalesce(digest, nullif($2, '')),
			tools = CASE WHEN tools = '{}'::jsonb THEN $3 ELSE tools END WHERE version = $1`,
			run.EngineVersion, res.ImageDigest, res.Tools)
		if err != nil {
			return nil, err
		}
		// Newest finished run wins: an old engine finishing late never
		// replaces the result of a newer one.
		_, err = tx.Exec(ctx, `UPDATE scans SET status = 'done', report = $2, pages = $3, char_count = $4,
			ats_score = $5, engine_version = $6, finished_at = now(), error_code = NULL
			WHERE id = $1 AND NOT EXISTS (SELECT 1 FROM analysis_runs o WHERE o.scan_id = $1 AND o.status = 'done'
			  AND o.id <> $7 AND o.created_at > (SELECT created_at FROM analysis_runs WHERE id = $7))`,
			run.ScanID, res.Report, res.Pages, res.Chars, res.Score, run.EngineVersion, run.ID)
		if err == nil {
			err = setScanSkills(ctx, tx, run.ScanID, res)
		}
	} else {
		// A failed refresh leaves the previous report in place.
		_, err = tx.Exec(ctx, `UPDATE scans SET status = 'failed', error_code = $2, finished_at = now()
			WHERE id = $1 AND status <> 'done'`, run.ScanID, res.ErrorCode)
	}
	if err != nil {
		return nil, err
	}
	return run, tx.Commit(ctx)
}

// RequeueExpired puts back runs whose runner disappeared; after maxAttempts
// they fail (a PDF that kills runners is treated as hostile).
func (s *Store) RequeueExpired(ctx context.Context, maxAttempts int) (requeued, failed int64, err error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE analysis_runs SET status = 'queued', runner_id = NULL, lease_until = NULL, lease_id = NULL
		WHERE status = 'running' AND lease_until <= clock_timestamp() AND attempts < $1`, maxAttempts)
	if err != nil {
		return 0, 0, err
	}
	requeued = tag.RowsAffected()
	rows, err := s.Pool.Query(ctx, `UPDATE analysis_runs SET status = 'failed', error_code = 'timeout', finished_at = now(),
		lease_until = NULL, lease_id = NULL WHERE status = 'running' AND lease_until <= clock_timestamp() AND attempts >= $1 RETURNING scan_id`, maxAttempts)
	if err != nil {
		return requeued, 0, err
	}
	var scans []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			scans = append(scans, id)
		}
	}
	rows.Close()
	for _, id := range scans {
		_, _ = s.Pool.Exec(ctx, `UPDATE scans SET status = 'failed', error_code = 'timeout', finished_at = now()
			WHERE id = $1 AND status <> 'done'`, id)
	}
	return requeued, int64(len(scans)), nil
}

func (s *Store) ScanRuns(ctx context.Context, scanID string) ([]*Run, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+runCols+` FROM analysis_runs WHERE scan_id = $1 ORDER BY created_at DESC LIMIT 20`, scanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// QueueStats is for operators: what waits, what runs, who is alive.
func (s *Store) QueueStats(ctx context.Context) (map[string]int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT status, count(*) FROM analysis_runs WHERE created_at > now() - interval '1 day' GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}
