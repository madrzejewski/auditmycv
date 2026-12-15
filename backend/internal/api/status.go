package api

// Health and status endpoints, for container orchestrators, external
// uptime monitors (Uptime Kuma, UptimeRobot, Better Stack, Gatus...) and the
// public status page of the site (/statut, /en/status), which reads
// /status.json:
//
//	GET /healthz              liveness: the process answers (no dependency checked)
//	GET /readyz               readiness: the database answers
//	GET /status.json          every component, figures of the last 24 hours and
//	                          30 days, versions; 503 when a component is down
//	GET /status/{component}   one component as text: 200 "ok" / "degraded: ...",
//	                          503 "down: ..." (?strict=1: degraded is 503 too)
//	GET /status               redirects to the site's status page
//
// Everything here is public on purpose: states, counts and versions, never a
// machine name, an address or anything about a user. Cached a few seconds:
// monitors polling every 30 s cost one small query.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"atscan/internal/httpx"
	"atscan/internal/metrics"
	"atscan/internal/store"
)

const (
	statusOK       = "ok"
	statusDegraded = "degraded"
	statusDown     = "down"
)

// component: Detail is a sentence for monitors and logs; Facts are
// the figures behind it, which the site words in each language.
type component struct {
	Name   string         `json:"name"`
	Status string         `json:"status"`
	Detail string         `json:"detail"`
	Facts  map[string]any `json:"facts,omitempty"`
}

type statusReport struct {
	Status     string         `json:"status"`
	CheckedAt  time.Time      `json:"checked_at"`
	Components []component    `json:"components"`
	Versions   statusVersions `json:"versions"`
	Last24h    *statusPeriod  `json:"last_24h,omitempty"`
	Days       []statusDay    `json:"days,omitempty"` // the last 30, oldest first
}

type statusVersions struct {
	App       string        `json:"app"`
	Engine    string        `json:"engine,omitempty"`
	Antivirus *antivirusVer `json:"antivirus,omitempty"`
}

type antivirusVer struct {
	Engine     string    `json:"engine"`
	Signatures string    `json:"signatures"`
	SeenAt     time.Time `json:"seen_at"`
}

type statusPeriod struct {
	Analyses       int      `json:"analyses"`
	ServiceErrors  int      `json:"service_errors"`
	SuccessRate    *float64 `json:"success_rate"` // without the file's own failures; null without analyses
	MedianSeconds  *float64 `json:"median_seconds"`
	P95Seconds     *float64 `json:"p95_seconds"`
	WaitMedianSecs *float64 `json:"queue_wait_median_seconds"`
}

type statusDay struct {
	Day           string `json:"day"`
	Analyses      int    `json:"analyses"`
	ServiceErrors int    `json:"service_errors"`
}

type statusCache struct {
	mu  sync.Mutex
	at  time.Time
	rep *statusReport

	statsAt time.Time
	stats   *store.PublicStats

	// Runners that announced an antivirus, by name (last request seen), and
	// the scanner version of the last clean file.
	avMu sync.Mutex
	av   map[string]time.Time
	avV  *antivirusVer
}

func (c *statusCache) sawAntivirus(runner string) {
	c.avMu.Lock()
	defer c.avMu.Unlock()
	if c.av == nil {
		c.av = map[string]time.Time{}
	}
	c.av[runner] = time.Now()
}

func (c *statusCache) sawScanner(engine, signatures string) {
	c.avMu.Lock()
	defer c.avMu.Unlock()
	c.avV = &antivirusVer{Engine: engine, Signatures: signatures, SeenAt: time.Now().UTC()}
}

func (c *statusCache) antivirusRunners() (int, *antivirusVer) {
	c.avMu.Lock()
	defer c.avMu.Unlock()
	n := 0
	for name, at := range c.av {
		if time.Since(at) < 45*time.Second { // runners poll every few seconds
			n++
		} else {
			delete(c.av, name)
		}
	}
	return n, c.avV
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "ok")
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if err := s.store.Ping(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintln(w, "database unreachable")
		return
	}
	fmt.Fprintln(w, "ok")
}

