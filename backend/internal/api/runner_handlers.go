package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"atscan/internal/auth"
	"atscan/internal/httpx"
	"atscan/internal/metrics"
	"atscan/internal/report"
	"atscan/internal/runnerapi"
	"atscan/internal/store"
)

// RunLease is how long a runner holds a job without a heartbeat.
const RunLease = 2 * time.Minute

// requireRunner authenticates a runner by its bearer token.
func (s *Server) requireRunner(h func(http.ResponseWriter, *http.Request, *store.Runner)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || len(token) != 43 {
			httpx.Error(w, http.StatusUnauthorized, "runner_auth", "Runner token required.")
			return
		}
		rn, err := s.store.RunnerByToken(r.Context(), token)
		if err != nil {
			httpx.Error(w, http.StatusUnauthorized, "runner_auth", "Unknown or disabled runner.")
			return
		}
		h(w, r, rn)
	})
}

var runnerName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

func (s *Server) handleRunnerRegister(w http.ResponseWriter, r *http.Request) {
	var in runnerapi.RegisterRequest
	if !httpx.Decode(w, r, 4<<10, &in) {
		return
	}
	want := s.cfg.RunnerRegistrationToken
	if want == "" || subtle.ConstantTimeCompare([]byte(in.RegistrationToken), []byte(want)) != 1 {
		httpx.Error(w, http.StatusForbidden, "registration_refused", "Invalid registration token.")
		return
	}
	if !runnerName.MatchString(in.Name) || len(in.Labels) > 20 {
		httpx.Error(w, http.StatusBadRequest, "bad_request", "Invalid runner name or labels.")
		return
	}
	labels, _ := json.Marshal(in.Labels)
	token := auth.RandomToken()
	rn, err := s.store.CreateRunner(r.Context(), in.Name, labels, token)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	s.log.Info("runner registered", "runner", rn.ID, "name", rn.Name, "ip", s.ipKey(r))
	httpx.JSON(w, http.StatusCreated, runnerapi.RegisterResponse{ID: rn.ID, Token: token})
}

