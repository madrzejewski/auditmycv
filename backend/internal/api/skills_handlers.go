package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"atscan/internal/captcha"
	"atscan/internal/httpx"
	"atscan/internal/report"
	"atscan/internal/skills"
	"atscan/internal/store"
)

// --- keywords and job family -----------------------------------------------------

// cvSkills finds the keywords of a CV and classifies it (headline from the
// rule-based parser, when it found one).
func cvSkills(rep *report.Report) ([]skills.Hit, string, []skills.FamilyScore) {
	cat := skills.Default()
	hits := cat.Find(rep.Text)
	headline := ""
	if rep.Profile != nil {
		headline = rep.Profile.Fields.Headline
	}
	scores := cat.Classify(hits, headline)
	return hits, scores[0].Family, scores
}

// skillView is a keyword of the scan with how common it is: among the CVs of
// the same family, and among all CVs (anonymous statistics).
type skillView struct {
	store.StoredSkill
	FamilyDocs  int `json:"family_docs"`
	OverallDocs int `json:"overall_docs"`
}

type familyView struct {
	Detected string               `json:"detected"`
	Chosen   string               `json:"chosen,omitempty"` // the user's correction
	Scores   []skills.FamilyScore `json:"scores"`
	Docs     int                  `json:"docs"`  // CVs counted in this family
	Total    int                  `json:"total"` // CVs counted in all families
	Options  []string             `json:"options"`
}

// addSkills fills the keyword part of a scan view.
func (s *Server) addSkills(ctx context.Context, v *scanView, sc *store.Scan) {
	var items []store.StoredSkill
	if json.Unmarshal(sc.Skills, &items) != nil || sc.Family == nil {
		return
	}
	fam := sc.EffectiveFamily()
	f := &familyView{Detected: *sc.Family, Options: skills.Families}
	if sc.FamilyOverride != nil {
		f.Chosen = *sc.FamilyOverride
	}
	_ = json.Unmarshal(sc.FamilyScores, &f.Scores)
	if counts, err := s.store.DocumentCounts(ctx, "cv"); err == nil {
		for _, c := range counts {
			f.Total += c.Docs
			if c.Family == fam {
				f.Docs = c.Docs
			}
		}
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	inFam, overall, _ := s.store.KeywordDocs(ctx, "cv", fam, ids)
	v.Skills = make([]skillView, 0, len(items))
	for _, it := range items {
		v.Skills = append(v.Skills, skillView{StoredSkill: it, FamilyDocs: inFam[it.ID], OverallDocs: overall[it.ID]})
	}
	v.Family = f
	var job []store.StoredSkill
	if json.Unmarshal(sc.JobSkills, &job) == nil && len(job) > 0 {
		v.JobSkills = job
		if sc.JobFamily != nil {
			v.JobFamily = *sc.JobFamily
		}
	}
}

func (s *Server) handleSetFamily(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Family string `json:"family"`
	}
	if !httpx.Decode(w, r, 1<<10, &in) {
		return
	}
	if !skills.IsFamily(in.Family) {
		httpx.Error(w, http.StatusBadRequest, "bad_family", "Unknown category.")
		return
	}
	if err := s.store.SetFamily(r.Context(), r.PathValue("id"), s.owner(r), in.Family); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpx.Error(w, http.StatusNotFound, "not_found", "Analysis not found.")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- public statistics -------------------------------------------------------------

// handleStats returns the anonymous statistics: documents per family and the
// most frequent keywords, for CVs or job ads.
//
//	GET /api/stats?source=cv|job&family=tech&kind=language&limit=50
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	source := q.Get("source")
	if source != "job" {
		source = "cv"
	}
	family := q.Get("family")
	if family != "" && !skills.IsFamily(family) {
		httpx.Error(w, http.StatusBadRequest, "bad_family", "Unknown category.")
		return
	}
	kind := q.Get("kind")
	if len(kind) > 30 {
		kind = ""
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	limit = min(max(limit, 1), 100)
	if q.Get("limit") == "" {
		limit = 30
	}
	counts, err := s.store.DocumentCounts(r.Context(), source)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	top, err := s.store.TopKeywords(r.Context(), source, family, kind, limit)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	total, docs := 0, 0
	for _, c := range counts {
		total += c.Docs
		if family == "" || c.Family == family {
			docs += c.Docs
		}
	}
	if counts == nil {
		counts = []store.FamilyCount{}
	}
	if top == nil {
		top = []store.KeywordStat{}
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.JSON(w, http.StatusOK, map[string]any{
		"source": source, "family": family, "docs": docs, "total": total, "families": counts, "keywords": top,
	})
}

// --- captcha -------------------------------------------------------------------------

func (s *Server) handleCaptcha(w http.ResponseWriter, r *http.Request) {
	c, err := s.captcha.New()
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "internal", "Internal error.")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, c)
}

// checkCaptcha verifies the X-Captcha header and burns the challenge. It
// writes the error response and returns false when the request must stop.
func (s *Server) checkCaptcha(w http.ResponseWriter, r *http.Request) bool {
	sig, exp, err := s.captcha.Verify(r.Header.Get("X-Captcha"))
	if err == nil {
		var fresh bool
		fresh, err = s.store.UseCaptcha(r.Context(), sig, exp)
		if err == nil && !fresh {
			err = captcha.ErrInvalid
		}
	}
	if err != nil {
		httpx.Error(w, http.StatusForbidden, "captcha", "Anti-robot check failed, try again.")
		return false
	}
	return true
}
