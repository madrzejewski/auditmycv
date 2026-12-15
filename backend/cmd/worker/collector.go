package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"atscan/internal/store"
)

// stateCollector exposes the state kept in the database (queue, runners,
// accounts, AI spend) at scrape time. Only the worker serves it: one series
// per value, whatever the number of API instances. Cached 15 s.
type stateCollector struct {
	st     *store.Store
	budget int64
	log    *slog.Logger

	mu   sync.Mutex
	at   time.Time
	ov   *store.Overview
	h    *store.Health
	errs float64
}

var (
	descRuns         = prometheus.NewDesc("atscan_analysis_runs", "Analyses by state (queued, running, stuck).", []string{"state"}, nil)
	descOldest       = prometheus.NewDesc("atscan_analysis_queue_oldest_seconds", "Age of the oldest queued analysis (0: empty queue).", nil, nil)
	descRunners      = prometheus.NewDesc("atscan_runners", "Enabled runners, by state (online: seen in the last 2 minutes).", []string{"state"}, nil)
	descRuns24h      = prometheus.NewDesc("atscan_analysis_runs_24h", "Analyses of the last 24 hours, by status and error code.", []string{"status", "error_code"}, nil)
	descUsers        = prometheus.NewDesc("atscan_users", "Accounts.", nil, nil)
	descScans        = prometheus.NewDesc("atscan_scans", "Stored reports, by kind (all, anonymous, shared).", []string{"kind"}, nil)
	descScansToday   = prometheus.NewDesc("atscan_scans_today", "Reports created today.", nil, nil)
	descUsersToday   = prometheus.NewDesc("atscan_users_today", "Accounts created today.", nil, nil)
	descPendingPurge = prometheus.NewDesc("atscan_scans_expired_pending_purge", "Expired reports not purged yet.", nil, nil)
	descJobsPending  = prometheus.NewDesc("atscan_jobs_pending", "Background jobs waiting or running.", nil, nil)
	descJobsFailed   = prometheus.NewDesc("atscan_jobs_discarded_24h", "Background jobs given up in the last 24 hours.", nil, nil)
	descAITokens     = prometheus.NewDesc("atscan_ai_tokens_today", "AI tokens spent today (input + output, all users).", nil, nil)
	descAIBudget     = prometheus.NewDesc("atscan_ai_daily_token_budget", "Daily AI token budget.", nil, nil)
	descWorkerLeader = prometheus.NewDesc("atscan_worker_leader", "1 when a worker holds the job queue's leadership.", nil, nil)
	descHousekeeping = prometheus.NewDesc("atscan_housekeeping_last_success_timestamp_seconds", "Last periodic housekeeping finished (Unix time).", nil, nil)
	descEngine       = prometheus.NewDesc("atscan_engine_published_info", "Newest published engine version (always 1).", []string{"version"}, nil)
	descScrapeErrors = prometheus.NewDesc("atscan_state_scrape_errors_total", "Failed database reads for these metrics.", nil, nil)
)

func (c *stateCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{descRuns, descOldest, descRunners, descRuns24h, descUsers, descScans, descScansToday,
		descUsersToday, descPendingPurge, descJobsPending, descJobsFailed, descAITokens, descAIBudget, descWorkerLeader,
		descHousekeeping, descEngine, descScrapeErrors} {
		ch <- d
	}
}

func (c *stateCollector) Collect(ch chan<- prometheus.Metric) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ov == nil || time.Since(c.at) > 15*time.Second {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		ov, err1 := c.st.AdminOverview(ctx)
		h, err2 := c.st.Health(ctx)
		cancel()
		if err1 != nil || err2 != nil {
			c.errs++
			c.log.Warn("state metrics", "overview", err1, "health", err2)
		} else {
			c.ov, c.h, c.at = ov, h, time.Now()
		}
	}
	ch <- prometheus.MustNewConstMetric(descScrapeErrors, prometheus.CounterValue, c.errs)
	ov, h := c.ov, c.h
	if ov == nil || h == nil {
		return
	}
	g := func(d *prometheus.Desc, v float64, labels ...string) {
		ch <- prometheus.MustNewConstMetric(d, prometheus.GaugeValue, v, labels...)
	}
	g(descRuns, float64(ov.Queued), "queued")
	g(descRuns, float64(ov.Running), "running")
	g(descRuns, float64(ov.Stuck), "stuck")
	oldest := 0.0
	if ov.OldestQueued != nil {
		oldest = time.Since(*ov.OldestQueued).Seconds()
	}
	g(descOldest, oldest)
	g(descRunners, float64(h.RunnersAlive), "online")
	g(descRunners, float64(h.RunnersTotal-h.RunnersAlive), "offline")
	for st, n := range ov.Runs24h {
		if st != "failed" {
			g(descRuns24h, float64(n), st, "")
		}
	}
	for code, n := range ov.Errors24h {
		g(descRuns24h, float64(n), "failed", code)
	}
	g(descUsers, float64(ov.Users))
	g(descUsersToday, float64(ov.UsersToday))
	g(descScans, float64(ov.Scans), "all")
	g(descScans, float64(ov.AnonScans), "anonymous")
	g(descScans, float64(ov.Shared), "shared")
	g(descScansToday, float64(ov.ScansToday))
	g(descPendingPurge, float64(ov.PendingPurge))
	g(descJobsPending, float64(ov.PendingJobs))
	g(descJobsFailed, float64(ov.FailedJobs24h))
	g(descAITokens, float64(h.AITokensToday))
	g(descAIBudget, float64(c.budget))
	leader := 0.0
	if h.WorkerAlive {
		leader = 1
	}
	g(descWorkerLeader, leader)
	if h.LastHousekeeping != nil {
		g(descHousekeeping, float64(h.LastHousekeeping.Unix()))
	}
	if h.Engine != nil {
		g(descEngine, 1, *h.Engine)
	}
}
