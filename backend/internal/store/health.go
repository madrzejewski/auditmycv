package store

import (
	"context"
	"time"
)

// Health is what the status page needs, in one cheap query.
type Health struct {
	WorkerAlive      bool       // the worker holds River's leadership (renewed every few seconds)
	LastHousekeeping *time.Time // last periodic housekeeping job finished
	RunnersAlive     int        // enabled runners seen in the last 2 minutes
	RunnersTotal     int
	Queued           int
	Stuck            int
	OldestQueued     *time.Time
	Engine           *string // newest published engine
	AITokensToday    int64
}

func (s *Store) Health(ctx context.Context) (*Health, error) {
	h := &Health{}
	err := s.Pool.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM river_leader WHERE expires_at > now()),
		(SELECT max(finalized_at) FROM river_job WHERE kind = 'housekeeping' AND state = 'completed'),
		(SELECT count(*) FROM runners WHERE enabled AND last_seen_at > now() - interval '2 minutes'),
		(SELECT count(*) FROM runners WHERE enabled),
		(SELECT count(*) FROM analysis_runs WHERE status = 'queued'),
		(SELECT count(*) FROM analysis_runs WHERE (status = 'queued' AND created_at < now() - $1::interval)
			OR (status = 'running' AND lease_until < now())),
		(SELECT min(created_at) FROM analysis_runs WHERE status = 'queued'),
		(SELECT version FROM engine_versions WHERE retired_at IS NULL ORDER BY `+semverOrder+` LIMIT 1),
		(SELECT coalesce(sum(input_tokens + output_tokens), 0) FROM ai_spend WHERE day = current_date)`,
		StuckQueued.String()).Scan(&h.WorkerAlive, &h.LastHousekeeping, &h.RunnersAlive, &h.RunnersTotal,
		&h.Queued, &h.Stuck, &h.OldestQueued, &h.Engine, &h.AITokensToday)
	return h, err
}

// Ping checks the database connection.
func (s *Store) Ping(ctx context.Context) error {
	return s.Pool.Ping(ctx)
}

// ServiceErrorCodes are failures of the service itself, not of the file:
// they count against the public success rate. Timeouts, oversized, hostile,
// encrypted or infected files are the file's doing.
var ServiceErrorCodes = []string{"internal", "invalid_report", "engine_mismatch", "file_missing", "antivirus_missing"}

// PublicStats are the analysis figures of the public status page.
type PublicStats struct {
	Analyses       int      // finished in the last 24 hours
	ServiceErrors  int      // of which failed because of the service
	MedianSeconds  *float64 // time on a runner, successful analyses
	P95Seconds     *float64
	WaitMedianSecs *float64 // time in the queue before a runner took it
	Days           []PublicDay
}

type PublicDay struct {
	Day           time.Time
	Analyses      int
	ServiceErrors int
}

func (s *Store) PublicStats(ctx context.Context, days int) (*PublicStats, error) {
	p := &PublicStats{}
	err := s.Pool.QueryRow(ctx, `SELECT count(*),
		count(*) FILTER (WHERE status = 'failed' AND error_code = ANY($1)),
		percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ms) FILTER (WHERE status = 'done') / 1000,
		percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms) FILTER (WHERE status = 'done') / 1000,
		percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM started_at - created_at)) FILTER (WHERE started_at IS NOT NULL)
		FROM analysis_runs WHERE status IN ('done', 'failed') AND finished_at > now() - interval '24 hours'`,
		ServiceErrorCodes).Scan(&p.Analyses, &p.ServiceErrors, &p.MedianSeconds, &p.P95Seconds, &p.WaitMedianSecs)
	if err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT d::date, count(r.id),
		count(r.id) FILTER (WHERE r.status = 'failed' AND r.error_code = ANY($1))
		FROM generate_series(current_date - ($2::int - 1), current_date, interval '1 day') d
		LEFT JOIN analysis_runs r ON r.status IN ('done', 'failed') AND r.finished_at >= d AND r.finished_at < d + interval '1 day'
		GROUP BY d ORDER BY d`, ServiceErrorCodes, days)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d PublicDay
		if err := rows.Scan(&d.Day, &d.Analyses, &d.ServiceErrors); err != nil {
			return nil, err
		}
		p.Days = append(p.Days, d)
	}
	return p, rows.Err()
}
