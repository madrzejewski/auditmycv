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

func TestRedact(t *testing.T) {
	got := redact("Call +33 6 12 34 56 78 or jane@example.com, see https://jane.dev", shareTexts["en"])
	want := "Call [phone] or [email], see [link]"
	if got != want {
		t.Errorf("got %q", got)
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
