package report

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"strings"
)

// The findings' texts in French and English, exported from the website
// (web/src/i18n/findings.ts, by web/scripts/export-findings.ts) so that the
// server-rendered pages say the same thing as the report page.
//
//go:embed findings.json
var findingsJSON []byte

type findingText struct {
	T string `json:"t"`
	A string `json:"a"`
}

var findingTexts = func() map[string]map[string]findingText {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(findingsJSON, &raw); err != nil {
		panic("report: findings.json: " + err.Error())
	}
	out := map[string]map[string]findingText{}
	for lang, v := range raw {
		if lang == "names" {
			continue
		}
		m := map[string]findingText{}
		if err := json.Unmarshal(v, &m); err != nil {
			panic("report: findings.json: " + err.Error())
		}
		out[lang] = m
	}
	return out
}()

// listNames translates the parameters that are lists of keys (missing
// sections, personal data).
var listNames = func() map[string]map[string]string {
	var raw struct {
		Names map[string]map[string]string `json:"names"`
	}
	_ = json.Unmarshal(findingsJSON, &raw)
	return raw.Names
}()

var (
	placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)
	onePages    = regexp.MustCompile(`\b1 pages\b`)
)

// TranslateFinding returns the title and advice of a finding in lang ("fr",
// "en"); ok is false for an unknown code (keep the engine's English text).
func TranslateFinding(lang, code string, params map[string]string) (title, advice string, ok bool) {
	e, ok := findingTexts[lang][code]
	if !ok {
		return "", "", false
	}
	return fill(lang, e.T, params), fill(lang, e.A, params), true
}

func fill(lang, s string, params map[string]string) string {
	// An optional part whose value is missing goes: " ({count} dates)".
	for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
		if params[m[1]] == "" {
			s = regexp.MustCompile(` ?\([^()]*\{`+m[1]+`\}[^()]*\)`).ReplaceAllString(s, "")
		}
	}
	s = placeholder.ReplaceAllStringFunc(s, func(ph string) string {
		k := ph[1 : len(ph)-1]
		v := params[k]
		if k == "sections" || k == "items" {
			var parts []string
			for _, x := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' }) {
				if n, ok := listNames[lang][x]; ok {
					x = n
				}
				parts = append(parts, x)
			}
			return strings.Join(parts, ", ")
		}
		return v
	})
	return onePages.ReplaceAllString(s, "1 page")
}
