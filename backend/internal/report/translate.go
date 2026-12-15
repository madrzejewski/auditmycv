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

// PublicFinding uses only application-owned text. Parameterized titles have
// public variants so that names, excerpts and other PDF values never reach
// a share page, even for reports produced by an older engine.
func PublicFinding(lang, code string) (title, advice string, ok bool) {
	e, ok := findingTexts[lang][code]
	if !ok {
		return "", "", false
	}
	title = e.T
	if placeholder.MatchString(title) {
		title = publicTitles[lang][code]
		if title == "" {
			return "", "", false
		}
	}
	if !placeholder.MatchString(e.A) {
		advice = e.A
	}
	return title, advice, true
}

var publicTitles = map[string]map[string]string{
	"fr": {
		"text_layer.ok":           "Le PDF contient du texte",
		"extractors.ok":           "Les extracteurs ont lu le PDF",
		"pages.many":              "Le CV dépasse deux pages",
		"pages.ok":                "Nombre de pages adapté",
		"fonts.ok":                "Polices incorporées avec table Unicode",
		"contact.email_partial":   "Adresse e-mail détectée par certains extracteurs seulement",
		"contact.phone_partial":   "Téléphone détecté par certains extracteurs seulement",
		"sections.missing":        "Des titres de rubrique habituels sont absents",
		"dates.ok":                "Les dates suivent un seul format",
		"profile.undated":         "Des postes sont indiqués sans dates",
		"profile.completeness":    "Champs du profil candidat renseignés",
		"length.too_long":         "CV long",
		"length.two_pages_junior": "CV de deux pages pour un profil junior",
		"length.ok":               "Longueur de CV adaptée",
		"density.sparse":          "Peu de texte par page",
		"density.dense":           "Pages denses en texte",
		"results.few":             "Peu de résultats chiffrés",
		"results.ok":              "Des résultats sont chiffrés",
		"verbs.few":               "Peu de lignes commencent par un verbe d’action",
		"verbs.ok":                "Présence de verbes d’action en début de ligne",
		"bullets.long":            "Certaines lignes dépassent 220 caractères",
		"pronouns.many":           "Usage fréquent de la première personne",
		"headline.ok":             "Titre de poste détecté",
		"languages.no_level":      "Niveau de langue non précisé",
		"personal.data":           "Présence de données personnelles",
		"photo.present":           "Le PDF contient des images",
		"cliches.found":           "Présence d’adjectifs génériques",
	},
	"en": {
		"text_layer.ok":           "The PDF has a text layer",
		"extractors.ok":           "The extractors could read the PDF",
		"pages.many":              "The CV is longer than two pages",
		"pages.ok":                "Suitable page count",
		"fonts.ok":                "Fonts embedded with a Unicode table",
		"contact.email_partial":   "Only some extractors found the email address",
		"contact.phone_partial":   "Only some extractors found the phone number",
		"sections.missing":        "Some usual section titles are missing",
		"dates.ok":                "Dates follow one format",
		"profile.undated":         "Some positions have no dates",
		"profile.completeness":    "Candidate profile fields detected",
		"length.too_long":         "Long CV",
		"length.two_pages_junior": "Two-page CV for a junior profile",
		"length.ok":               "Suitable CV length",
		"density.sparse":          "Low text density per page",
		"density.dense":           "High text density per page",
		"results.few":             "Few quantified results",
		"results.ok":              "Quantified results included",
		"verbs.few":               "Few lines start with an action verb",
		"verbs.ok":                "Lines start with action verbs",
		"bullets.long":            "Some lines exceed 220 characters",
		"pronouns.many":           "Frequent first-person wording",
		"headline.ok":             "Job title detected",
		"languages.no_level":      "Language proficiency level missing",
		"personal.data":           "Personal data present",
		"photo.present":           "The PDF contains images",
		"cliches.found":           "Generic adjectives used",
	},
}
