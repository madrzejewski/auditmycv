package report

import "testing"

func TestTranslateFinding(t *testing.T) {
	cases := []struct {
		lang, code string
		params     map[string]string
		title      string
	}{
		{"fr", "text_layer.ok", map[string]string{"chars": "1568"}, "Le PDF contient du texte (1568 caractères)"},
		{"fr", "pages.ok", map[string]string{"pages": "1"}, "1 page"},
		{"fr", "pages.ok", map[string]string{"pages": "2"}, "2 pages"},
		{"fr", "dates.ok", map[string]string{"count": "9"}, "Un seul format de date (9 dates)"},
		{"fr", "dates.ok", map[string]string{"count": ""}, "Un seul format de date"},
		{"fr", "sections.missing", map[string]string{"sections": "experience, skills"}, "Titres de rubrique habituels absents : expérience, compétences"},
		{"fr", "personal.data", map[string]string{"items": "birth,family"}, "Données personnelles : date de naissance, situation familiale"},
		{"en", "length.ok", map[string]string{"pages": "1"}, "Suitable length (1 page)"},
	}
	for _, c := range cases {
		got, _, ok := TranslateFinding(c.lang, c.code, c.params)
		if !ok || got != c.title {
			t.Errorf("%s %s: got %q (ok=%v), want %q", c.lang, c.code, got, ok, c.title)
		}
	}
	if _, _, ok := TranslateFinding("fr", "unknown.code", nil); ok {
		t.Error("unknown code should not translate")
	}
	if len(findingTexts["fr"]) != len(findingTexts["en"]) || len(findingTexts["fr"]) < 50 {
		t.Errorf("fr %d / en %d entries", len(findingTexts["fr"]), len(findingTexts["en"]))
	}
}

func TestPublicFindingCatalogue(t *testing.T) {
	for lang, catalog := range findingTexts {
		for code := range catalog {
			title, _, ok := PublicFinding(lang, code)
			if !ok || title == "" || placeholder.MatchString(title) {
				t.Errorf("missing public label for %s/%s", lang, code)
			}
		}
		if _, _, ok := PublicFinding(lang, "uncatalogued"); ok {
			t.Error("uncatalogued finding has a public label")
		}
	}
}
