package timeline

import (
	"testing"

	"atscan/internal/report"
)

func TestCompare(t *testing.T) {
	v1 := &report.Report{Findings: []report.Finding{
		{ID: "characters", Level: "warn", Code: "characters.icons", Title: "Icons extracted as meaningless characters"},
		{ID: "bullets", Level: "warn", Code: "bullets.detached", Title: "Bullets detached from their text"},
		{ID: "keywords", Level: "warn", Title: "Keywords: 3 of 10 found"},
	}}
	v2 := &report.Report{Findings: []report.Finding{
		{ID: "keywords", Level: "warn", Title: "Keywords: 7 of 10 found"},
		{ID: "dates", Level: "warn", Code: "dates.formats", Params: map[string]string{"count": "3"}, Title: "Several date formats"},
		{ID: "bullets", Level: "ok", Code: "bullets.ok", Title: "Bullets stay with their text"},
	}}
	d := Compare(v1, v2)
	if len(d.Resolved) != 2 || d.Resolved[0].Code != "characters.icons" || d.Resolved[1].Code != "bullets.detached" {
		t.Errorf("resolved: %+v", d.Resolved)
	}
	if len(d.Introduced) != 1 || d.Introduced[0].Code != "dates.formats" || d.Introduced[0].Params["count"] != "3" {
		t.Errorf("introduced: %+v", d.Introduced)
	}
}
