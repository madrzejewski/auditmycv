package api

import (
	"encoding/json"
	"regexp"
	"time"

	"atscan/internal/ai"
	"atscan/internal/match"
	"atscan/internal/report"
	"atscan/internal/store"
)

// scanView is what the API returns for a scan.
type scanView struct {
	ID        string     `json:"id"`
	Status    string     `json:"status"`
	ErrorCode *string    `json:"error_code,omitempty"`
	Filename  string     `json:"filename"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"`
	Keep      bool       `json:"keep"`
	ShareURL  *string    `json:"share_url"`
	// Owner: the viewer may change the report (else read-only, through its
	// link). ProjectShared: another version of its project is shared, which
	// keeps this one from expiring.
	Owner         bool `json:"owner"`
	ProjectShared bool `json:"project_shared"`
	// Account: the scan belongs to an account (AI, job ads, keeping and
	// sharing are for accounts only).
	Account bool `json:"account"`

	Pages      *int               `json:"pages,omitempty"`
	Score      *int               `json:"score,omitempty"`
	Verdict    string             `json:"verdict,omitempty"`
	Counts     map[string]int     `json:"counts,omitempty"`
	Findings   []report.Finding   `json:"findings,omitempty"`
	Properties map[string]string  `json:"properties,omitempty"`
	Fonts      []report.Font      `json:"fonts,omitempty"`
	Extractors []report.Extractor `json:"extractors,omitempty"`
	Contact    *report.Contact    `json:"contact,omitempty"`
	Text       *string            `json:"text,omitempty"`
	Truncated  bool               `json:"truncated,omitempty"`
	Keywords   []string           `json:"keywords,omitempty"`
	Profile    *report.Profile    `json:"profile,omitempty"`
	OpenResume *report.OpenResume `json:"openresume,omitempty"`
	Texts      map[string]string  `json:"texts,omitempty"` // every extractor's text
	ATS        *report.ATSFields  `json:"ats,omitempty"`   // fields found by regular expressions

	Skills    []skillView         `json:"skills,omitempty"` // normalised keywords and how common they are
	Family    *familyView         `json:"family,omitempty"`
	JobSkills []store.StoredSkill `json:"job_skills,omitempty"`
	JobFamily string              `json:"job_family,omitempty"`

	AIStatus map[string]string `json:"ai_status"`
	AICV     *ai.CVAnalysis    `json:"ai_cv,omitempty"`
	JobText  *string           `json:"job_text,omitempty"`
	AIJob    *ai.JobAnalysis   `json:"ai_job,omitempty"`
	Match    *matchView        `json:"match,omitempty"`

	EngineVersion *string        `json:"engine_version"`
	Engine        *report.Engine `json:"engine,omitempty"`
	// Antivirus: the scan the PDF went through before analysis (SaaS).
	Antivirus     *report.Antivirus `json:"antivirus,omitempty"`
	ProjectID     *string           `json:"project_id"`
	VersionLabel  *string           `json:"version_label"`
	CanRefresh    bool              `json:"can_refresh"` // PDF kept: refresh possible
	CurrentEngine string            `json:"current_engine,omitempty"`
	Runs          []*store.Run      `json:"runs,omitempty"`
}

type matchView struct {
	match.Result
	AI *ai.MatchAnalysis `json:"ai"`
}

func (s *Server) viewScan(sc *store.Scan) *scanView {
	v := &scanView{
		ID: sc.ID, Status: sc.Status, ErrorCode: sc.ErrorCode, Filename: sc.Filename, CreatedAt: sc.CreatedAt,
		ExpiresAt: sc.ExpiresAt, Keep: sc.Keep, Account: sc.UserID != nil, AIStatus: sc.AIStatus,
		EngineVersion: sc.EngineVersion, ProjectID: sc.ProjectID, VersionLabel: sc.VersionLabel, CanRefresh: sc.PDFKept,
	}
	if sc.ShareSlug != nil {
		u := s.cfg.PublicURL + "/r/" + *sc.ShareSlug
		v.ShareURL = &u
	}
	if sc.Status != "done" {
		return v
	}
	var rep report.Report
	if json.Unmarshal(sc.Report, &rep) != nil {
		return v
	}
	v.Pages, v.Score, v.Verdict, v.Counts = &rep.Pages, &rep.Score, rep.Verdict, rep.Counts
	v.Engine = &rep.Engine
	v.Antivirus = rep.Antivirus
	v.Properties, v.Fonts, v.Extractors, v.Contact = rep.Properties, rep.Fonts, rep.Extractors, &rep.Contact
	v.Truncated = rep.Truncated

	v.Findings = rep.Findings
	v.Text, v.Texts, v.ATS = &rep.Text, rep.Texts, rep.ATS
	v.Keywords = rep.Keywords
	v.Profile, v.OpenResume = rep.Profile, rep.OpenResume

	if len(sc.AICV) > 0 {
		var cv ai.CVAnalysis
		if json.Unmarshal(sc.AICV, &cv) == nil {
			v.AICV = &cv
		}
	}
	v.JobText = sc.JobText
	if len(sc.AIJob) > 0 {
		var job ai.JobAnalysis
		if json.Unmarshal(sc.AIJob, &job) == nil {
			v.AIJob = &job
		}
	}
	if len(sc.Match) > 0 {
		var m matchView
		if json.Unmarshal(sc.Match, &m) == nil {
			v.Match = &m
		}
	}
	return v
}

