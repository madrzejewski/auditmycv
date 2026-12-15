package api

import (
	"encoding/json"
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

// The public view contains only measurements and text from our own catalogue.
// Stored reports (including older engine versions) and model output are private.
type publicFinding struct {
	Level  string
	Title  string
	Detail string
}
type publicView struct {
	NoIndex  bool
	URL      string
	Score    int
	Pages    int
	Counts   map[string]int
	Findings []publicFinding
	Match    *int
	SharedAt time.Time
}

func (s *Server) publicScan(sc *store.Scan, t shareText) *publicView {
	var rep report.Report
	if json.Unmarshal(sc.Report, &rep) != nil {
		return nil
	}
	pv := &publicView{
		URL: s.cfg.PublicURL + "/r/" + *sc.ShareSlug, Score: rep.Score, Pages: rep.Pages,
		Counts: map[string]int{},
	}
	for level := range t.Levels {
		pv.Counts[level] = rep.Counts[level]
	}
	if sc.SharedAt != nil {
		pv.SharedAt = *sc.SharedAt
	}
	for _, f := range rep.Findings {
		if _, ok := t.Levels[f.Level]; !ok {
			continue
		}
		title, detail, ok := report.PublicFinding(t.Lang, f.Code)
		if ok {
			pv.Findings = append(pv.Findings, publicFinding{Level: f.Level, Title: title, Detail: detail})
		}
	}
	var cv, job struct {
		InjectionDetected bool `json:"injection_detected"`
	}
	_ = json.Unmarshal(sc.AICV, &cv)
	_ = json.Unmarshal(sc.AIJob, &job)
	if cv.InjectionDetected || job.InjectionDetected {
		pv.NoIndex = true
		return pv
	}
	var match struct {
		Score *int `json:"score"`
	}
	if json.Unmarshal(sc.Match, &match) == nil && match.Score != nil && *match.Score >= 0 && *match.Score <= 100 {
		pv.Match = match.Score
	}
	return pv
}
