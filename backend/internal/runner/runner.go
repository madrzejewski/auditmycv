// Package runner is the agent installed on each analysis machine. It
// registers once with the API, then pulls jobs, runs each PDF in a fresh
// sandbox with the requested engine version, and sends the report back.
//
// It needs: the API URL, its runner token (from registration), the engine
// images it holds, and a sandbox (docker with gVisor or Kata). It has
// no database access and no other secret.
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"atscan/internal/antivirus"
	"atscan/internal/metrics"
	"atscan/internal/runnerapi"
	"atscan/internal/sandbox"
)

type Config struct {
	APIURL string        // https://atscan.example
	Token  string        // runner token
	Slots  int           // parallel sandboxes on this machine
	Images []string      // engine images this runner holds (docker driver)
	Poll   time.Duration // idle polling interval

	// VersionFile: process driver, the engine version installed next to the
	// runner (the all-in-one image's /opt/atscan/VERSION).
	VersionFile string
	// Antivirus scans every PDF before the sandbox (SaaS); nil: no scan.
	Antivirus *antivirus.ClamAV
}

type Runner struct {
	cfg     Config
	sandbox sandbox.Runner
	driver  string
	docker  string
	http    *http.Client
	log     *slog.Logger

	mu   sync.Mutex
	caps []runnerapi.Capability

	lastContact atomic.Int64 // Unix time of the last successful API call
	av          avState
}

// avState caches clamd's health and version (checked at most every 15 s).
type avState struct {
	mu        sync.Mutex
	checked   time.Time
	up        bool
	known     bool // checked at least once (log the first state, then changes)
	engine    string
	sigs      string
	lastError string
}

func New(cfg Config, sb sandbox.Runner, driver, dockerBin string, log *slog.Logger) *Runner {
	return &Runner{cfg: cfg, sandbox: sb, driver: driver, docker: dockerBin, log: log,
		http: &http.Client{Timeout: 60 * time.Second}}
}

// Register exchanges the registration token for a runner token.
func Register(ctx context.Context, apiURL, registrationToken, name string, labels map[string]string) (*runnerapi.RegisterResponse, error) {
	body, _ := json.Marshal(runnerapi.RegisterRequest{RegistrationToken: registrationToken, Name: name, Labels: labels})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(apiURL, "/")+runnerapi.Prefix+"/register", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("register: status %d: %s", resp.StatusCode, msg)
	}
	var out runnerapi.RegisterResponse
	return &out, json.NewDecoder(resp.Body).Decode(&out)
}

// Discover lists the engine versions this machine can run. Docker: the
// "org.atscan.engine.version" label of each configured image (pulled by
// Ansible), and its digest. Process: the installed engine's VERSION file.
func (r *Runner) Discover(ctx context.Context) []runnerapi.Capability {
	var caps []runnerapi.Capability
	if r.driver == "process" {
		b, err := os.ReadFile(r.cfg.VersionFile)
		v := strings.TrimSpace(string(b))
		if err != nil || v == "" {
			r.log.Warn("engine version file not readable", "file", r.cfg.VersionFile, "err", err)
			return nil
		}
		return []runnerapi.Capability{{Version: v, Image: "atscan-analyzer:" + v + " (local)"}}
	}
	for _, image := range r.cfg.Images {
		// version|image id|repo digests (empty for a locally built image)
		out, err := exec.CommandContext(ctx, r.docker, "image", "inspect", "--format",
			`{{index .Config.Labels "org.atscan.engine.version"}}|{{.Id}}|{{range .RepoDigests}}{{.}},{{end}}`, image).Output()
		if err != nil {
			r.log.Warn("engine image not available", "image", image, "err", err)
			continue
		}
		parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
		if len(parts) < 2 || parts[0] == "" || parts[0] == "dev" || strings.HasPrefix(parts[0], "<no") {
			r.log.Warn("engine image without version label, ignored", "image", image)
			continue
		}
		digest := parts[1] // the image id, unless the registry digest is known
		if len(parts) == 3 && parts[2] != "" {
			first := strings.Split(parts[2], ",")[0]
			if i := strings.LastIndex(first, "@"); i >= 0 {
				digest = first[i+1:]
			}
		}
		caps = append(caps, runnerapi.Capability{Version: parts[0], Image: image, Digest: digest})
	}
	return caps
}

