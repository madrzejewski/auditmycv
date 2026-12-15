package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

type Scan struct {
	ID            string
	UserID        *string
	AnonSubject   *string
	Status        string
	ErrorCode     *string
	Filename      string
	FileSize      int
	Pages         *int
	CharCount     *int
	ATSScore      *int
	Report        json.RawMessage
	JobText       *string
	AICV          json.RawMessage
	AIJob         json.RawMessage
	Match         json.RawMessage
	AIStatus      map[string]string
	Keep          bool
	ShareSlug     *string
	SharedAt      *time.Time
	ShareViews    int
	CreatedAt     time.Time
	FinishedAt    *time.Time
	ExpiresAt     *time.Time
	ProjectID     *string
	VersionLabel  *string
	EngineVersion *string
	PDFKept       bool
	// Keywords found (skills.Hit list), detected job family and its scores,
	// the family chosen by the user; the same for the job ad.
	Skills         json.RawMessage
	Family         *string
	FamilyScores   json.RawMessage
	FamilyOverride *string
	JobSkills      json.RawMessage
	JobFamily      *string
}

// EffectiveFamily is the family chosen by the user, else the detected one.
func (s *Scan) EffectiveFamily() string {
	if s.FamilyOverride != nil && *s.FamilyOverride != "" {
		return *s.FamilyOverride
	}
	if s.Family != nil {
		return *s.Family
	}
	return ""
}

// Owner identifies who asks for a scan: an account, or an anonymous visitor
// holding the claim token set in a cookie when the scan was uploaded.
type Owner struct {
	UserID    string
	ClaimHash []byte
}

func ownerClause(argUser, argClaim string) string {
	return `((user_id IS NOT NULL AND user_id::text = ` + argUser + `) OR (user_id IS NULL AND claim_hash = ` + argClaim + `))`
}

// Kept or shared scans do not expire. In an UPDATE, SET expressions see the
// old row, so each query passes the new keep / share values explicitly.

const scanCols = `id, user_id, anon_subject, status, error_code, filename, file_size, pages, char_count, ats_score,
	report, job_text, ai_cv, ai_job, match, ai_status, keep, share_slug, shared_at, share_views, created_at,
	finished_at, expires_at, project_id, version_label, engine_version, pdf_kept, skills, family, family_scores,
	family_override, job_skills, job_family`

func scanScan(row pgx.Row) (*Scan, error) {
	var s Scan
	err := row.Scan(&s.ID, &s.UserID, &s.AnonSubject, &s.Status, &s.ErrorCode, &s.Filename, &s.FileSize, &s.Pages,
		&s.CharCount, &s.ATSScore, &s.Report, &s.JobText, &s.AICV, &s.AIJob, &s.Match, &s.AIStatus, &s.Keep,
		&s.ShareSlug, &s.SharedAt, &s.ShareViews, &s.CreatedAt, &s.FinishedAt, &s.ExpiresAt, &s.ProjectID, &s.VersionLabel,
		&s.EngineVersion, &s.PDFKept, &s.Skills, &s.Family, &s.FamilyScores, &s.FamilyOverride, &s.JobSkills, &s.JobFamily)
	if err != nil {
		return nil, notFound(err)
	}
	return &s, nil
}

type NewScan struct {
	UserID      *string
	AnonSubject *string
	ClaimHash   []byte
	Filename    string
	FileSHA256  []byte
	FileSize    int
	JobText     *string
	Retention   time.Duration
	ProjectID   *string // must belong to UserID (checked by the caller)
	PDFKept     bool
	TermsAt     time.Time // when the uploader accepted the terms
}

// All changes that can affect another version's retention take the owning
// account's lock first. Concurrent moves between two projects then have the
// same lock order, and each recalculation sees the last committed change.
func (s *Store) retentionTx(ctx context.Context, userID string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if userID != "" {
			_, err := tx.Exec(ctx, `SELECT id FROM users WHERE id = $1 FOR NO KEY UPDATE`, userID)
			if err != nil {
				return err
			}
		}
		return fn(tx)
	})
}

func (s *Store) CreateScan(ctx context.Context, n NewScan) (string, error) {
	var id, owner string
	if n.UserID != nil {
		owner = *n.UserID
	}
	err := s.retentionTx(ctx, owner, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO scans (user_id, anon_subject, claim_hash, filename, file_sha256, file_size,
			job_text, expires_at, project_id, pdf_kept, version_label, terms_accepted_at) VALUES ($1, $2, $3, $4, $5, $6, $7,
			now() + $8::interval, $9::uuid, $10, CASE WHEN $9::uuid IS NULL THEN NULL
			  ELSE 'v' || (SELECT count(*) + 1 FROM scans WHERE project_id = $9::uuid) END, $11) RETURNING id`,
			n.UserID, n.AnonSubject, n.ClaimHash, n.Filename, n.FileSHA256, n.FileSize, n.JobText,
			n.Retention.String(), n.ProjectID, n.PDFKept, n.TermsAt).Scan(&id)
		if err != nil || n.ProjectID == nil {
			return err
		}
		return recomputeExpiry(ctx, tx, id, nil, nil, n.Retention)
	})
	return id, err
}

// ScanByID is for the workers: no ownership check.
func (s *Store) ScanByID(ctx context.Context, id string) (*Scan, error) {
	return scanScan(s.Pool.QueryRow(ctx, `SELECT `+scanCols+` FROM scans WHERE id = $1`, id))
}

// OwnedScan returns the scan only if o owns it; otherwise ErrNotFound (no
// difference between "missing" and "not yours": ids cannot be probed).
func (s *Store) OwnedScan(ctx context.Context, id string, o Owner) (*Scan, error) {
	return scanScan(s.Pool.QueryRow(ctx, `SELECT `+scanCols+` FROM scans WHERE id = $1 AND `+ownerClause("$2", "$3"),
		id, o.UserID, o.ClaimHash))
}

// ViewableScan is the read access rule of a report:
//   - an account's scan: its owner only (private unless shared, and then only
//     through the public /r/ page);
//   - an anonymous scan: whoever knows its id (an unguessable UUID), like a
//     private link; the browser that uploaded it is its owner.
//
// owned tells whether o may change it (delete, rename, share...).
func (s *Store) ViewableScan(ctx context.Context, id string, o Owner) (sc *Scan, owned bool, err error) {
	sc, err = scanScan(s.Pool.QueryRow(ctx, `SELECT `+scanCols+` FROM scans WHERE id = $1 AND (user_id IS NULL OR `+
		ownerClause("$2", "$3")+`)`, id, o.UserID, o.ClaimHash))
	if err != nil {
		return nil, false, err
	}
	_, err = s.OwnedScan(ctx, id, o)
	return sc, err == nil, nil
}

// ProjectShared reports whether another version of the scan's project has a
// public link (which keeps the whole project from expiring).
func (s *Store) ProjectShared(ctx context.Context, sc *Scan) bool {
	if sc.ProjectID == nil {
		return false
	}
	var shared bool
	_ = s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM scans WHERE project_id = $1 AND share_slug IS NOT NULL)`,
		*sc.ProjectID).Scan(&shared)
	return shared
}

// A shared version protects its whole project. Keep protects just that scan.
func recomputeExpiry(ctx context.Context, tx pgx.Tx, scanID string, oldProject, newProject *string, retention time.Duration) error {
	_, err := tx.Exec(ctx, `UPDATE scans s SET expires_at = CASE
			WHEN s.keep OR s.share_slug IS NOT NULL OR EXISTS (
				SELECT 1 FROM scans o WHERE o.project_id = s.project_id AND o.share_slug IS NOT NULL) THEN NULL
			ELSE s.created_at + $4::interval END
		WHERE s.id = $1 OR s.project_id = $2 OR s.project_id = $3`,
		scanID, oldProject, newProject, retention.String())
	return err
}

func (s *Store) ScanBySlug(ctx context.Context, slug string) (*Scan, error) {
	return scanScan(s.Pool.QueryRow(ctx, `SELECT `+scanCols+` FROM scans WHERE share_slug = $1 AND status = 'done'`, slug))
}

