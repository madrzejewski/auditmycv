// Package jobargs defines the background jobs (River, on PostgreSQL) and their
// workers. The API only inserts jobs; the worker binary runs them.
//
// PDF analyses are not River jobs: runners pull them from the API
// (analysis_runs table, see internal/runnerapi).
//
//	ai       one Claude call per job, small concurrency (cost control)
//	default  periodic housekeeping (retention, sweeps)
package jobargs

import "github.com/riverqueue/river"

const QueueAI = "ai"

// AIArgs: one AI task on a scan. Kind is "cv" (CV summary) or "match" (job
// ad analysis + comparison). Subject is the quota subject to refund when
// the task fails without producing anything.
type AIArgs struct {
	ScanID  string `json:"scan_id"`
	Task    string `json:"task"`
	Subject string `json:"subject"`
	Lang    string `json:"lang,omitempty"` // language of the site ("fr", "en"): the AI writes in it
}

func (AIArgs) Kind() string { return "ai_task" }
func (AIArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueAI, MaxAttempts: 3}
}

// HousekeepingArgs: purge expired scans, sessions and orphan files.
type HousekeepingArgs struct{}

func (HousekeepingArgs) Kind() string { return "housekeeping" }
