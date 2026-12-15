package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Operator side: audit log, accounts, queue and runners. Used by the admin
// API (/api/admin) and by the admin commands of cmd/api.

// --- audit log ------------------------------------------------------------------

// AuditEntry is one line of the audit log.
type AuditEntry struct {
	ID         int64           `json:"id"`
	CreatedAt  time.Time       `json:"created_at"`
	Action     string          `json:"action"`
	ActorID    *string         `json:"actor_id"`
	ActorEmail *string         `json:"actor_email"`
	UserID     *string         `json:"user_id"`
	Target     *string         `json:"target"`
	IP         *string         `json:"ip"`
	UserAgent  *string         `json:"user_agent"`
	Details    json.RawMessage `json:"details"`
}

// AuditRetention is how long the audit log is kept (LCEN: one year).
const AuditRetention = 365 * 24 * time.Hour

// ScanAuditTarget correlates events without copying the anonymous report's read credential.
func ScanAuditTarget(id string) string {
	sum := sha256.Sum256([]byte(id))
	return "scan:" + hex.EncodeToString(sum[:])
}

// Audit appends an entry. ip may be empty (command line).
func (s *Store) Audit(ctx context.Context, e AuditEntry) error {
	switch e.Action {
	case "upload", "scan_delete", "ai_request", "share", "unshare":
		if e.Target != nil {
			reference := ScanAuditTarget(*e.Target)
			e.Target = &reference
		}
	}
	if len(e.Details) == 0 {
		e.Details = json.RawMessage(`{}`)
	}
	_, err := s.Pool.Exec(ctx, `INSERT INTO audit_log (action, actor_id, actor_email, user_id, target, ip, user_agent, details)
		VALUES ($1, $2::uuid, $3, $4::uuid, $5, $6::inet, left($7, 300), $8)`,
		e.Action, e.ActorID, e.ActorEmail, e.UserID, e.Target, e.IP, e.UserAgent, e.Details)
	return err
}

// AuditFilter selects audit entries; empty fields match everything.
type AuditFilter struct {
	UserID string // the account concerned, or the one who acted
	IP     string
	Action string // prefix: "admin_" lists every admin action
	Target string
	Before int64 // id, for paging
	Limit  int
}

func (s *Store) AuditLog(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, created_at, action, actor_id::text, actor_email, user_id::text, target,
		host(ip), user_agent, details FROM audit_log
		WHERE ($1 = '' OR user_id::text = $1 OR actor_id::text = $1)
		  AND ($2 = '' OR ip = $2::inet)
		  AND ($3 = '' OR action LIKE $3 || '%')
		  AND ($4 = '' OR target = $4 OR target = $7)
		  AND ($5 = 0 OR id < $5)
		ORDER BY id DESC LIMIT $6`, f.UserID, f.IP, f.Action, f.Target, f.Before, f.Limit, ScanAuditTarget(f.Target))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AuditEntry, error) {
		var e AuditEntry
		err := r.Scan(&e.ID, &e.CreatedAt, &e.Action, &e.ActorID, &e.ActorEmail, &e.UserID, &e.Target, &e.IP,
			&e.UserAgent, &e.Details)
		return e, err
	})
}

// --- accounts ---------------------------------------------------------------------

// AdminUser is an account as the operator sees it.
type AdminUser struct {
	ID          string     `json:"id"`
	Email       string     `json:"email"`
	Verified    bool       `json:"verified"`
	Admin       bool       `json:"admin"`
	HasPassword bool       `json:"has_password"`
	CreatedAt   time.Time  `json:"created_at"`
	Scans       int        `json:"scans"`
	Projects    int        `json:"projects"`
	Shared      int        `json:"shared"`
	LastLoginAt *time.Time `json:"last_login_at"`
	LastIP      *string    `json:"last_ip"`
}

const adminUserSelect = `SELECT u.id, u.email, u.email_verified_at IS NOT NULL, u.is_admin, u.password_hash IS NOT NULL,
	u.created_at,
	(SELECT count(*) FROM scans s WHERE s.user_id = u.id),
	(SELECT count(*) FROM projects p WHERE p.user_id = u.id),
	(SELECT count(*) FROM scans s WHERE s.user_id = u.id AND s.share_slug IS NOT NULL),
	l.created_at, host(l.ip)
	FROM users u
	LEFT JOIN LATERAL (SELECT created_at, ip FROM audit_log a WHERE a.user_id = u.id AND a.action = 'login'
		ORDER BY a.id DESC LIMIT 1) l ON true`

func scanAdminUser(r pgx.Row) (AdminUser, error) {
	var u AdminUser
	err := r.Scan(&u.ID, &u.Email, &u.Verified, &u.Admin, &u.HasPassword, &u.CreatedAt, &u.Scans, &u.Projects, &u.Shared,
		&u.LastLoginAt, &u.LastIP)
	return u, err
}

// AdminUsers searches accounts by email (substring) or id.
func (s *Store) AdminUsers(ctx context.Context, q string, limit int) ([]AdminUser, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.Pool.Query(ctx, adminUserSelect+` WHERE $1 = '' OR u.email ILIKE '%' || $1 || '%' OR u.id::text = $1
		ORDER BY u.created_at DESC LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminUser, error) { return scanAdminUser(r) })
}