func (r *Runner) capabilities() []runnerapi.Capability {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.caps
}

// Run polls for jobs with Slots workers until ctx ends, then waits for the
// jobs in progress. Capabilities are rediscovered every minute (Ansible may
// pull a new engine meanwhile).
func (r *Runner) Run(ctx context.Context) error {
	r.mu.Lock()
	r.caps = r.Discover(ctx)
	r.mu.Unlock()
	if len(r.caps) == 0 {
		return errors.New("runner: no engine image or version available")
	}
	r.setEngineMetrics(r.caps)
	metrics.RunnerSlots.Set(float64(max(1, r.cfg.Slots)))
	r.lastContact.Store(time.Now().Unix()) // grace period at start (no gauge: not a real contact)
	r.log.Info("runner started", "slots", r.cfg.Slots, "engines", r.caps, "antivirus", r.cfg.Antivirus != nil)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
				caps := r.Discover(ctx)
				r.mu.Lock()
				if len(caps) > 0 {
					r.caps = caps
					r.setEngineMetrics(caps)
				}
				r.mu.Unlock()
			}
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < max(1, r.cfg.Slots); i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			r.loop(ctx, slot)
		}(i)
	}
	wg.Wait()
	return nil
}

func (r *Runner) contacted() {
	now := time.Now()
	r.lastContact.Store(now.Unix())
	metrics.RunnerLastContact.Set(float64(now.Unix()))
}

func (r *Runner) setEngineMetrics(caps []runnerapi.Capability) {
	metrics.RunnerEngines.Reset()
	for _, c := range caps {
		metrics.RunnerEngines.WithLabelValues(c.Version).Set(1)
	}
}

// antivirusStatus checks clamd (cached 15 s): whether it answers, and its
// engine and signature versions.
func (r *Runner) antivirusStatus(ctx context.Context) (up bool, engine, sigs string) {
	r.av.mu.Lock()
	defer r.av.mu.Unlock()
	if time.Since(r.av.checked) < 15*time.Second {
		return r.av.up, r.av.engine, r.av.sigs
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	eng, s, err := r.cfg.Antivirus.Version(ctx)
	was, known := r.av.up, r.av.known
	r.av.checked, r.av.up, r.av.known, r.av.engine, r.av.sigs = time.Now(), err == nil, true, eng, s
	if err != nil {
		r.av.lastError = err.Error()
		metrics.AntivirusUp.Set(0)
		if was || !known {
			r.log.Error("antivirus unavailable: no job taken until it answers", "err", err)
		}
	} else {
		r.av.lastError = ""
		metrics.AntivirusUp.Set(1)
		if !was {
			r.log.Info("antivirus ready", "engine", eng, "signatures", s)
		}
	}
	return r.av.up, r.av.engine, r.av.sigs
}

// Health is the runner's /healthz: it reached the API recently, and its
// antivirus (if any) answers.
func (r *Runner) Health(ctx context.Context) error {
	limit := max(2*time.Minute, 3*r.cfg.Poll)
	if last := time.Unix(r.lastContact.Load(), 0); time.Since(last) > limit {
		return fmt.Errorf("no successful API call since %s", last.UTC().Format(time.RFC3339))
	}
	if r.cfg.Antivirus != nil {
		if up, _, _ := r.antivirusStatus(ctx); !up {
			r.av.mu.Lock()
			defer r.av.mu.Unlock()
			return fmt.Errorf("antivirus: %s", r.av.lastError)
		}
	}
	return nil
}

func (r *Runner) loop(ctx context.Context, slot int) {
	backoff := r.cfg.Poll
	for ctx.Err() == nil {
		if r.cfg.Antivirus != nil {
			if up, _, _ := r.antivirusStatus(ctx); !up {
				// No scanner, no job: the PDF stays queued for a runner that can
				// scan. The runner still reports itself (paused), so the status
				// page blames the antivirus, not the runner.
				if _, err := r.requestWith(ctx, runnerapi.JobRequest{Capabilities: r.capabilities(), Paused: true}); err != nil {
					r.log.Warn("request failed", "slot", slot, "err", err)
				}
				select {
				case <-ctx.Done():
				case <-time.After(max(r.cfg.Poll, 10*time.Second)):
				}
				continue
			}
		}
		job, err := r.request(ctx)
		switch {
		case err != nil:
			r.log.Warn("request failed", "slot", slot, "err", err)
			backoff = min(backoff*2, time.Minute)
		case job == nil:
			backoff = r.cfg.Poll
		default:
			backoff = 0
			// Drain on shutdown: a stop signal ends polling, not the job in
			// hand (its own timeout still applies). Deploys lose no work.
			r.handle(context.WithoutCancel(ctx), job)
		}
		if backoff > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
		}
	}
}

