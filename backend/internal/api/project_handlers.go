package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"atscan/internal/httpx"
	"atscan/internal/report"
	"atscan/internal/store"
	"atscan/internal/timeline"
)

// --- engine versions and refresh -----------------------------------------------

// handleEngines lists the analysis engine versions: what each one is made of
// (tool versions) and what changed. Public: it documents every report.
func (s *Server) handleEngines(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListEngines(r.Context())
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	type item struct {
		Version     string          `json:"version"`
		Tools       json.RawMessage `json:"tools"`
		Changelog   string          `json:"changelog"`
		PublishedAt time.Time       `json:"published_at"`
		Retired     bool            `json:"retired"`
		Current     bool            `json:"current"`
	}
	out := []item{}
	current := ""
	if c, err := s.store.CurrentEngine(r.Context()); err == nil {
		current = c.Version
	}
	for _, e := range list {
		out = append(out, item{e.Version, e.Tools, e.Changelog, e.PublishedAt, e.RetiredAt != nil, e.Version == current})
	}
	w.Header().Set("Cache-Control", "no-cache")
	httpx.JSON(w, http.StatusOK, map[string]any{"engines": out})
}

// queueRefresh re-analyzes a scan with the current engine. It needs the
// stored PDF (accounts keep it with the report).
func (s *Server) queueRefresh(r *http.Request, u *store.User, sc *store.Scan) (string, int, string) {
	ctx := r.Context()
	if !sc.PDFKept {
		return "pdf_not_kept", http.StatusConflict, "The PDF of this report is no longer kept: upload the file again."
	}
	eng, err := s.store.CurrentEngine(ctx)
	if err != nil {
		return "no_engine", http.StatusServiceUnavailable, "No analysis engine available."
	}
	if sc.EngineVersion != nil && *sc.EngineVersion == eng.Version {
		return "up_to_date", http.StatusOK, "This report already uses the latest engine version."
	}
	subject := s.subject(r, u)
	if err := s.takeQuota(ctx, u, subject, kindScan, scansPerDay); err != nil {
		return "quota_scans", http.StatusTooManyRequests, "Daily analysis limit reached."
	}
	if _, err := s.store.QueueRun(ctx, sc.ID); err != nil {
		s.store.RefundQuota(ctx, subject, kindScan)
		return "internal", http.StatusInternalServerError, "Internal error."
	}
	return "queued", http.StatusAccepted, ""
}

func (s *Server) handleRefresh(w http.ResponseWriter, r *http.Request) {
	u := s.auth.CurrentUser(r.Context())
	sc, err := s.store.OwnedScan(r.Context(), r.PathValue("id"), s.owner(r))
	if err != nil || u == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
		return
	}
	code, status, msg := s.queueRefresh(r, u, sc)
	if status >= 300 {
		httpx.Error(w, status, code, msg)
		return
	}
	httpx.JSON(w, status, map[string]string{"status": code})
}

// --- projects ---------------------------------------------------------------------

func cleanName(name string) (string, bool) {
	name = strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ")
	return name, name != "" && utf8.RuneCountInString(name) <= 80
}

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProjects(r.Context(), s.auth.UserID(r.Context()))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	if list == nil {
		list = []*store.Project{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"projects": list})
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	name, ok := cleanName(in.Name)
	if !ok {
		httpx.Error(w, http.StatusBadRequest, "bad_name", "Invalid project name (80 characters at most).")
		return
	}
	p, err := s.store.CreateProject(r.Context(), s.auth.UserID(r.Context()), name)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	httpx.JSON(w, http.StatusCreated, p)
}

func (s *Server) handleRenameProject(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	name, ok := cleanName(in.Name)
	if !ok {
		httpx.Error(w, http.StatusBadRequest, "bad_name", "Invalid project name (80 characters at most).")
		return
	}
	if err := s.store.RenameProject(r.Context(), r.PathValue("id"), s.auth.UserID(r.Context()), name); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Project not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteProject(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteProject(r.Context(), r.PathValue("id"), s.auth.UserID(r.Context()), s.cfg.Limits.Retention); err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Project not found.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMoveScan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProjectID *string `json:"project_id"`
	}
	if !httpx.Decode(w, r, 512, &in) {
		return
	}
	err := s.store.MoveScan(r.Context(), r.PathValue("id"), s.auth.UserID(r.Context()), in.ProjectID, s.cfg.Limits.Retention)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Analyse ou projet introuvable.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type timelineEntry struct {
	ScanID        string         `json:"scan_id"`
	Label         string         `json:"label"`
	Filename      string         `json:"filename"`
	CreatedAt     time.Time      `json:"created_at"`
	Status        string         `json:"status"`
	EngineVersion *string        `json:"engine_version"`
	Score         *int           `json:"score"`
	Counts        map[string]int `json:"counts,omitempty"`
	Completeness  *int           `json:"completeness,omitempty"`
	MatchScore    *int           `json:"match_score,omitempty"`
	Diff          *timeline.Diff `json:"diff,omitempty"` // against the previous analyzed version
	ExpiresAt     *time.Time     `json:"expires_at"`
}

// handleTimeline returns the versions of a project, each with what changed
// since the previous one.
func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := s.auth.UserID(ctx)
	p, err := s.store.Project(ctx, r.PathValue("id"), uid)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Project not found.")
		return
	}
	scans, err := s.store.ProjectScans(ctx, p.ID, uid)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	entries := []timelineEntry{}
	var prev *report.Report
	mixed := map[string]bool{}
	for _, sc := range scans {
		e := timelineEntry{ScanID: sc.ID, Filename: sc.Filename, CreatedAt: sc.CreatedAt, Status: sc.Status,
			EngineVersion: sc.EngineVersion, Score: sc.ATSScore, ExpiresAt: sc.ExpiresAt}
		if sc.VersionLabel != nil {
			e.Label = *sc.VersionLabel
		}
		var rep report.Report
		if sc.Status == "done" && json.Unmarshal(sc.Report, &rep) == nil {
			e.Counts = rep.Counts
			if rep.Profile != nil {
				e.Completeness = &rep.Profile.Completeness
			}
			if prev != nil {
				d := timeline.Compare(prev, &rep)
				e.Diff = &d
			}
			prev = &rep
			mixed[rep.Engine.Version] = true
		}
		if len(sc.Match) > 0 {
			var m struct {
				Score int `json:"score"`
			}
			if json.Unmarshal(sc.Match, &m) == nil {
				e.MatchScore = &m.Score
			}
		}
		entries = append(entries, e)
	}
	current := ""
	if c, err := s.store.CurrentEngine(ctx); err == nil {
		current = c.Version
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"project": p, "entries": entries, "current_engine": current, "mixed_engines": len(mixed) > 1,
	})
}

// handleProjectRefresh re-analyzes every version of a project with the
// current engine, so that the versions compare on equal terms.
func (s *Server) handleProjectRefresh(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u := s.auth.CurrentUser(ctx)
	scans, err := s.store.ProjectScans(ctx, r.PathValue("id"), s.auth.UserID(ctx))
	if err != nil || u == nil {
		httpx.Error(w, http.StatusNotFound, "not_found", "Project not found.")
		return
	}
	queued, skipped := 0, map[string]int{}
	for _, sc := range scans {
		code, status, _ := s.queueRefresh(r, u, sc)
		if status == http.StatusAccepted {
			queued++
			continue
		}
		skipped[code]++
		if code == "quota_scans" {
			break
		}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"queued": queued, "skipped": skipped})
}
