// Package jobs holds the workers of the background jobs (see jobargs).
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/riverqueue/river"

	"atscan/internal/ai"
	"atscan/internal/config"
	"atscan/internal/jobargs"
	"atscan/internal/maint"
	"atscan/internal/match"
	"atscan/internal/report"
	"atscan/internal/storage"
	"atscan/internal/store"
)

type Deps struct {
	Cfg   *config.Config
	Store *store.Store
	Files *storage.Store
	AI    *ai.Client
	Log   *slog.Logger
}

// Workers registers every worker.
func Workers(d *Deps) *river.Workers {
	w := river.NewWorkers()
	river.AddWorker(w, &AIWorker{d: d})
	river.AddWorker(w, &HousekeepingWorker{d: d})
	return w
}

// --- AI tasks ---------------------------------------------------------------

type AIWorker struct {
	river.WorkerDefaults[jobargs.AIArgs]
	d *Deps
}

func (w *AIWorker) Timeout(*river.Job[jobargs.AIArgs]) time.Duration { return 3 * time.Minute }

func (w *AIWorker) Work(ctx context.Context, job *river.Job[jobargs.AIArgs]) error {
	a := job.Args
	scan, err := w.d.Store.ScanByID(ctx, a.ScanID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	var rep report.Report
	if scan.Status != "done" || json.Unmarshal(scan.Report, &rep) != nil || rep.Text == "" {
		return w.giveUp(ctx, a, "no_text")
	}
	_ = w.d.Store.SetAIStatus(ctx, a.ScanID, a.Task, "running")

	switch a.Task {
	case "cv":
		err = w.cv(ctx, scan, &rep, a.Lang)
	case "match":
		err = w.match(ctx, scan, &rep, a.Lang)
	default:
		return nil
	}
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ai.ErrBudget), errors.Is(err, ai.ErrDisabled):
		return w.giveUp(ctx, a, errCode(err))
	case errors.Is(err, ai.ErrRefused), errors.Is(err, ai.ErrOutput):
		// The model answered (tokens paid): final, and the quota is kept.
		_ = w.d.Store.SetAIStatus(ctx, a.ScanID, a.Task, "failed:"+errCode(err))
		return nil
	case job.Attempt >= job.MaxAttempts:
		w.d.Log.Error("ai task failed", "scan", a.ScanID, "task", a.Task, "err", err)
		return w.giveUp(ctx, a, "error")
	}
	return err // transient: retry
}

func (w *AIWorker) cv(ctx context.Context, scan *store.Scan, rep *report.Report, lang string) error {
	res, err := w.d.AI.AnalyzeCV(ctx, rep.Text, lang)
	if err != nil {
		return err
	}
	data, _ := json.Marshal(res)
	return w.d.Store.SetAIResult(ctx, scan.ID, "cv", data)
}

// match analyzes the job ad (once) and compares it with the CV.
func (w *AIWorker) match(ctx context.Context, scan *store.Scan, rep *report.Report, lang string) error {
	if scan.JobText == nil || *scan.JobText == "" {
		return errors.New("no job ad")
	}
	var job ai.JobAnalysis
	if len(scan.AIJob) == 0 || json.Unmarshal(scan.AIJob, &job) != nil {
		res, err := w.d.AI.AnalyzeJob(ctx, *scan.JobText, lang)
		if err != nil {
			return err
		}
		job = *res
		data, _ := json.Marshal(res)
		if err := w.d.Store.SetAIResult(ctx, scan.ID, "job", data); err != nil {
			return err
		}
	}
	sem, err := w.d.AI.CompareCV(ctx, rep.Text, &job)
	if err != nil {
		return err
	}
	det := match.Compute(rep.Text, job.MustHave, job.NiceToHave, job.Keywords, &sem.Score)
	data, _ := json.Marshal(struct {
		match.Result
		AI *ai.MatchAnalysis `json:"ai"`
	}{det, sem})
	return w.d.Store.SetAIResult(ctx, scan.ID, "match", data)
}

func (w *AIWorker) giveUp(ctx context.Context, a jobargs.AIArgs, code string) error {
	_ = w.d.Store.SetAIStatus(ctx, a.ScanID, a.Task, "failed:"+code)
	if a.Subject != "" {
		w.d.Store.RefundQuota(ctx, a.Subject, "ai")
	}
	return nil
}

func errCode(err error) string {
	switch {
	case errors.Is(err, ai.ErrBudget):
		return "budget"
	case errors.Is(err, ai.ErrDisabled):
		return "disabled"
	case errors.Is(err, ai.ErrRefused):
		return "refused"
	case errors.Is(err, ai.ErrOutput):
		return "output"
	}
	return "error"
}

// --- housekeeping -----------------------------------------------------------

type HousekeepingWorker struct {
	river.WorkerDefaults[jobargs.HousekeepingArgs]
	d *Deps
}

func (w *HousekeepingWorker) Work(ctx context.Context, _ *river.Job[jobargs.HousekeepingArgs]) error {
	rep, err := maint.Housekeep(ctx, w.d.Store, w.d.Files, w.d.Log)
	if err != nil {
		return err
	}
	if rep != (maint.Report{}) {
		w.d.Log.Info("housekeeping", "report", rep)
	}
	return nil
}