func (r *Runner) call(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(r.cfg.APIURL, "/")+runnerapi.Prefix+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.cfg.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.http.Do(req)
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err // transport errors include the lease URL; callers log the cause
	}
	return resp, err
}

func (r *Runner) request(ctx context.Context) (*runnerapi.Job, error) {
	in := runnerapi.JobRequest{Capabilities: r.capabilities()}
	if r.cfg.Antivirus != nil {
		up, engine, _ := r.antivirusStatus(ctx)
		if !up {
			in.Paused = true // never take a job that cannot be scanned
		}
		in.Antivirus = engine
	}
	return r.requestWith(ctx, in)
}

func (r *Runner) requestWith(ctx context.Context, in runnerapi.JobRequest) (*runnerapi.Job, error) {
	resp, err := r.call(ctx, http.MethodPost, "/jobs/request", in)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		r.contacted()
		return nil, nil
	case http.StatusOK:
		r.contacted()
		var job runnerapi.Job
		return &job, json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&job)
	case http.StatusUnauthorized:
		return nil, errors.New("runner token refused (disabled or unknown runner)")
	}
	return nil, fmt.Errorf("status %d", resp.StatusCode)
}

func (r *Runner) handle(ctx context.Context, job *runnerapi.Job) {
	log := r.log.With("engine", job.EngineVersion)
	var cap *runnerapi.Capability
	for _, c := range r.capabilities() {
		if c.Version == job.EngineVersion {
			cap = &c
			break
		}
	}
	metrics.RunnerBusy.Inc()
	defer metrics.RunnerBusy.Dec()
	if cap == nil {
		log.Error("job for an engine this runner does not have")
		metrics.RunnerJobs.WithLabelValues("released").Inc()
		r.release(ctx, job.LeaseID)
		return
	}
	pdf, err := r.download(ctx, job.LeaseID)
	if err != nil {
		log.Error("download failed", "err", err)
		metrics.RunnerJobs.WithLabelValues("released").Inc()
		r.release(ctx, job.LeaseID)
		return
	}
	started := time.Now()

	// SaaS: the antivirus sees the file before any PDF parser does.
	var avResult *runnerapi.Antivirus
	if r.cfg.Antivirus != nil {
		_, engine, sigs := r.antivirusStatus(ctx)
		t0 := time.Now()
		scanCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		v, err := r.cfg.Antivirus.Scan(scanCtx, pdf)
		cancel()
		metrics.AntivirusSeconds.Observe(time.Since(t0).Seconds())
		if err != nil {
			log.Error("antivirus scan failed: job released", "err", err)
			metrics.AntivirusScans.WithLabelValues("error").Inc()
			metrics.RunnerJobs.WithLabelValues("released").Inc()
			r.av.mu.Lock()
			r.av.checked = time.Time{} // check clamd again before the next job
			r.av.mu.Unlock()
			clear(pdf)
			r.release(ctx, job.LeaseID)
			return
		}
		avResult = &runnerapi.Antivirus{Engine: engine, Signatures: sigs, Verdict: "clean", MS: int(time.Since(t0).Milliseconds())}
		if v.Infected {
			metrics.AntivirusScans.WithLabelValues("infected").Inc()
			metrics.RunnerJobs.WithLabelValues("infected").Inc()
			avResult.Verdict, avResult.Signature = "infected", v.Signature
			clear(pdf)
			log.Warn("infected PDF: not analyzed", "signature", v.Signature)
			res := runnerapi.Result{ErrorCode: "infected", Antivirus: avResult, DurationMS: int(time.Since(started).Milliseconds())}
			if err := r.send(ctx, job.LeaseID, res); err != nil {
				log.Error("result not delivered", "err", err)
			}
			return
		}
		metrics.AntivirusScans.WithLabelValues("clean").Inc()
	}

	// Keep the lease alive while the sandbox works.
	hbCtx, stopHB := context.WithCancel(ctx)
	go func() {
		every := time.Duration(max(10, job.LeaseSeconds/3)) * time.Second
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-time.After(every):
				if resp, err := r.call(hbCtx, http.MethodPost, "/jobs/"+job.LeaseID+"/heartbeat", nil); err == nil {
					resp.Body.Close()
				}
			}
		}
	}()
	sandboxStart := time.Now()
	rep, err := r.sandbox.Run(ctx, sandbox.Job{
		ID: job.LeaseID, Image: cap.Image, PDF: pdf,
		Limits: sandbox.Limits{MaxPages: job.MaxPages, MaxChars: job.MaxChars},
	})
	stopHB()
	clear(pdf)
	metrics.RunnerSandboxSeconds.Observe(time.Since(sandboxStart).Seconds())
	res := runnerapi.Result{ImageDigest: cap.Digest, DurationMS: int(time.Since(started).Milliseconds()), Antivirus: avResult}
	switch {
	case errors.Is(err, sandbox.ErrTimeout):
		res.ErrorCode = "timeout" // hostile or broken PDF: final
	case errors.Is(err, sandbox.ErrTooComplex):
		res.ErrorCode = "too_complex" // killed by the memory limit: final, not retried
	case err != nil:
		log.Error("sandbox failed", "err", err)
		metrics.RunnerJobs.WithLabelValues("released").Inc()
		r.release(ctx, job.LeaseID) // infrastructure trouble: let another runner try
		return
	default:
		res.OK = true
		res.Report, _ = json.Marshal(rep)
	}
	result := res.ErrorCode
	if res.OK {
		result = "ok"
	}
	metrics.RunnerJobs.WithLabelValues(result).Inc()
	if err := r.send(ctx, job.LeaseID, res); err != nil {
		log.Error("result not delivered", "err", err)
		return
	}
	log.Info("run done", "ok", res.OK, "error", res.ErrorCode, "ms", res.DurationMS)
}

func (r *Runner) download(ctx context.Context, runID string) ([]byte, error) {
	resp, err := r.call(ctx, http.MethodGet, "/jobs/"+runID+"/pdf", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func (r *Runner) send(ctx context.Context, runID string, res runnerapi.Result) error {
	var err error
	for attempt := range 5 {
		var resp *http.Response
		resp, err = r.call(ctx, http.MethodPost, "/jobs/"+runID+"/result", res)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 300 || resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusNotFound {
				return nil // done, or no longer ours (lease lost): nothing to retry
			}
			err = fmt.Errorf("status %d", resp.StatusCode)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 2 * time.Second):
		}
	}
	return fmt.Errorf("giving up: %w", err)
}

func (r *Runner) release(ctx context.Context, runID string) {
	if resp, err := r.call(ctx, http.MethodPost, "/jobs/"+runID+"/release", nil); err == nil {
		resp.Body.Close()
	}
}

// LoadToken reads the runner token file written at registration.
func LoadToken(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var f struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return "", err
	}
	return f.Token, nil
}
