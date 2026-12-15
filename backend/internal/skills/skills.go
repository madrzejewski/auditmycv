// Package skills recognises normalised keywords (skills, technologies,
// methods, tools, spoken languages) in a CV or a job ad, and classifies the
// document into a broad job family.
//
// The catalogue is catalog.txt, embedded: one canonical entry per keyword
// with its spellings. Matching is done on tokens, not with one regular
// expression per entry: the text is cut into words once, then every phrase of
// up to five words is looked up in a map. Linear in the size of the text,
// whatever the size of the catalogue.
package skills

import (
	"bufio"
	_ "embed"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed catalog.txt
var catalogText string

// Families are broad job families: wide on purpose, a CV belongs to one of them.
var Families = []string{"tech", "data", "design", "marketing", "sales", "finance", "hr", "legal", "health",
	"engineering", "construction", "logistics", "education", "admin", "hospitality", "other"}

// IsFamily reports whether f is a known family id.
func IsFamily(f string) bool {
	for _, x := range Families {
		if x == f {
			return true
		}
	}
	return false
}

// Keyword is one catalogue entry.
type Keyword struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Families []string `json:"families"` // empty: any job (not used to classify)
	Aliases  []string `json:"aliases"`
}

// Hit is a keyword found in a text, with its number of occurrences.
type Hit struct {
	Keyword
	Count int `json:"count"`
}

// FamilyScore is a family and its share of the classifying keywords (0-100).
type FamilyScore struct {
	Family string `json:"family"`
	Score  int    `json:"score"`
}

type phrase struct {
	tokens        []string
	caseSensitive bool
	kw            *Keyword
}

// Catalog is the parsed catalogue and its lookup tables.
type Catalog struct {
	Keywords []*Keyword
	byFirst  map[string][]phrase // first token (folded) → phrases starting with it
	maxLen   int
}

var defaultCatalog = mustParse(catalogText)

// Default returns the embedded catalogue.
func Default() *Catalog { return defaultCatalog }

func mustParse(text string) *Catalog {
	c, err := Parse(text)
	if err != nil {
		panic(err)
	}
	return c
}

// Parse reads a catalogue in the catalog.txt format.
func Parse(text string) (*Catalog, error) {
	c := &Catalog{byFirst: map[string][]phrase{}}
	ids := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(text))
	line := 0
	for sc.Scan() {
		line++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		parts := strings.Split(raw, "|")
		if len(parts) != 4 {
			return nil, fmt.Errorf("catalog line %d: want 4 fields", line)
		}
		name, kind, fams := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		kw := &Keyword{ID: Slug(name), Name: name, Kind: kind}
		if ids[kw.ID] {
			return nil, fmt.Errorf("catalog line %d: duplicate %q", line, kw.ID)
		}
		ids[kw.ID] = true
		for _, f := range strings.Split(fams, ",") {
			f = strings.TrimSpace(f)
			if f == "*" || f == "" {
				continue
			}
			if !IsFamily(f) {
				return nil, fmt.Errorf("catalog line %d: unknown family %q", line, f)
			}
			kw.Families = append(kw.Families, f)
		}
		aliases := []string{name}
		for _, a := range strings.Split(parts[3], ";") {
			if a = strings.TrimSpace(a); a != "" {
				aliases = append(aliases, a)
			}
		}
		// The canonical name is case-sensitive when one of its aliases says so
		// with the same spelling ("Go" | =Go).
		strictName := false
		for _, a := range aliases[1:] {
			if strings.HasPrefix(a, "=") && strings.EqualFold(a[1:], name) {
				strictName = true
			}
		}
		for i, a := range aliases {
			cs := strings.HasPrefix(a, "=") || (i == 0 && strictName)
			a = strings.TrimPrefix(a, "=")
			toks := tokens(a)
			if len(toks) == 0 {
				continue
			}
			kw.Aliases = append(kw.Aliases, a)
			p := phrase{caseSensitive: cs, kw: kw}
			for _, t := range toks {
				if cs {
					p.tokens = append(p.tokens, t)
				} else {
					p.tokens = append(p.tokens, fold(t))
				}
			}
			first := fold(toks[0])
			c.byFirst[first] = append(c.byFirst[first], p)
			c.maxLen = max(c.maxLen, len(toks))
		}
		c.Keywords = append(c.Keywords, kw)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	// Longest phrases first: "apache kafka" before "apache".
	for k := range c.byFirst {
		sort.SliceStable(c.byFirst[k], func(i, j int) bool { return len(c.byFirst[k][i].tokens) > len(c.byFirst[k][j].tokens) })
	}
	return c, nil
}

