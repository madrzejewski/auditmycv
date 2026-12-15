package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrQuota is returned when a daily limit is reached.
var ErrQuota = errors.New("daily quota reached")

// TakeQuota atomically counts one use of kind for subject today, unless the
// limit is reached. The UPSERT + WHERE makes it race-free without locks.
func (s *Store) TakeQuota(ctx context.Context, subject, kind string, limit int) (used int, err error) {
	if limit <= 0 {
		return 0, ErrQuota
	}
	err = s.Pool.QueryRow(ctx, `INSERT INTO usage_counters (subject, day, kind, count) VALUES ($1, current_date, $2, 1)
		ON CONFLICT (subject, day, kind) DO UPDATE SET count = usage_counters.count + 1
		WHERE usage_counters.count < $3
		RETURNING count`, subject, kind, limit).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return limit, ErrQuota
	}
	return used, err
}

// RefundQuota gives back one use (the work failed before costing anything).
func (s *Store) RefundQuota(ctx context.Context, subject, kind string) {
	_, _ = s.Pool.Exec(ctx, `UPDATE usage_counters SET count = greatest(count - 1, 0)
		WHERE subject = $1 AND day = current_date AND kind = $2`, subject, kind)
}

func (s *Store) QuotaUsage(ctx context.Context, subject string) (map[string]int, error) {
	rows, err := s.Pool.Query(ctx, `SELECT kind, count FROM usage_counters WHERE subject = $1 AND day = current_date`, subject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var k string
		var c int
		if err := rows.Scan(&k, &c); err != nil {
			return nil, err
		}
		out[k] = c
	}
	return out, rows.Err()
}

// AITokensToday is the global AI spend of the day (input + output tokens).
func (s *Store) AITokensToday(ctx context.Context) (int64, error) {
	var n int64
	err := s.Pool.QueryRow(ctx, `SELECT coalesce(sum(input_tokens + output_tokens), 0) FROM ai_spend WHERE day = current_date`).Scan(&n)
	return n, err
}

// ReserveAITokens books tokens against the day's budget, atomically (one
// row per day, updated in place): false when they do not fit.
func (s *Store) ReserveAITokens(ctx context.Context, in, out, budget int64) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO ai_spend (day, calls, input_tokens, output_tokens)
		SELECT current_date, 0, $1::bigint, $2::bigint WHERE $1::bigint + $2::bigint <= $3::bigint
		ON CONFLICT (day) DO UPDATE SET input_tokens = ai_spend.input_tokens + $1::bigint,
		  output_tokens = ai_spend.output_tokens + $2::bigint
		WHERE ai_spend.input_tokens + ai_spend.output_tokens + $1::bigint + $2::bigint <= $3::bigint`, in, out, budget)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// AdjustAISpend corrects a reservation with the real usage (deltas may be
// negative) and counts the call.
func (s *Store) AdjustAISpend(ctx context.Context, calls, in, out int64) error {
	_, err := s.Pool.Exec(ctx, `UPDATE ai_spend SET calls = calls + $1::bigint, input_tokens = input_tokens + $2::bigint,
		output_tokens = output_tokens + $3::bigint WHERE day = current_date`, calls, in, out)
	return err
}