func first(items []string, n int) []string {
	if n <= 0 {
		return nil
	}
	if len(items) > n {
		return items[:n]
	}
	return items
}

// --- public share view ----------------------------------------------------------

var (
	emailRe = regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)
	phoneRe = regexp.MustCompile(`\+?\d[\d .()/-]{7,}\d`)
	urlRe   = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
)

// redact removes what could identify or contact the candidate.
func redact(s string, t shareText) string {
	s = emailRe.ReplaceAllString(s, "[email]")
	s = phoneRe.ReplaceAllString(s, t.Phone)
	return urlRe.ReplaceAllString(s, t.Link)
}

type publicFinding struct {
	Level  string
	Title  string
	Detail string
}

// publicView is the shared report: no file name, no extracted text, no
// samples, contact details removed from every remaining string.
type publicView struct {
	NoIndex   bool // AI text withheld (injection attempt): not for search engines
	Slug      string
	URL       string
	Score     int
	Verdict   string
	Pages     int
	Counts    map[string]int
	Findings  []publicFinding
	Headline  string
	Summary   string
	Seniority string
	Skills    []string
	Keywords  []string
	JobTitle  string
	Match     *int
	KwScore   *int
	Matched   []string
	Missing   []string
	SharedAt  time.Time
}

func (s *Server) publicScan(sc *store.Scan, t shareText) *publicView {
	var rep report.Report
	if json.Unmarshal(sc.Report, &rep) != nil {
		return nil
	}
	pv := &publicView{
		Slug: *sc.ShareSlug, URL: s.cfg.PublicURL + "/r/" + *sc.ShareSlug,
		Score: rep.Score, Verdict: rep.Verdict, Pages: rep.Pages, Counts: rep.Counts,
	}
	if sc.SharedAt != nil {
		pv.SharedAt = *sc.SharedAt
	}
	for _, f := range rep.Findings {
		// The engine writes English; the code gives the sentence in the
		// page's language (same texts as the report page).
		title, detail := f.Title, f.Detail
		if tt, a, ok := report.TranslateFinding(t.Lang, f.Code, f.Params); ok {
			title, detail = tt, a
		}
		pv.Findings = append(pv.Findings, publicFinding{Level: f.Level, Title: redact(title, t), Detail: redact(detail, t)})
	}
	// A document that tried to steer the AI does not get its AI text
	// published on our domain, and the page is not indexed (SEO spam,
	// phishing text written by a manipulated model).
	var cv ai.CVAnalysis
	var job ai.JobAnalysis
	cvOK := len(sc.AICV) > 0 && json.Unmarshal(sc.AICV, &cv) == nil
	jobOK := len(sc.AIJob) > 0 && json.Unmarshal(sc.AIJob, &job) == nil
	if (cvOK && cv.InjectionDetected) || (jobOK && job.InjectionDetected) {
		pv.NoIndex = true
		return pv
	}
	if cvOK {
		pv.Headline, pv.Summary, pv.Seniority = redact(cv.Headline, t), redact(cv.Summary, t), cv.Seniority
		pv.Skills = redactAll(first(cv.HardSkills, 20), t)
		pv.Keywords = redactAll(first(cv.Keywords, 30), t)
	}
	if jobOK {
		pv.JobTitle = redact(job.Title, t)
	}
	var m matchView
	if len(sc.Match) > 0 && json.Unmarshal(sc.Match, &m) == nil {
		pv.Match, pv.KwScore = &m.Score, &m.KeywordScore
		pv.Matched = redactAll(first(append(m.MustFound, m.NiceFound...), 20), t)
		pv.Missing = redactAll(first(append(m.MustMissing, m.NiceMissing...), 20), t)
	}
	return pv
}

func redactAll(items []string, t shareText) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = redact(it, t)
	}
	return out
}