// Find returns the keywords present in the text, most frequent first.
func (c *Catalog) Find(text string) []Hit {
	toks := tokens(text)
	folded := make([]string, len(toks))
	for i, t := range toks {
		folded[i] = fold(t)
	}
	counts := map[*Keyword]int{}
	for i := 0; i < len(toks); {
		matched := 0
		for _, p := range c.byFirst[folded[i]] {
			n := len(p.tokens)
			if i+n > len(toks) {
				continue
			}
			ok := true
			for j, want := range p.tokens {
				got := folded[i+j]
				if p.caseSensitive {
					got = toks[i+j]
				}
				if got != want {
					ok = false
					break
				}
			}
			if ok {
				counts[p.kw]++
				matched = n
				break
			}
		}
		i += max(matched, 1)
	}
	hits := make([]Hit, 0, len(counts))
	for kw, n := range counts {
		hits = append(hits, Hit{Keyword: *kw, Count: n})
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Count != hits[j].Count {
			return hits[i].Count > hits[j].Count
		}
		return hits[i].Name < hits[j].Name
	})
	return hits
}

// Classify scores the families from the keywords found: each keyword gives
// one point, shared between its families; keywords common to any job give
// nothing. The headline (job title), when given, counts three times. Scores
// are percentages of the total; "other" when too few keywords point anywhere.
func (c *Catalog) Classify(hits []Hit, headline string) []FamilyScore {
	score := map[string]float64{}
	add := func(h Hit, weight float64) {
		if len(h.Families) == 0 {
			return
		}
		for _, f := range h.Families {
			score[f] += weight / float64(len(h.Families))
		}
	}
	for _, h := range hits {
		add(h, 1)
	}
	if headline != "" {
		for _, h := range c.Find(headline) {
			add(h, 3)
		}
	}
	total := 0.0
	for _, s := range score {
		total += s
	}
	if total < 2 {
		return []FamilyScore{{Family: "other", Score: 100}}
	}
	out := make([]FamilyScore, 0, len(score))
	for f, s := range score {
		out = append(out, FamilyScore{Family: f, Score: int(100*s/total + 0.5)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Family < out[j].Family
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// tokens cuts a text into words: letters, digits, and the characters that
// belong inside technology names (C++, C#, Node.js, CI/CD, R&D, k8s).
func tokens(s string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		t := strings.TrimRight(b.String(), ".-/&")
		if t != "" {
			out = append(out, t)
		}
		b.Reset()
	}
	runes := []rune(s)
	for i, r := range runes {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '+' || r == '#':
			if b.Len() > 0 {
				b.WriteRune(r)
			} else {
				flush()
			}
		case r == '.' || r == '-' || r == '/' || r == '&':
			// Inside a word only: "Node.js", "CI/CD", "R&D"; a leading dot too (".NET").
			next := i+1 < len(runes) && (unicode.IsLetter(runes[i+1]) || unicode.IsDigit(runes[i+1]))
			if next && (b.Len() > 0 || r == '.') {
				b.WriteRune(r)
			} else {
				flush()
			}
		case r == '\'' || r == '’':
			// "d'équipe": the apostrophe stays inside the word, as in the catalogue.
			if b.Len() > 0 && i+1 < len(runes) && unicode.IsLetter(runes[i+1]) {
				b.WriteRune('\'')
			} else {
				flush()
			}
		default:
			flush()
		}
	}
	flush()
	return out
}

// fold lowercases and removes accents: "Électronique" → "electronique".
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return strings.ReplaceAll(b.String(), "œ", "oe")
}

// Slug is the stable id of a canonical name: "Node.js" → "node-js", "C#" → "c-sharp".
func Slug(name string) string {
	s := fold(name)
	s = strings.NewReplacer("c++", "c-plus-plus", "c#", "c-sharp", "f#", "f-sharp", ".net", "dotnet").Replace(s)
	var b strings.Builder
	dash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}
