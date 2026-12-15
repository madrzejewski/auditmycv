// Command worker runs the control-plane jobs: AI tasks, retention
// and requeueing analyses whose runner disappeared. It needs the database
// and the secrets; PDF analyses run on runners (cmd/runner), elsewhere.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"atscan/internal/ai"
	"atscan/internal/config"
	"atscan/internal/jobargs"
	"atscan/internal/jobs"
	"atscan/internal/metrics"
	"atscan/internal/storage"
	"atscan/internal/store"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		// Container health check: the metrics listener answers /healthz.
		addr := os.Getenv("METRICS_ADDR")
		if addr == "" {
			addr = ":9101"
		}
		if err := metrics.Probe(addr, "/healthz"); err != nil {
			fmt.Fprintln(os.Stderr, "unhealthy:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(log); err != nil {
		log.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}

func envInt(key string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(key)); err == nil && v > 0 {
		return v
	}
	return def
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx, cfg.Limits.Retention); err != nil {
		return err
	}
	files, err := storage.New(cfg.StorageDir, cfg.StorageKey)
	if err != nil {
		return err
	}
	deps := &jobs.Deps{
		Cfg: cfg, Store: st, Files: files, Log: log,
		AI: ai.New(cfg.AI.APIKey, cfg.AI.Model, cfg.AI.MaxInputChars, cfg.AI.DailyTokenBudget, st),
	}

	client, err := river.NewClient[pgx.Tx](riverpgxv5.New(st.Pool), &river.Config{
		Logger: log,
		Queues: map[string]river.QueueConfig{
			// AI calls: low concurrency is a cost and abuse control.
			jobargs.QueueAI:    {MaxWorkers: envInt("AI_CONCURRENCY", 4)},
			river.QueueDefault: {MaxWorkers: 1},
		},
		Workers: jobs.Workers(deps),
		PeriodicJobs: []*river.PeriodicJob{
			river.NewPeriodicJob(river.PeriodicInterval(time.Minute),
				func() (river.JobArgs, *river.InsertOpts) { return jobargs.HousekeepingArgs{}, nil },
				&river.PeriodicJobOpts{RunOnStart: true}),
		},
	})
	if err != nil {
		return err
	}
	metrics.Build("worker")
	metrics.RegisterWorker()
	prometheus.MustRegister(&stateCollector{st: st, budget: cfg.AI.DailyTokenBudget, log: log})
	events, cancelEvents := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed,
		river.EventKindJobCancelled, river.EventKindJobSnoozed)
	defer cancelEvents()
	go func() {
		for ev := range events {
			kind := ev.Job.Kind
			outcome := map[river.EventKind]string{
				river.EventKindJobCompleted: "completed", river.EventKindJobFailed: "failed",
				river.EventKindJobCancelled: "cancelled", river.EventKindJobSnoozed: "snoozed",
			}[ev.Kind]
			metrics.JobsFinished.WithLabelValues(kind, outcome).Inc()
			if ev.JobStats != nil {
				metrics.JobDuration.WithLabelValues(kind).Observe(ev.JobStats.RunDuration.Seconds())
				metrics.JobWait.WithLabelValues(kind).Observe(ev.JobStats.QueueWaitDuration.Seconds())
			}
		}
	}()
	metrics.Serve(ctx, cfg.MetricsAddr, st.Ping, log)
	if err := client.Start(ctx); err != nil {
		return err
	}
	log.Info("worker started", "ai", cfg.AIEnabled())
	<-ctx.Done()
	stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return client.Stop(stopCtx)
}