var versionRe = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,30}$`)

func (s *Server) handleRunnerRequest(w http.ResponseWriter, r *http.Request, rn *store.Runner) {
	var in runnerapi.JobRequest
	if !httpx.Decode(w, r, 16<<10, &in) {
		return
	}
	ctx := r.Context()
	var versions []string
	for _, c := range in.Capabilities {
		if versionRe.MatchString(c.Version) && len(versions) < 20 {
			versions = append(versions, c.Version)
			if s.cfg.AutoPublishEngines && c.Image != "" && len(c.Image) < 300 {
				// Development convenience: an engine a runner can run is
				// published. In production, publishing is a release step.
				_ = s.store.AutoPublishEngine(ctx, c.Version, c.Image)
			}
		}
	}
	caps, _ := json.Marshal(in.Capabilities)
	s.store.TouchRunner(ctx, rn.ID, s.ipKey(r), caps)
	if in.Antivirus != "" {
		s.status.sawAntivirus(rn.Name)
	}
	if in.Paused {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if s.cfg.AntivirusRequired && in.Antivirus == "" {
		// SaaS: a runner whose scanner is missing or down takes no job (the
		// queue waits for a runner that can scan, and the status page shows it).
		s.log.Warn("runner without antivirus: no job given", "runner", rn.Name)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(versions) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	run, err := s.store.ClaimRun(ctx, rn.ID, versions, RunLease)
	if errors.Is(err, store.ErrNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	} else if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	httpx.JSON(w, http.StatusOK, runnerapi.Job{
		RunID: run.ID, EngineVersion: run.EngineVersion, MaxPages: s.cfg.Limits.MaxPages,
		MaxChars: s.cfg.Limits.MaxChars, LeaseSeconds: int(RunLease.Seconds()),
	})
}

func (s *Server) handleRunnerPDF(w http.ResponseWriter, r *http.Request, rn *store.Runner) {
	run, err := s.store.RunnerRun(r.Context(), r.PathValue("id"), rn.ID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "No such leased job.")
		return
	}
	pdf, err := s.files.Get(run.ScanID)
	if err != nil {
		// The file is gone (deleted by its owner meanwhile): fail the run.
		_, _ = s.store.CompleteRun(r.Context(), run.ID, rn.ID, store.RunResult{ErrorCode: "file_missing"})
		httpx.Error(w, http.StatusGone, "file_missing", "The PDF is no longer available.")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pdf)
	clear(pdf)
}

func (s *Server) handleRunnerHeartbeat(w http.ResponseWriter, r *http.Request, rn *store.Runner) {
	if err := s.store.ExtendLease(r.Context(), r.PathValue("id"), rn.ID, RunLease); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "No such leased job.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRunnerRelease(w http.ResponseWriter, r *http.Request, rn *store.Runner) {
	// Expire the lease now: the requeue job hands it to another runner.
	_, _ = s.store.Pool.Exec(r.Context(), `UPDATE analysis_runs SET lease_until = now() - interval '1 second'
		WHERE id = $1 AND runner_id = $2 AND status = 'running'`, r.PathValue("id"), rn.ID)
	w.WriteHeader(http.StatusNoContent)
}

var errorCodeRe = regexp.MustCompile(`^[a-z_]{1,40}$`)

// handleRunnerResult stores a report. The runner is not trusted more than
// the analyzer: the report goes through the same strict validation.
func (s *Server) handleRunnerResult(w http.ResponseWriter, r *http.Request, rn *store.Runner) {
	var in runnerapi.Result
	if !httpx.Decode(w, r, report.MaxReportBytes+64<<10, &in) {
		return
	}
	ctx := r.Context()
	run, err := s.store.RunnerRun(ctx, r.PathValue("id"), rn.ID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "No such leased job.")
		return
	}
	res := store.RunResult{ImageDigest: in.ImageDigest, DurationMS: max(0, in.DurationMS)}
	if len(res.ImageDigest) > 100 {
		res.ImageDigest = ""
	}
	av := in.Antivirus
	if av != nil && (len(av.Engine) > 60 || len(av.Signatures) > 60 || len(av.Signature) > 200 || av.MS < 0) {
		av = nil
	}
	switch {
	case s.cfg.AntivirusRequired && (av == nil || (av.Verdict != "clean" && av.Verdict != "infected")):
		in.OK, in.ErrorCode = false, "antivirus_missing"
	case av != nil && av.Verdict == "infected":
		in.OK, in.ErrorCode = false, "infected"
		s.log.Warn("infected PDF refused", "run", run.ID, "scan", run.ScanID, "signature", av.Signature, "runner", rn.Name)
	}
	if in.OK {
		rep, err := report.Parse(bytes.NewReader(in.Report), s.cfg.Limits.MaxChars)
		switch {
		case err != nil:
			res.ErrorCode = "invalid_report"
		case !rep.OK:
			res.ErrorCode = rep.ErrorCode
		case rep.Engine.Version != run.EngineVersion:
			res.ErrorCode = "engine_mismatch" // the runner ran the wrong image
		default:
			rep.Antivirus = nil // only the runner's own scan counts
			if av != nil && av.Verdict == "clean" {
				rep.Antivirus = &report.Antivirus{Engine: av.Engine, Signatures: av.Signatures, MS: av.MS}
				s.status.sawScanner(av.Engine, av.Signatures)
			}
			data, _ := json.Marshal(rep)
			hits, family, scores := cvSkills(rep)
			res = store.RunResult{OK: true, Report: data, Pages: rep.Pages, Chars: rep.Chars, Score: rep.Score,
				ImageDigest: res.ImageDigest, DurationMS: res.DurationMS, Skills: hits, Family: family, FamilyScores: scores}
			tools, _ := json.Marshal(rep.Engine.Tools)
			s.store.RecordEngineFacts(ctx, run.EngineVersion, res.ImageDigest, tools)
		}
	} else {
		res.ErrorCode = in.ErrorCode
		if !errorCodeRe.MatchString(res.ErrorCode) {
			res.ErrorCode = "internal"
		}
	}
	if _, err := s.store.CompleteRun(ctx, run.ID, rn.ID, res); err != nil {
		httpx.Error(w, http.StatusConflict, "conflict", "Job already finished.")
		return
	}
	if res.ErrorCode == "infected" {
		_ = s.files.Delete(run.ScanID) // never keep a file flagged as malware
	}
	s.afterRun(ctx, run.ScanID)
	result := res.ErrorCode
	if res.OK {
		result = "ok"
	}
	metrics.RunsFinished.WithLabelValues(run.EngineVersion, result).Inc()
	metrics.RunDuration.WithLabelValues(run.EngineVersion).Observe(float64(res.DurationMS) / 1000)
	s.log.Info("run finished", "run", run.ID, "runner", rn.Name, "engine", run.EngineVersion, "ok", res.OK,
		"error", res.ErrorCode, "ms", res.DurationMS)
	w.WriteHeader(http.StatusNoContent)
}

// afterRun deletes the PDF of scans that do not keep it (anonymous scans):
// it was only needed for this analysis.
func (s *Server) afterRun(ctx context.Context, scanID string) {
	sc, err := s.store.ScanByID(ctx, scanID)
	if err != nil || !sc.PDFKept {
		_ = s.files.Delete(scanID)
	}
}
