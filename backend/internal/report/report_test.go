package report

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `{"version":1,"ok":true,"pages":1,"chars":20,"truncated":false,"verdict":"warn","score":250,
"counts":{"ok":1,"warn":1,"fail":0,"bogus":9},"findings":[{"id":"bullets","level":"evil","title":"T\u0000itle\u202e",
"detail":"d","samples":["a","b"]}],"properties":{"Title":"x","Secret":"y"},"fonts":[],"extractors":[],
"text":"hello\u200b world\u0007","keywords":["Go"],"contact":{"email":true,"phone":false},
"profile":{"fields":{"name":"Jane\u202eDoe","headline":"","email":"","phone":"","location":"","links":[]},"sections":[],
"experience":[{"title":"Engineer\u0000","organization":"ACME","dates":"2020 – 2024"}],"education":[],"skills":[],"languages":[],
"completeness":150,"detached_dates":[]},"openresume":null}`

func TestParseSanitizes(t *testing.T) {
	r, err := Parse(strings.NewReader(sample+"\x00\x00\x00"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	if r.Score != 100 {
		t.Errorf("score not clamped: %d", r.Score)
	}
	if _, ok := r.Counts["bogus"]; ok {
		t.Error("unknown count kept")
	}
	if f := r.Findings[0]; f.Level != "warn" || f.Title != "Title" {
		t.Errorf("finding not sanitized: %+v", f)
	}
	if _, ok := r.Properties["Secret"]; ok {
		t.Error("unexpected property kept")
	}
	if p := r.Profile; p == nil || p.Fields.Name != "JaneDoe" || p.Experience[0].Title != "Engineer" || p.Completeness != 100 {
		t.Errorf("profile not sanitized: %+v", r.Profile)
	}
	if r.Text != "hello world" {
		t.Errorf("text not cleaned: %q", r.Text)
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	if _, err := Parse(strings.NewReader(`{"version":1,"evil":true}`), 10); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestParseTruncatesText(t *testing.T) {
	in := strings.Replace(sample, `"hello\u200b world\u0007"`, `"`+strings.Repeat("a", 50)+`"`, 1)
	r, err := Parse(strings.NewReader(in), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Text) != 10 || !r.Truncated {
		t.Errorf("got %d chars, truncated=%v", len(r.Text), r.Truncated)
	}
}

func TestParseRejectsHugeOutput(t *testing.T) {
	if _, err := Parse(strings.NewReader(strings.Repeat(" ", MaxReportBytes+10)), 10); err == nil {
		t.Fatal("oversized report accepted")
	}
}

// Real engine 2.2.0 outputs (sample CVs of the repository) decode strictly.
func TestParseEngineV2Outputs(t *testing.T) {
	files, _ := filepath.Glob("testdata/v2-*.json")
	if len(files) == 0 {
		t.Fatal("no testdata")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		rep, err := Parse(bytes.NewReader(data), 60_000)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if rep.Version != 2 || rep.ATS == nil || len(rep.Texts) < 4 || rep.OpenResume == nil {
			t.Errorf("%s: v%d ats=%v texts=%d openresume=%v", f, rep.Version, rep.ATS != nil, len(rep.Texts), rep.OpenResume != nil)
		}
		coded := 0
		for _, fd := range rep.Findings {
			if fd.Code != "" {
				coded++
			}
		}
		if coded != len(rep.Findings) {
			t.Errorf("%s: %d of %d findings have a code", f, coded, len(rep.Findings))
		}
	}
}
