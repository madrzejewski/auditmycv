// Package report defines what the sandbox returns and validates it.
//
// Everything in a report comes from an untrusted PDF, read by an untrusted
// process: the host never trusts it. Decode strictly, cap every size, strip
// control characters. What survives is then only ever rendered as text
// (React and html/template both escape it).
package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// MaxReportBytes caps what is read from the sandbox's output.
const MaxReportBytes = 2 << 20

type Report struct {
	Version    int               `json:"version"`
	OK         bool              `json:"ok"`
	ErrorCode  string            `json:"error_code,omitempty"` // too_many_pages, encrypted, not_a_pdf, no_text, internal
	Pages      int               `json:"pages"`
	Chars      int               `json:"chars"`
	Truncated  bool              `json:"truncated"`
	Verdict    string            `json:"verdict"` // ok, warn, fail
	Score      int               `json:"score"`   // 0-100, ATS readability
	Counts     map[string]int    `json:"counts"`
	Findings   []Finding         `json:"findings"`
	Properties map[string]string `json:"properties"`
	Fonts      []Font            `json:"fonts"`
	Extractors []Extractor       `json:"extractors"`
	Text       string            `json:"text"`     // pdftotext's text, capped
	Texts      map[string]string `json:"texts"`    // v2: every extractor's text, for side-by-side tabs
	Keywords   []string          `json:"keywords"` // frequent terms, computed locally (no AI)
	Contact    Contact           `json:"contact"`
	Profile    *Profile          `json:"profile"`    // our rule-based parser
	OpenResume *OpenResume       `json:"openresume"` // OpenResume's parser (AGPL, separate program)
	ATS        *ATSFields        `json:"ats"`        // v2: fields found by regular expressions, as a classic ATS does
	Engine     Engine            `json:"engine"`     // what produced this report
	// Antivirus is the runner's scan of the PDF before the sandbox. Set by the
	// API from the runner's result, never taken from the analyzer's output.
	Antivirus *Antivirus `json:"antivirus,omitempty"`
}

// Antivirus is the scanner's verdict on a clean file (SaaS mode).
type Antivirus struct {
	Engine     string `json:"engine"`
	Signatures string `json:"signatures"`
	MS         int    `json:"ms"`
}

// ATSFields is what pattern-based extraction finds (analyzer/atsregex.py).
type ATSFields struct {
	Emails           []string    `json:"emails"`
	Phones           []string    `json:"phones"`
	Links            ATSLinks    `json:"links"`
	Locations        []string    `json:"locations"`
	DateRanges       []DateRange `json:"date_ranges"`
	ExperienceMonths int         `json:"experience_months"`
	Degrees          []Degree    `json:"degrees"`
	HighestDegree    string      `json:"highest_degree"`
	Languages        []Language  `json:"languages"`
	DrivingLicence   bool        `json:"driving_licence"`
	PersonalData     []string    `json:"personal_data"`
}

type ATSLinks struct {
	LinkedIn []string `json:"linkedin"`
	GitHub   []string `json:"github"`
	Other    []string `json:"other"`
}

type DateRange struct {
	Raw     string `json:"raw"`
	Start   string `json:"start"`
	End     string `json:"end"`
	Current bool   `json:"current"`
}

type Degree struct {
	Label string `json:"label"`
	Level *int   `json:"level"`
}

type Language struct {
	Name  string `json:"name"`
	Level string `json:"level"`
}

// Engine identifies the analysis engine: its version and its tools.
type Engine struct {
	Version string            `json:"version"`
	Tools   map[string]string `json:"tools"`
}

// Profile is the candidate form an ATS would fill in from the CV.
type Profile struct {
	Fields        ProfileFields `json:"fields"`
	Sections      []Section     `json:"sections"`
	Experience    []Entry       `json:"experience"`
	Education     []Entry       `json:"education"`
	Skills        []string      `json:"skills"`
	Languages     []string      `json:"languages"`
	Completeness  int           `json:"completeness"`
	DetachedDates []string      `json:"detached_dates"`
}

type ProfileFields struct {
	Name     string   `json:"name"`
	Headline string   `json:"headline"`
	Email    string   `json:"email"`
	Phone    string   `json:"phone"`
	Location string   `json:"location"`
	Links    []string `json:"links"`
}

type Section struct {
	Role  string `json:"role"`
	Title string `json:"title"`
}

type Entry struct {
	Title        string `json:"title"`
	Organization string `json:"organization"`
	Dates        string `json:"dates"`
}

type OpenResume struct {
	Fields     OpenResumeFields `json:"fields"`
	Experience []Entry          `json:"experience"`
	Education  []Entry          `json:"education"`
	Skills     []string         `json:"skills"`
}