// statusSnapshot computes (or returns the cached) state of every component.
func (s *Server) statusSnapshot(ctx context.Context) *statusReport {
	s.status.mu.Lock()
	defer s.status.mu.Unlock()
	if s.status.rep != nil && time.Since(s.status.at) < 10*time.Second {
		return s.status.rep
	}
	rep := &statusReport{CheckedAt: time.Now().UTC(), Versions: statusVersions{App: metrics.Version}}
	add := func(name, status, detail string, facts map[string]any) {
		rep.Components = append(rep.Components, component{Name: name, Status: status, Detail: detail, Facts: facts})
	}
	add("api", statusOK, "Responding.", nil)

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	h, err := s.store.Health(ctx)
	if err != nil {
		add("database", statusDown, "Unreachable.", nil)
		for _, c := range []string{"worker", "runners", "queue"} {
			add(c, statusDown, "Unknown: database unreachable.", nil)
		}
	} else {
		add("database", statusOK, "Responding.", nil)

		var housekeeping any
		if h.LastHousekeeping != nil {
			housekeeping = int(time.Since(*h.LastHousekeeping).Seconds())
		}
		wf := map[string]any{"housekeeping_age_seconds": housekeeping}
		switch {
		case !h.WorkerAlive:
			add("worker", statusDown, "No active worker (AI, housekeeping, requeueing analyses).", wf)
		case h.LastHousekeeping == nil || time.Since(*h.LastHousekeeping) > 5*time.Minute:
			add("worker", statusDegraded, "Active, but housekeeping is late.", wf)
		default:
			add("worker", statusOK, "Active.", wf)
		}

		rf := map[string]any{"online": h.RunnersAlive, "total": h.RunnersTotal}
		switch {
		case h.RunnersAlive == 0:
			add("runners", statusDown, fmt.Sprintf("None online (%d registered).", h.RunnersTotal), rf)
		case h.RunnersAlive < h.RunnersTotal:
			add("runners", statusDegraded, fmt.Sprintf("%d online out of %d.", h.RunnersAlive, h.RunnersTotal), rf)
		default:
			add("runners", statusOK, fmt.Sprintf("%d online.", h.RunnersAlive), rf)
		}

		n, ver := s.status.antivirusRunners()
		rep.Versions.Antivirus = ver
		if s.cfg.AntivirusRequired {
			af := map[string]any{"runners": n}
			if n == 0 {
				add("antivirus", statusDown, "No runner with a working antivirus.", af)
			} else {
				add("antivirus", statusOK, fmt.Sprintf("Active on %d runner(s).", n), af)
			}
		}

		var wait time.Duration
		if h.OldestQueued != nil {
			wait = time.Since(*h.OldestQueued)
		}
		qf := map[string]any{"waiting": h.Queued, "stuck": h.Stuck, "oldest_seconds": int(wait.Seconds())}
		switch {
		case wait > 10*time.Minute:
			add("queue", statusDown, fmt.Sprintf("%d queued, the oldest for %s.", h.Queued, wait.Round(time.Second)), qf)
		case wait > 2*time.Minute || h.Stuck > 0:
			add("queue", statusDegraded, fmt.Sprintf("%d queued, %d stuck, waiting %s.", h.Queued, h.Stuck, wait.Round(time.Second)), qf)
		default:
			add("queue", statusOK, fmt.Sprintf("%d queued.", h.Queued), qf)
		}

		if h.Engine == nil {
			add("engine", statusDown, "No version published.", nil)
		} else {
			rep.Versions.Engine = *h.Engine
			add("engine", statusOK, "Version "+*h.Engine+".", map[string]any{"version": *h.Engine})
		}

		if s.cfg.AIEnabled() {
			if h.AITokensToday >= s.cfg.AI.DailyTokenBudget {
				add("ai", statusDegraded, "Daily budget spent: back tomorrow.", map[string]any{"budget_spent": true})
			} else {
				add("ai", statusOK, "Available.", map[string]any{"budget_spent": false})
			}
		}

		// Analysis figures: heavier, refreshed every minute.
		if s.status.stats == nil || time.Since(s.status.statsAt) > time.Minute {
			if st, err := s.store.PublicStats(ctx, 30); err == nil {
				s.status.stats, s.status.statsAt = st, time.Now()
			} else {
				s.log.Warn("status stats", "err", err)
			}
		}
		if st := s.status.stats; st != nil {
			p := &statusPeriod{Analyses: st.Analyses, ServiceErrors: st.ServiceErrors,
				MedianSeconds: st.MedianSeconds, P95Seconds: st.P95Seconds, WaitMedianSecs: st.WaitMedianSecs}
			if st.Analyses > 0 {
				rate := float64(st.Analyses-st.ServiceErrors) / float64(st.Analyses)
				p.SuccessRate = &rate
			}
			rep.Last24h = p
			for _, d := range st.Days {
				rep.Days = append(rep.Days, statusDay{Day: d.Day.Format("2006-01-02"), Analyses: d.Analyses, ServiceErrors: d.ServiceErrors})
			}
		}
	}

	rep.Status = statusOK
	for _, c := range rep.Components {
		if c.Status == statusDown {
			rep.Status = statusDown
			break
		}
		if c.Status == statusDegraded {
			rep.Status = statusDegraded
		}
	}
	s.status.rep, s.status.at = rep, time.Now()
	return rep
}

func httpStatus(status string, strict bool) int {
	if status == statusDown || (strict && status == statusDegraded) {
		return http.StatusServiceUnavailable
	}
	return http.StatusOK
}

func (s *Server) handleStatusJSON(w http.ResponseWriter, r *http.Request) {
	rep := s.statusSnapshot(r.Context())
	w.Header().Set("Cache-Control", "no-cache")
	httpx.JSON(w, httpStatus(rep.Status, r.URL.Query().Has("strict")), rep)
}

// handleStatusPage sends people to the site's status page, in their language.
func (s *Server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	to := "/statut"
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "en") {
		to = "/en/status"
	}
	http.Redirect(w, r, to, http.StatusFound)
}

func (s *Server) handleStatusComponent(w http.ResponseWriter, r *http.Request) {
	rep := s.statusSnapshot(r.Context())
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	for _, c := range rep.Components {
		if c.Name == r.PathValue("component") {
			w.WriteHeader(httpStatus(c.Status, r.URL.Query().Has("strict")))
			if c.Status == statusOK {
				fmt.Fprintln(w, "ok")
			} else {
				fmt.Fprintf(w, "%s: %s\n", c.Status, c.Detail)
			}
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprintln(w, "unknown component")
}