func (s *Store) AdminUser(ctx context.Context, id string) (*AdminUser, error) {
	u, err := scanAdminUser(s.Pool.QueryRow(ctx, adminUserSelect+` WHERE u.id::text = $1`, id))
	if err != nil {
		return nil, notFound(err)
	}
	return &u, nil
}

// SetEmail changes an account's address; it must be verified again, and its
// sessions end.
func (s *Store) SetEmail(ctx context.Context, u *User, email string) error {
	if u.Email == email {
		return nil
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE users SET email = $2, email_verified_at = NULL, password_hash = NULL,
        session_version = session_version + 1, sessions_revoked_at = clock_timestamp()
		WHERE id = $1 AND session_version = $3`, u.ID, email, u.SessionVersion)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrEmailTaken
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err = tx.Exec(ctx, `DELETE FROM login_tokens WHERE user_id = $1`, u.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokeSessions ends every session of an account opened before now, and
// returns that moment.
func (s *Store) RevokeSessions(ctx context.Context, userID string) (time.Time, error) {
	var at time.Time
	err := s.Pool.QueryRow(ctx, `UPDATE users SET session_version = session_version + 1, sessions_revoked_at = clock_timestamp() WHERE id = $1
		RETURNING sessions_revoked_at`, userID).Scan(&at)
	return at, notFound(err)
}

// ExportUser gathers everything stored about an account (GDPR access
// request): profile, scans with their reports, projects and the
// audit entries about it. Secrets (password hash, claim hashes) are left out.
func (s *Store) ExportUser(ctx context.Context, userID string) (map[string]any, error) {
	out := map[string]any{"exported_at": time.Now().UTC()}
	queries := map[string]string{
		"user": `SELECT to_jsonb(u) - 'password_hash' FROM users u WHERE id = $1`,
		"scans": `SELECT coalesce(jsonb_agg(to_jsonb(s) - 'claim_hash' - 'anon_subject' ORDER BY s.created_at), '[]')
			FROM scans s WHERE user_id = $1`,
		"projects": `SELECT coalesce(jsonb_agg(to_jsonb(p) ORDER BY p.created_at), '[]') FROM projects p WHERE user_id = $1`,
		"audit_log": `SELECT coalesce(jsonb_agg(jsonb_build_object('at', created_at, 'action', action, 'ip', host(ip),
			'target', target, 'by', CASE WHEN actor_id = user_id THEN 'self' ELSE 'operator' END) ORDER BY id), '[]')
			FROM audit_log WHERE user_id = $1`,
	}
	for k, q := range queries {
		var v json.RawMessage
		if err := s.Pool.QueryRow(ctx, q, userID).Scan(&v); err != nil {
			return nil, notFound(err)
		}
		out[k] = v
	}
	return out, nil
}

// --- queue and runners ------------------------------------------------------------

// AdminRun is an analysis run with what helps to debug it.
type AdminRun struct {
	Run
	Filename   string     `json:"filename"`
	UserID     *string    `json:"user_id"`
	UserEmail  *string    `json:"user_email"`
	RunnerName *string    `json:"runner_name"`
	LeaseUntil *time.Time `json:"lease_until"`
	ScanStatus string     `json:"scan_status"`
}

// Stuck thresholds: a queued run waiting longer than StuckQueued, or a
// running run whose lease has expired.
const StuckQueued = 5 * time.Minute

const adminRunSelect = `SELECT r.id, r.scan_id, r.engine_version, r.status, r.runner_id, r.attempts, r.error_code,
	NULL::jsonb, r.score, r.image_digest, r.duration_ms, r.created_at, r.finished_at,
	s.filename, s.user_id::text, u.email::text, rn.name, r.lease_until, s.status
	FROM analysis_runs r JOIN scans s ON s.id = r.scan_id
	LEFT JOIN users u ON u.id = s.user_id LEFT JOIN runners rn ON rn.id = r.runner_id`

func scanAdminRun(r pgx.Row) (AdminRun, error) {
	var a AdminRun
	err := r.Scan(&a.ID, &a.ScanID, &a.EngineVersion, &a.Status, &a.RunnerID, &a.Attempts, &a.ErrorCode, &a.Report,
		&a.Score, &a.ImageDigest, &a.DurationMS, &a.CreatedAt, &a.FinishedAt, &a.Filename, &a.UserID, &a.UserEmail,
		&a.RunnerName, &a.LeaseUntil, &a.ScanStatus)
	return a, err
}

// AdminRuns lists runs by state: queued, running, failed, done, stuck, or
// "" for all, newest first (oldest first for the waiting ones).
func (s *Store) AdminRuns(ctx context.Context, state, scanID string, limit int) ([]AdminRun, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	where, order := `true`, `r.created_at DESC`
	switch state {
	case "queued", "running":
		where, order = `r.status = '`+state+`'`, `r.created_at`
	case "failed", "done":
		where, order = `r.status = '`+state+`'`, `coalesce(r.finished_at, r.created_at) DESC`
	case "stuck":
		where, order = `(r.status = 'queued' AND r.created_at < now() - $3::interval)
			OR (r.status = 'running' AND r.lease_until < now())`, `r.created_at`
	}
	rows, err := s.Pool.Query(ctx, adminRunSelect+` WHERE ($1 = '' OR r.scan_id::text = $1) AND (`+where+`)
		AND $3::interval IS NOT NULL ORDER BY `+order+` LIMIT $2`, scanID, limit, StuckQueued.String())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AdminRun, error) { return scanAdminRun(r) })
}

// AdminRunDetail returns a run with its full report (debugging).
func (s *Store) AdminRunDetail(ctx context.Context, id string) (*AdminRun, json.RawMessage, error) {
	a, err := scanAdminRun(s.Pool.QueryRow(ctx, adminRunSelect+` WHERE r.id::text = $1`, id))
	if err != nil {
		return nil, nil, notFound(err)
	}
	var rep json.RawMessage
	_ = s.Pool.QueryRow(ctx, `SELECT report FROM analysis_runs WHERE id = $1`, id).Scan(&rep)
	return &a, rep, nil
}

// RequeueRun puts a run back in the queue with fresh attempts; its scan
// waits again if it had failed.
func (s *Store) RequeueRun(ctx context.Context, id string) (scanID string, err error) {
	err = s.Pool.QueryRow(ctx, `UPDATE analysis_runs SET status = 'queued', runner_id = NULL, lease_until = NULL, lease_id = NULL,
		attempts = 0, error_code = NULL, finished_at = NULL WHERE id::text = $1 AND status <> 'done' RETURNING scan_id`, id).Scan(&scanID)
	if err != nil {
		return "", notFound(err)
	}
	_, err = s.Pool.Exec(ctx, `UPDATE scans SET status = 'queued', error_code = NULL, finished_at = NULL
		WHERE id = $1 AND status = 'failed'`, scanID)
	return scanID, err
}

// CancelRun fails a queued or running run (and its scan, unless it already
// has a report).
func (s *Store) CancelRun(ctx context.Context, id string) error {
	var scanID string
	err := s.Pool.QueryRow(ctx, `UPDATE analysis_runs SET status = 'failed', error_code = 'cancelled', lease_until = NULL, lease_id = NULL,
		finished_at = now() WHERE id::text = $1 AND status IN ('queued', 'running') RETURNING scan_id`, id).Scan(&scanID)
	if err != nil {
		return notFound(err)
	}
	_, err = s.Pool.Exec(ctx, `UPDATE scans SET status = 'failed', error_code = 'cancelled', finished_at = now()
		WHERE id = $1 AND status IN ('queued', 'running')`, scanID)
	return err
}

// RequeueStuck requeues every stuck run (command line).
func (s *Store) RequeueStuck(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE analysis_runs SET status = 'queued', runner_id = NULL, lease_until = NULL, lease_id = NULL
		WHERE (status = 'running' AND lease_until < now()) OR (status = 'queued' AND created_at < now() - $1::interval)`,
		olderThan.String())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// RunnerStat is a runner with its activity.
type RunnerStat struct {
	Runner
	Running   int        `json:"running"`
	Done24h   int        `json:"done_24h"`
	Failed24h int        `json:"failed_24h"`
	Done7d    int        `json:"done_7d"`
	Failed7d  int        `json:"failed_7d"`
	AvgMS     *int       `json:"avg_ms"` // over 7 days
	P95MS     *int       `json:"p95_ms"`
	LastRunAt *time.Time `json:"last_run_at"`
	Alive     bool       `json:"alive"` // polled in the last 2 minutes
}

func (s *Store) RunnerStats(ctx context.Context) ([]RunnerStat, error) {
	rows, err := s.Pool.Query(ctx, `SELECT rn.id, rn.name, rn.labels, rn.capabilities, rn.enabled, rn.created_at,
		rn.last_seen_at, rn.last_ip,
		count(*) FILTER (WHERE r.status = 'running'),
		count(*) FILTER (WHERE r.status = 'done' AND r.finished_at > now() - interval '1 day'),
		count(*) FILTER (WHERE r.status = 'failed' AND r.finished_at > now() - interval '1 day'),
		count(*) FILTER (WHERE r.status = 'done' AND r.finished_at > now() - interval '7 days'),
		count(*) FILTER (WHERE r.status = 'failed' AND r.finished_at > now() - interval '7 days'),
		(avg(r.duration_ms) FILTER (WHERE r.status = 'done' AND r.finished_at > now() - interval '7 days'))::int,
		(percentile_cont(0.95) WITHIN GROUP (ORDER BY r.duration_ms)
			FILTER (WHERE r.status = 'done' AND r.finished_at > now() - interval '7 days'))::int,
		max(r.finished_at),
		coalesce(rn.last_seen_at > now() - interval '2 minutes', false)
		FROM runners rn LEFT JOIN analysis_runs r ON r.runner_id = rn.id
		GROUP BY rn.id ORDER BY rn.created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (RunnerStat, error) {
		var x RunnerStat
		err := r.Scan(&x.ID, &x.Name, &x.Labels, &x.Capabilities, &x.Enabled, &x.CreatedAt, &x.LastSeenAt, &x.LastIP,
			&x.Running, &x.Done24h, &x.Failed24h, &x.Done7d, &x.Failed7d, &x.AvgMS, &x.P95MS, &x.LastRunAt, &x.Alive)
		return x, err
	})
}

// Overview is the first screen of the admin dashboard.
type Overview struct {
	Queued        int            `json:"queued"`
	Running       int            `json:"running"`
	Stuck         int            `json:"stuck"`
	OldestQueued  *time.Time     `json:"oldest_queued"`
	Runs24h       map[string]int `json:"runs_24h"`
	Errors24h     map[string]int `json:"errors_24h"` // error code -> runs
	RunnersAlive  int            `json:"runners_alive"`
	RunnersTotal  int            `json:"runners_total"`
	Users         int            `json:"users"`
	UsersToday    int            `json:"users_today"`
	Scans         int            `json:"scans"`
	ScansToday    int            `json:"scans_today"`
	AnonScans     int            `json:"anon_scans"`
	Shared        int            `json:"shared"`
	PendingPurge  int            `json:"pending_purge"` // expired scans not yet deleted
	AuditToday    int            `json:"audit_today"`
	Engine        *string        `json:"engine"`
	PendingJobs   int            `json:"pending_jobs"` // background jobs (River) waiting or retrying
	FailedJobs24h int            `json:"failed_jobs_24h"`
}

func (s *Store) AdminOverview(ctx context.Context) (*Overview, error) {
	o := &Overview{Runs24h: map[string]int{}, Errors24h: map[string]int{}}
	err := s.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM analysis_runs WHERE status = 'queued'),
		(SELECT count(*) FROM analysis_runs WHERE status = 'running'),
		(SELECT count(*) FROM analysis_runs WHERE (status = 'queued' AND created_at < now() - $1::interval)
			OR (status = 'running' AND lease_until < now())),
		(SELECT min(created_at) FROM analysis_runs WHERE status = 'queued'),
		(SELECT count(*) FROM runners WHERE enabled AND last_seen_at > now() - interval '2 minutes'),
		(SELECT count(*) FROM runners),
		(SELECT count(*) FROM users),
		(SELECT count(*) FROM users WHERE created_at > current_date),
		(SELECT count(*) FROM scans),
		(SELECT count(*) FROM scans WHERE created_at > current_date),
		(SELECT count(*) FROM scans WHERE user_id IS NULL),
		(SELECT count(*) FROM scans WHERE share_slug IS NOT NULL),
		(SELECT count(*) FROM scans WHERE expires_at < now()),
		(SELECT count(*) FROM audit_log WHERE created_at > current_date),
		(SELECT version FROM engine_versions WHERE retired_at IS NULL ORDER BY `+semverOrder+` LIMIT 1),
		(SELECT count(*) FROM river_job WHERE state IN ('available', 'scheduled', 'retryable', 'running')),
		(SELECT count(*) FROM river_job WHERE state = 'discarded' AND finalized_at > now() - interval '1 day')`,
		StuckQueued.String()).Scan(&o.Queued, &o.Running, &o.Stuck, &o.OldestQueued, &o.RunnersAlive, &o.RunnersTotal,
		&o.Users, &o.UsersToday, &o.Scans, &o.ScansToday, &o.AnonScans, &o.Shared, &o.PendingPurge, &o.AuditToday,
		&o.Engine, &o.PendingJobs, &o.FailedJobs24h)
	if err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT status, coalesce(error_code, ''), count(*) FROM analysis_runs
		WHERE created_at > now() - interval '1 day' GROUP BY 1, 2`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var st, code string
		var n int
		if err := rows.Scan(&st, &code, &n); err != nil {
			return nil, err
		}
		o.Runs24h[st] += n
		if st == "failed" {
			o.Errors24h[code] += n
		}
	}
	return o, rows.Err()
}

// BackgroundJob is a River job, for the operator (AI tasks,
// housekeeping).
type BackgroundJob struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	State       string          `json:"state"`
	Attempt     int             `json:"attempt"`
	MaxAttempts int             `json:"max_attempts"`
	CreatedAt   time.Time       `json:"created_at"`
	ScheduledAt time.Time       `json:"scheduled_at"`
	FinalizedAt *time.Time      `json:"finalized_at"`
	Errors      json.RawMessage `json:"errors"`
}

// BackgroundJobs lists River jobs: "pending" (waiting, retrying, running),
// "failed" (discarded) or every state.
func (s *Store) BackgroundJobs(ctx context.Context, state string, limit int) ([]BackgroundJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	where := `true`
	switch state {
	case "pending":
		where = `state IN ('available', 'scheduled', 'retryable', 'running')`
	case "failed":
		where = `state IN ('discarded', 'cancelled')`
	}
	rows, err := s.Pool.Query(ctx, `SELECT id, kind, state::text, attempt, max_attempts, created_at, scheduled_at,
		finalized_at, coalesce(to_jsonb(errors), '[]'::jsonb) FROM river_job WHERE `+where+` ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BackgroundJob, error) {
		var j BackgroundJob
		err := r.Scan(&j.ID, &j.Kind, &j.State, &j.Attempt, &j.MaxAttempts, &j.CreatedAt, &j.ScheduledAt, &j.FinalizedAt,
			&j.Errors)
		return j, err
	})
}
