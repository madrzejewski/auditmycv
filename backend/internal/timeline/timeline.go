// Package timeline compares the reports of successive versions of a CV:
// which problems got fixed and which ones appeared.
package timeline

import (
	"regexp"
	"strings"

	"atscan/internal/report"
)

// Diff is the change from one version to the next. The findings keep their
// code and parameters, so that the website writes them in the reader's
// language.
type Diff struct {
	Resolved   []report.Finding `json:"resolved"`   // problems gone
	Introduced []report.Finding `json:"introduced"` // new problems
}

var digits = regexp.MustCompile(`\d+`)

// key identifies a finding across versions: its check and its code ("3 of 5
// keywords" and "4 of 5 keywords" are one finding), else its title without
// numbers.
func key(f report.Finding) string {
	if f.Code != "" {
		return f.ID + "|" + f.Code
	}
	return f.ID + "|" + strings.ToLower(digits.ReplaceAllString(f.Title, "#"))
}

// problems lists the findings that are not "ok", once each, in report order.
func problems(r *report.Report) (map[string]bool, []report.Finding) {
	seen, list := map[string]bool{}, []report.Finding{}
	for _, f := range r.Findings {
		if k := key(f); f.Level != "ok" && !seen[k] {
			seen[k] = true
			list = append(list, report.Finding{ID: f.ID, Level: f.Level, Title: f.Title, Code: f.Code, Params: f.Params})
		}
	}
	return seen, list
}

// Compare describes the change from prev to next.
func Compare(prev, next *report.Report) Diff {
	var d Diff
	before, prevList := problems(prev)
	after, nextList := problems(next)
	for _, f := range prevList {
		if !after[key(f)] {
			d.Resolved = append(d.Resolved, f)
		}
	}
	for _, f := range nextList {
		if !before[key(f)] {
			d.Introduced = append(d.Introduced, f)
		}
	}
	return d
}