func (s *Store) ListScans(ctx context.Context, userID string, limit int) ([]*Scan, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+scanCols+` FROM scans WHERE user_id = $1 ORDER BY created_at DESC LIMIT $2`,
		userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Scan
	for rows.Next() {
		sc, err := scanScan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Store) SetScanRunning(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE scans SET status = 'running' WHERE id = $1 AND status IN ('queued', 'running')`, id)
	return err
}

func (s *Store) SetScanDone(ctx context.Context, id string, report json.RawMessage, pages, chars, score int) error {
	_, err := s.Pool.Exec(ctx, `UPDATE scans SET status = 'done', report = $2, pages = $3, char_count = $4,
		ats_score = $5, finished_at = now(), error_code = NULL WHERE id = $1`, id, report, pages, chars, score)
	return err
}

func (s *Store) SetScanFailed(ctx context.Context, id, code string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE scans SET status = 'failed', error_code = $2, finished_at = now() WHERE id = $1`, id, code)
	return err
}

// SetAIStatus records the state of one AI task ("cv", "job", "match").
func (s *Store) SetAIStatus(ctx context.Context, id, kind, status string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE scans SET ai_status = ai_status || jsonb_build_object($2::text, $3::text) WHERE id = $1`,
		id, kind, status)
	return err
}

// SetAIResult stores the result of one AI task. kind is a fixed identifier
// chosen by the code, never by the client: it selects the column.
func (s *Store) SetAIResult(ctx context.Context, id, kind string, result json.RawMessage) error {
	col := map[string]string{"cv": "ai_cv", "job": "ai_job", "match": "match"}[kind]
	if col == "" {
		panic("store: unknown AI result kind " + kind)
	}
	_, err := s.Pool.Exec(ctx, `UPDATE scans SET `+col+` = $2,
		ai_status = ai_status || jsonb_build_object($3::text, 'done') WHERE id = $1`, id, result, kind)
	return err
}

// SetJobText replaces the job ad; its analysis and the match are now stale.
func (s *Store) SetJobText(ctx context.Context, id string, o Owner, text string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE scans SET job_text = $4, ai_job = NULL, match = NULL,
		ai_status = ai_status - 'job' - 'match' WHERE id = $1 AND `+ownerClause("$2", "$3"), id, o.UserID, o.ClaimHash, text)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) SetKeep(ctx context.Context, id, userID string, keep bool, retention time.Duration) error {
	return s.retentionTx(ctx, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE scans SET keep = $3 WHERE id = $1 AND user_id = $2`, id, userID, keep)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return recomputeExpiry(ctx, tx, id, nil, nil, retention)
	})
}

// SetShare changes the link and its project's deletion dates together.
func (s *Store) SetShare(ctx context.Context, id, userID string, slug *string, retention time.Duration) error {
	return s.retentionTx(ctx, userID, func(tx pgx.Tx) error {
		var project *string
		err := tx.QueryRow(ctx, `UPDATE scans SET share_slug = $3,
			shared_at = CASE WHEN $3::text IS NULL THEN NULL ELSE now() END
			WHERE id = $1 AND user_id = $2 AND status = 'done' RETURNING project_id`, id, userID, slug).Scan(&project)
		if err != nil {
			return notFound(err)
		}
		return recomputeExpiry(ctx, tx, id, nil, project, retention)
	})
}

func (s *Store) CountShareView(ctx context.Context, slug string) {
	_, _ = s.Pool.Exec(ctx, `UPDATE scans SET share_views = share_views + 1 WHERE share_slug = $1`, slug)
}

func (s *Store) DeleteScan(ctx context.Context, id string, o Owner, retention time.Duration) error {
	return s.retentionTx(ctx, o.UserID, func(tx pgx.Tx) error {
		var oldProject *string
		err := tx.QueryRow(ctx, `DELETE FROM scans WHERE id = $1 AND `+ownerClause("$2", "$3")+` RETURNING project_id`,
			id, o.UserID, o.ClaimHash).Scan(&oldProject)
		if err != nil || oldProject == nil {
			return notFound(err)
		}
		return recomputeExpiry(ctx, tx, id, oldProject, nil, retention)
	})
}

func (s *Store) DeleteAllScans(ctx context.Context, userID string) (int64, error) {
	var count int64
	err := s.retentionTx(ctx, userID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM scans WHERE user_id = $1`, userID)
		count = tag.RowsAffected()
		return err
	})
	return count, err
}

