package api

import (
	"encoding/json"
	"strings"
	"testing"

	"atscan/internal/config"
	"atscan/internal/report"
	"atscan/internal/store"
)

func testScan(t *testing.T) *store.Scan {
	rep := report.Report{Version: 1, OK: true, Pages: 1, Score: 50, Verdict: "warn", Text: "secret text",
		Keywords: []string{"a", "b", "c", "d", "e", "f", "g"}}
	for i := 0; i < 6; i++ {
		rep.Findings = append(rep.Findings, report.Finding{ID: "x", Level: "warn", Title: "t", Detail: "detail", Samples: []string{"s"}})
	}
	data, _ := json.Marshal(rep)
	slug := "abc"
	return &store.Scan{ID: "id", Status: "done", Report: data, ShareSlug: &slug}
}

// An anonymous report is as complete as an account's.
func TestViewIsComplete(t *testing.T) {
	s := &Server{cfg: &config.Config{PublicURL: "https://x"}}
	v := s.viewScan(testScan(t))
	if v.Text == nil || *v.Text != "secret text" || len(v.Keywords) != 7 || len(v.Findings) != 6 {
		t.Errorf("view is cut: %+v", v)
	}
	if v.Account {
		t.Error("a scan without user is not an account's")
	}
	if v.ShareURL == nil || *v.ShareURL != "https://x/r/abc" {
		t.Errorf("share url: %v", v.ShareURL)
	}
}

func TestShareContainsOnlyPublicLabels(t *testing.T) {
	const private = "Rivière des Érables"
	s := &Server{cfg: &config.Config{PublicURL: "https://x"}}
	sc := testScan(t)
	rep := report.Report{Pages: 1, Score: 82, Text: private, Findings: []report.Finding{
		{Code: "headline.ok", Level: "ok", Title: private, Detail: private, Params: map[string]string{"title": private}},
		{Code: "unknown.old", Level: "warn", Title: private, Detail: private},
		{Code: "fonts.problem", Level: "warn", Title: private, Detail: private},
		{Code: "metadata.ok", Level: private, Title: private},
	}}
	sc.Report, _ = json.Marshal(rep)
	sc.AICV, _ = json.Marshal(map[string]any{"headline": private, "summary": private, "keywords": []string{private}})
	sc.AIJob, _ = json.Marshal(map[string]any{"title": private})
	sc.Match, _ = json.Marshal(map[string]any{"score": 78, "must_found": []string{private}})
	for lang, want := range map[string]string{"en": "Font problems", "fr": "Polices problématiques"} {
		tx := shareTexts[lang]
		v := s.publicScan(sc, tx)
		if len(v.Findings) != 2 || v.Match == nil || *v.Match != 78 {
			t.Fatalf("%s: expected the two catalogued findings and numeric match score", lang)
		}
		var buf strings.Builder
		err := shareTmpl.Execute(&buf, map[string]any{"T": tx, "R": v})
		if err != nil || strings.Contains(buf.String(), private) || !strings.Contains(buf.String(), want) {
			t.Errorf("%s: wrong public content (err=%v, private=%v, public=%v)", lang, err, strings.Contains(buf.String(), private), strings.Contains(buf.String(), want))
		}
	}
	sc.AIJob = json.RawMessage(`{"injection_detected":true}`)
	if v := s.publicScan(sc, shareTexts["en"]); !v.NoIndex || v.Match != nil {
		t.Error("flagged report should keep its noindex setting and withhold the match")
	}

}

// The share page renders in both languages, with the findings translated.
func TestSharePageLanguages(t *testing.T) {
	s := &Server{cfg: &config.Config{PublicURL: "https://x"}}
	sc := testScan(t)
	for lang, want := range map[string]string{"fr": "Rapport partagé", "en": "Shared report"} {
		tx := shareTexts[lang]
		var buf strings.Builder
		err := shareTmpl.Execute(&buf, map[string]any{"T": tx, "Title": "t", "Description": "d", "R": s.publicScan(sc, tx), "Home": "https://x", "Date": "d"})
		if err != nil || !strings.Contains(buf.String(), want) || !strings.Contains(buf.String(), `lang="`+lang+`"`) {
			t.Errorf("%s: %v", lang, err)
		}
	}
}
