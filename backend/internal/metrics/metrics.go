// Package metrics holds the Prometheus metrics of every binary and the small
// HTTP listener that serves them with a health check:
//
//	GET /metrics   Prometheus text format (scraped by Prometheus, VictoriaMetrics,
//	               Grafana Alloy, an OpenTelemetry collector...)
//	GET /healthz   200 "ok", or 503 with the reason
//
// This listener (METRICS_ADDR) is never published through the public proxy:
// only the monitoring network reaches it.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const ns = "atscan"

// --- API --------------------------------------------------------------------

var (
	HTTPRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "http_requests_total",
		Help: "HTTP requests served by the API, by route pattern and status code.",
	}, []string{"route", "code"})
	HTTPDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: ns, Name: "http_request_duration_seconds",
		Help:    "Time to serve an HTTP request, by route pattern.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
	}, []string{"route"})
	RunsFinished = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "analysis_runs_finished_total",
		Help: `Analyses finished, by engine version and result ("ok" or the error code).`,
	}, []string{"engine", "result"})
	RunDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: ns, Name: "analysis_run_duration_seconds",
		Help:    "Time a runner spent on one PDF (antivirus + sandbox), as reported by the runner.",
		Buckets: []float64{1, 2, 5, 10, 15, 20, 30, 45, 60, 90},
	}, []string{"engine"})
)

// --- worker -------------------------------------------------------------------

var (
	JobsFinished = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "jobs_finished_total",
		Help: "Background jobs (River) finished, by kind and outcome.",
	}, []string{"kind", "outcome"})
	JobDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: ns, Name: "job_duration_seconds",
		Help:    "Run time of background jobs, by kind.",
		Buckets: []float64{.05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120},
	}, []string{"kind"})
	JobWait = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: ns, Name: "job_queue_wait_seconds",
		Help:    "Time background jobs waited before starting, by kind.",
		Buckets: []float64{.05, .1, .5, 1, 5, 10, 30, 60, 300},
	}, []string{"kind"})
	AIRequests = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "ai_requests_total",
		Help: "Calls to the model, by model and result (ok, budget, api_error, refused, truncated, invalid).",
	}, []string{"model", "result"})
	AITokens = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "ai_tokens_total",
		Help: "Tokens billed by the model provider, by model and direction (input, output).",
	}, []string{"model", "direction"})
)

// --- runner -------------------------------------------------------------------

var (
	RunnerJobs = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "runner_jobs_total",
		Help: "Jobs handled by this runner, by result (ok, timeout, too_complex, infected, released, error).",
	}, []string{"result"})
	RunnerSandboxSeconds = prometheus.NewHistogram(prometheus.HistogramOpts{
		Namespace: ns, Name: "runner_sandbox_seconds",
		Help:    "Time one PDF spent in the sandbox.",
		Buckets: []float64{1, 2, 5, 10, 15, 20, 30, 45, 60, 90},
	})
	RunnerBusy = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: ns, Name: "runner_busy_slots",
		Help: "Sandboxes running now on this runner.",
	})
	RunnerSlots = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: ns, Name: "runner_slots",
		Help: "Parallel sandboxes this runner may run.",
	})
	RunnerLastContact = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: ns, Name: "runner_last_api_contact_timestamp_seconds",
		Help: "Last successful call to the API (Unix time).",
	})
	RunnerEngines = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Namespace: ns, Name: "runner_engine_available",
		Help: "Engine versions this runner can execute (1 per version).",
	}, []string{"version"})
	AntivirusScans = prometheus.NewCounterVec(prometheus.CounterOpts{
		Namespace: ns, Name: "antivirus_scans_total",
		Help: "ClamAV scans of uploaded PDFs, by result (clean, infected, error).",
	}, []string{"result"})
	AntivirusSeconds = prometheus.NewHistogram(prometheus.HistogramOpts{
		Namespace: ns, Name: "antivirus_scan_seconds",
		Help:    "Time of one ClamAV scan.",
		Buckets: []float64{.01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
	})
	AntivirusUp = prometheus.NewGauge(prometheus.GaugeOpts{
		Namespace: ns, Name: "antivirus_up",
		Help: "1 when clamd answers, 0 otherwise (absent without antivirus).",
	})
)

// RegisterAPI, RegisterWorker and RegisterRunner expose each binary's own
// metrics only (a runner without antivirus shows no antivirus series, so
// no alert fires for a scanner it does not have).
func RegisterAPI() {
	prometheus.MustRegister(HTTPRequests, HTTPDuration, RunsFinished, RunDuration)
}

func RegisterWorker() {
	prometheus.MustRegister(JobsFinished, JobDuration, JobWait, AIRequests, AITokens)
}

func RegisterRunner(antivirus bool) {
	prometheus.MustRegister(RunnerJobs, RunnerSandboxSeconds, RunnerBusy, RunnerSlots, RunnerLastContact, RunnerEngines)
	if antivirus {
		prometheus.MustRegister(AntivirusScans, AntivirusSeconds, AntivirusUp)
	}
}

// Version is the application version, set at build time
// (-ldflags "-X atscan/internal/metrics.Version=...").
var Version = "dev"

// Build is a constant 1 labelled with the binary and its version.
func Build(binary string) {
	promauto.NewGauge(prometheus.GaugeOpts{
		Namespace: ns, Name: "build_info", Help: "Binary and version (always 1).",
		ConstLabels: prometheus.Labels{"binary": binary, "version": Version},
	}).Set(1)
}

// Serve starts the metrics and health listener on addr (empty: disabled)
// and stops it when ctx ends. health returns nil when the process is fine.
func Serve(ctx context.Context, addr string, health func(context.Context) error, log *slog.Logger) {
	if addr == "" {
		return
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.Handler())
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if err := health(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintln(w, "unhealthy:", err)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("metrics listener", "addr", addr, "err", err)
		return
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("metrics listener stopped", "err", err)
		}
	}()
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Info("metrics and health listener", "addr", addr)
}

// Probe is the container health check: GET http://127.0.0.1<port>/path,
// success on a 2xx answer. The images have no shell or curl.
func Probe(addr, path string) error {
	if addr == "" {
		return errors.New("no listener address configured")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	c := &http.Client{Timeout: 4 * time.Second}
	resp, err := c.Get("http://" + net.JoinHostPort(host, port) + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

type routeKey struct{}

type route struct{ pattern string }

// Middleware records every request with the ServeMux pattern that served
// it (bounded cardinality: unknown paths count as "unmatched"). Wrap the
// mux itself with Route so that the pattern is known.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rt := &route{}
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		r = r.WithContext(context.WithValue(r.Context(), routeKey{}, rt))
		next.ServeHTTP(sw, r)
		p := RoutePattern(r)
		HTTPRequests.WithLabelValues(p, fmt.Sprint(sw.status)).Inc()
		HTTPDuration.WithLabelValues(p).Observe(time.Since(start).Seconds())
	})
}

// Route reports the matched pattern to Middleware. ServeMux sets
// r.Pattern on the request it was given, before calling the handler.
func Route(mux http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			// All named application routes include a method. A redirect or
			// fallback can yield a path instead of a registered pattern.
			if rt, ok := r.Context().Value(routeKey{}).(*route); ok && !strings.HasPrefix(r.Pattern, "/") {
				rt.pattern = r.Pattern
			}
		}()
		mux.ServeHTTP(w, r)
	})
}

// RoutePattern is shared by the access log, panic handler and metrics.
func RoutePattern(r *http.Request) string {
	if rt, ok := r.Context().Value(routeKey{}).(*route); ok && rt.pattern != "" {
		return rt.pattern
	}
	return "unmatched"
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int)        { s.status = code; s.ResponseWriter.WriteHeader(code) }
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