func (s *Store) HasClaimableScans(ctx context.Context, claimHash []byte) (bool, error) {
	var available bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM scans WHERE user_id IS NULL AND claim_hash = $1)`, claimHash).Scan(&available)
	return available, err
}

// ClaimScans imports only the current browser's anonymous reports. Lock the
// confirmed identity during transfer so a concurrent address change serializes.
func (s *Store) ClaimScans(ctx context.Context, u *User, claimHash []byte) (int64, error) {
	if len(claimHash) == 0 {
		return 0, nil
	}
	tag, err := s.Pool.Exec(ctx, `WITH recipient AS (SELECT id FROM users WHERE id = $1 AND email = $2
		AND session_version = $3 AND email_verified_at IS NOT NULL FOR SHARE)
		UPDATE scans SET user_id = recipient.id, claim_hash = NULL, anon_subject = NULL FROM recipient
		WHERE scans.user_id IS NULL AND claim_hash = $4`, u.ID, u.Email, u.SessionVersion, claimHash)
	return tag.RowsAffected(), err
}

// PurgeExpired deletes the scans past their retention date and returns
// their ids (their stored PDFs go with them).
func (s *Store) PurgeExpired(ctx context.Context) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `WITH expired AS (
		SELECT id FROM scans WHERE expires_at < now() FOR UPDATE SKIP LOCKED
	) DELETE FROM scans USING expired WHERE scans.id = expired.id RETURNING scans.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PDFWanted reports whether a stored PDF still belongs to a scan that keeps it.
func (s *Store) PDFWanted(ctx context.Context, id string) bool {
	var ok bool
	_ = s.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM scans WHERE id = $1 AND (pdf_kept OR status IN ('queued', 'running')
		OR EXISTS (SELECT 1 FROM analysis_runs r WHERE r.scan_id = scans.id AND r.status IN ('queued', 'running'))))`, id).Scan(&ok)
	return ok
}

// OrphanScans lists the scans waiting for an analysis that has no run to do
// it: the upload stored the scan, then failed before queuing the run (API
// restarted, database hiccup). Housekeeping queues them again.
func (s *Store) OrphanScans(ctx context.Context, olderThan time.Duration) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id::text FROM scans s WHERE status IN ('queued', 'running')
		AND created_at < now() - $1::interval AND NOT EXISTS (SELECT 1 FROM analysis_runs r
		  WHERE r.scan_id = s.id AND r.status IN ('queued', 'running')) LIMIT 100`, olderThan.String())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// FailScan marks a scan failed (no report can be produced).
func (s *Store) FailScan(ctx context.Context, id, code string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE scans SET status = 'failed', error_code = $2, finished_at = now()
		WHERE id = $1 AND status IN ('queued', 'running')`, id, code)
	return err
}

// DropPDF records that the PDF of a scan is no longer stored.
func (s *Store) DropPDF(ctx context.Context, id string) {
	_, _ = s.Pool.Exec(ctx, `UPDATE scans SET pdf_kept = false WHERE id = $1`, id)
}

// UserScanIDs lists a user's scans (to delete their files).
func (s *Store) UserScanIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id FROM scans WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// PurgeHousekeeping removes expired sessions, tokens and old counters.
func (s *Store) PurgeHousekeeping(ctx context.Context) error {
	for _, q := range []string{
		`DELETE FROM sessions WHERE expiry < now()`,
		`DELETE FROM login_tokens WHERE expires_at < now() - interval '1 day'`,
		`DELETE FROM usage_counters WHERE day < current_date - 30`,
		`DELETE FROM audit_log WHERE created_at < now() - interval '1 year'`, // AuditRetention
	} {
		if _, err := s.Pool.Exec(ctx, q); err != nil {
			return err
		}
	}
	return nil
}