type OpenResumeFields struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Phone    string `json:"phone"`
	Location string `json:"location"`
	URL      string `json:"url"`
	Summary  string `json:"summary"`
}

type Finding struct {
	ID      string   `json:"id"`
	Level   string   `json:"level"`
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	Samples []string `json:"samples"`
	// v2: a stable code per variant and its parameters (the website writes the
	// sentence in the reader's language), and "advice" for the writing tips.
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
	Kind   string            `json:"kind,omitempty"`
}

type Font struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Embedded bool   `json:"embedded"`
	Unicode  bool   `json:"unicode"`
}

type Extractor struct {
	Name  string `json:"name"`
	Chars int    `json:"chars"`
	Error string `json:"error,omitempty"`
}

type Contact struct {
	Email bool `json:"email"`
	Phone bool `json:"phone"`
}

// Parse decodes and validates the sandbox output. maxChars is the text cap.
func Parse(r io.Reader, maxChars int) (*Report, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxReportBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxReportBytes {
		return nil, errors.New("report too large")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var rep Report
	if err := dec.Decode(&rep); err != nil {
		return nil, fmt.Errorf("decode report: %w", err)
	}
	if rep.Version != 1 && rep.Version != 2 {
		return nil, fmt.Errorf("unknown report version %d", rep.Version)
	}
	rep.sanitize(maxChars)
	return &rep, nil
}

var levels = map[string]bool{"ok": true, "info": true, "warn": true, "fail": true}

func (r *Report) sanitize(maxChars int) {
	r.ErrorCode = clean(r.ErrorCode, 40)
	r.Pages = clamp(r.Pages, 0, 10_000)
	r.Chars = clamp(r.Chars, 0, 10_000_000)
	r.Score = clamp(r.Score, 0, 100)
	if r.Verdict != "ok" && r.Verdict != "warn" && r.Verdict != "fail" {
		r.Verdict = "warn"
	}
	counts := map[string]int{}
	for k := range levels { // ok, info, warn, fail
		counts[k] = clamp(r.Counts[k], 0, 1000)
	}
	r.Counts = counts

	if len(r.Findings) > 80 {
		r.Findings = r.Findings[:80]
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		f.ID = clean(f.ID, 40)
		if !levels[f.Level] {
			f.Level = "warn"
		}
		f.Title = clean(f.Title, 200)
		f.Detail = clean(f.Detail, 1200)
		f.Samples = cleanList(f.Samples, 8, 300)
		f.Code = clean(f.Code, 60)
		params := map[string]string{}
		for k, v := range f.Params {
			if len(params) < 8 {
				params[clean(k, 30)] = clean(v, 200)
			}
		}
		f.Params = params
		if f.Kind != "advice" {
			f.Kind = ""
		}
	}
	props := map[string]string{}
	for _, k := range []string{"Title", "Author", "Subject", "Creator", "Producer", "Pages", "PDF version", "Page size", "Tagged"} {
		if v, ok := r.Properties[k]; ok {
			props[k] = clean(v, 200)
		}
	}
	r.Properties = props
	if len(r.Fonts) > 50 {
		r.Fonts = r.Fonts[:50]
	}
	for i := range r.Fonts {
		r.Fonts[i].Name = clean(r.Fonts[i].Name, 100)
		r.Fonts[i].Type = clean(r.Fonts[i].Type, 30)
	}
	if len(r.Extractors) > 5 {
		r.Extractors = r.Extractors[:5]
	}
	for i := range r.Extractors {
		r.Extractors[i].Name = clean(r.Extractors[i].Name, 30)
		r.Extractors[i].Error = clean(r.Extractors[i].Error, 300)
	}
	text, cut := cleanText(r.Text, maxChars)
	r.Text = text
	r.Truncated = r.Truncated || cut
	texts := map[string]string{}
	for k, v := range r.Texts {
		if len(texts) < 8 {
			texts[clean(k, 30)], _ = cleanText(v, min(maxChars, 30_000))
		}
	}
	r.Texts = texts
	if a := r.ATS; a != nil {
		a.Emails, a.Phones, a.Locations = cleanList(a.Emails, 12, 120), cleanList(a.Phones, 12, 30), cleanList(a.Locations, 5, 60)
		a.Links.LinkedIn, a.Links.GitHub, a.Links.Other = cleanList(a.Links.LinkedIn, 3, 120), cleanList(a.Links.GitHub, 3, 120), cleanList(a.Links.Other, 5, 120)
		if len(a.DateRanges) > 30 {
			a.DateRanges = a.DateRanges[:30]
		}
		for i := range a.DateRanges {
			d := &a.DateRanges[i]
			d.Raw, d.Start, d.End = clean(d.Raw, 60), clean(d.Start, 7), clean(d.End, 7)
		}
		a.ExperienceMonths = clamp(a.ExperienceMonths, 0, 12*80)
		if len(a.Degrees) > 6 {
			a.Degrees = a.Degrees[:6]
		}
		for i := range a.Degrees {
			a.Degrees[i].Label = clean(a.Degrees[i].Label, 40)
		}
		a.HighestDegree = clean(a.HighestDegree, 40)
		if len(a.Languages) > 8 {
			a.Languages = a.Languages[:8]
		}
		for i := range a.Languages {
			a.Languages[i].Name, a.Languages[i].Level = clean(a.Languages[i].Name, 30), clean(a.Languages[i].Level, 30)
		}
		a.PersonalData = cleanList(a.PersonalData, 6, 20)
	}
	r.Keywords = cleanList(r.Keywords, 60, 60)
	r.Engine.Version = clean(r.Engine.Version, 30)
	tools := map[string]string{}
	for k, v := range r.Engine.Tools {
		if len(tools) < 30 {
			tools[clean(k, 30)] = clean(v, 60)
		}
	}
	r.Engine.Tools = tools
	if p := r.Profile; p != nil {
		f := &p.Fields
		f.Name, f.Headline, f.Email = clean(f.Name, 120), clean(f.Headline, 160), clean(f.Email, 120)
		f.Phone, f.Location, f.Links = clean(f.Phone, 40), clean(f.Location, 120), cleanList(f.Links, 5, 120)
		if len(p.Sections) > 30 {
			p.Sections = p.Sections[:30]
		}
		for i := range p.Sections {
			p.Sections[i].Role, p.Sections[i].Title = clean(p.Sections[i].Role, 30), clean(p.Sections[i].Title, 60)
		}
		p.Experience, p.Education = cleanEntries(p.Experience, 30), cleanEntries(p.Education, 15)
		p.Skills, p.Languages = cleanList(p.Skills, 60, 60), cleanList(p.Languages, 12, 60)
		p.Completeness = clamp(p.Completeness, 0, 100)
		p.DetachedDates = cleanList(p.DetachedDates, 8, 40)
	}
	if o := r.OpenResume; o != nil {
		f := &o.Fields
		f.Name, f.Email, f.Phone = clean(f.Name, 160), clean(f.Email, 160), clean(f.Phone, 160)
		f.Location, f.URL, f.Summary = clean(f.Location, 160), clean(f.URL, 160), clean(f.Summary, 400)
		o.Experience, o.Education = cleanEntries(o.Experience, 20), cleanEntries(o.Education, 10)
		o.Skills = cleanList(o.Skills, 20, 160)
	}
}

func cleanEntries(entries []Entry, max int) []Entry {
	if len(entries) > max {
		entries = entries[:max]
	}
	for i := range entries {
		e := &entries[i]
		e.Title, e.Organization, e.Dates = clean(e.Title, 120), clean(e.Organization, 120), clean(e.Dates, 40)
	}
	return entries
}

// clean keeps one line of printable text, at most n runes.
func clean(s string, n int) string {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= n {
			break
		}
		if r == '\n' || r == '\t' || r == '\r' {
			r = ' '
		}
		if !printable(r) {
			continue
		}
		b.WriteRune(r)
		count++
	}
	return strings.TrimSpace(b.String())
}

// cleanText keeps line breaks, removes control and invisible characters.
func cleanText(s string, n int) (string, bool) {
	s = strings.ToValidUTF8(s, "")
	var b strings.Builder
	count := 0
	for _, r := range s {
		if count >= n {
			return b.String(), true
		}
		if r != '\n' && r != '\t' && !printable(r) {
			continue
		}
		b.WriteRune(r)
		count++
	}
	return b.String(), false
}

func cleanList(items []string, max, n int) []string {
	out := make([]string, 0, min(len(items), max))
	for _, it := range items {
		if len(out) == max {
			break
		}
		if c := clean(it, n); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// printable rejects control characters, private-use glyphs are kept (they
// are what icon fonts produce, and the report shows them as a finding).
func printable(r rune) bool {
	// U+FFFD stays: invalid UTF-8 is already gone (ToValidUTF8), and a "�"
	// that an extractor produced is exactly what the report must show.
	if unicode.IsControl(r) {
		return false
	}
	// Bidi overrides and zero-width characters can hide or reorder text.
	switch {
	case r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069, r == 0xFEFF:
		return false
	}
	return true
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }
