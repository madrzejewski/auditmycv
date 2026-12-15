package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Project groups the successive versions of a CV.
type Project struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Versions  int       `json:"versions"`
	BestScore *int      `json:"best_score"`
	LastScore *int      `json:"last_score"`
}

func scanProject(row pgx.Row) (*Project, error) {
	var p Project
	if err := row.Scan(&p.ID, &p.Name, &p.CreatedAt, &p.Versions, &p.BestScore, &p.LastScore); err != nil {
		return nil, notFound(err)
	}
	return &p, nil
}

const projectSelect = `SELECT p.id, p.name, p.created_at,
	(SELECT count(*) FROM scans s WHERE s.project_id = p.id),
	(SELECT max(ats_score) FROM scans s WHERE s.project_id = p.id),
	(SELECT ats_score FROM scans s WHERE s.project_id = p.id AND s.status = 'done' ORDER BY created_at DESC LIMIT 1)
	FROM projects p`

func (s *Store) CreateProject(ctx context.Context, userID, name string) (*Project, error) {
	var id string
	if err := s.Pool.QueryRow(ctx, `INSERT INTO projects (user_id, name) VALUES ($1, $2) RETURNING id`, userID, name).Scan(&id); err != nil {
		return nil, err
	}
	return s.Project(ctx, id, userID)
}

func (s *Store) Project(ctx context.Context, id, userID string) (*Project, error) {
	return scanProject(s.Pool.QueryRow(ctx, projectSelect+` WHERE p.id = $1 AND p.user_id = $2`, id, userID))
}

func (s *Store) ListProjects(ctx context.Context, userID string) ([]*Project, error) {
	rows, err := s.Pool.Query(ctx, projectSelect+` WHERE p.user_id = $1 ORDER BY p.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) RenameProject(ctx context.Context, id, userID, name string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE projects SET name = $3 WHERE id = $1 AND user_id = $2`, id, userID, name)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// DeleteProject detaches its reports and restores their individual retention dates.
func (s *Store) DeleteProject(ctx context.Context, id, userID string, retention time.Duration) error {
	return s.retentionTx(ctx, userID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE scans SET expires_at = CASE WHEN keep OR share_slug IS NOT NULL
			THEN NULL ELSE created_at + $3::interval END WHERE project_id = $1 AND user_id = $2`, id, userID, retention.String())
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM projects WHERE id = $1 AND user_id = $2`, id, userID)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
}

// ProjectScans returns the versions of a project, oldest first.
func (s *Store) ProjectScans(ctx context.Context, projectID, userID string) ([]*Scan, error) {
	if _, err := s.Project(ctx, projectID, userID); err != nil {
		return nil, err // not the user's project: not found, not an empty list
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+scanCols+` FROM scans WHERE project_id = $1 AND user_id = $2 ORDER BY created_at`,
		projectID, userID)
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

// MoveScan puts a scan in a project (labelled as its next version) or out of
// any project (projectID nil).
func (s *Store) MoveScan(ctx context.Context, scanID, userID string, projectID *string, retention time.Duration) error {
	return s.retentionTx(ctx, userID, func(tx pgx.Tx) error {
		var old *string
		err := tx.QueryRow(ctx, `SELECT project_id FROM scans WHERE id = $1 AND user_id = $2`, scanID, userID).Scan(&old)
		if err != nil {
			return notFound(err)
		}
		tag, err := tx.Exec(ctx, `UPDATE scans SET project_id = $3::uuid,
			version_label = CASE WHEN $3::uuid IS NULL THEN NULL
			  ELSE 'v' || (SELECT count(*) + 1 FROM scans WHERE project_id = $3::uuid AND id <> $1) END
			WHERE id = $1 AND user_id = $2
			  AND ($3::uuid IS NULL OR EXISTS (SELECT 1 FROM projects WHERE id = $3::uuid AND user_id = $2))`,
			scanID, userID, projectID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return recomputeExpiry(ctx, tx, scanID, old, projectID, retention)
	})
}
