// Package match scores a CV against a job ad without AI: is each required
// keyword written in the CV, the way an ATS would look for it?
//
// The final relevance score blends this deterministic coverage (what a
// keyword-based ATS sees) with the AI's semantic judgment (what a recruiter
// would see). Both are shown, so the number is never a black box.
package match

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

type Result struct {
	Score           int      `json:"score"`         // blended, 0-100
	KeywordScore    int      `json:"keyword_score"` // deterministic coverage
	AIScore         *int     `json:"ai_score"`      // semantic, when available
	MustFound       []string `json:"must_found"`
	MustMissing     []string `json:"must_missing"`
	NiceFound       []string `json:"nice_found"`
	NiceMissing     []string `json:"nice_missing"`
	KeywordsFound   []string `json:"keywords_found"`
	KeywordsMissing []string `json:"keywords_missing"`
}

// Weights of the blend when the AI score exists.
const keywordWeight, aiWeight = 0.5, 0.5

func Compute(cvText string, mustHave, niceToHave, keywords []string, aiScore *int) Result {
	cv := " " + Normalize(cvText) + " "
	var r Result
	r.MustFound, r.MustMissing = split(cv, mustHave)
	r.NiceFound, r.NiceMissing = split(cv, niceToHave)
	r.KeywordsFound, r.KeywordsMissing = split(cv, keywords)

	// Must-haves count double. Keywords count once, like nice-to-haves.
	num := 2*len(r.MustFound) + len(r.NiceFound) + len(r.KeywordsFound)
	den := 2*(len(mustHave)) + len(niceToHave) + len(keywords)
	if den > 0 {
		r.KeywordScore = int(100*float64(num)/float64(den) + 0.5)
	}
	r.Score = r.KeywordScore
	if aiScore != nil {
		r.AIScore = aiScore
		r.Score = int(keywordWeight*float64(r.KeywordScore) + aiWeight*float64(*aiScore) + 0.5)
	}
	return r
}

func split(cv string, items []string) (found, missing []string) {
	found, missing = []string{}, []string{}
	for _, it := range items {
		if Contains(cv, it) {
			found = append(found, it)
		} else {
			missing = append(missing, it)
		}
	}
	return found, missing
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}+#.]+`)

// Normalize folds case and accents and turns punctuation into spaces, so
// "Compétences", "competences" and "COMPÉTENCES" compare equal.
func Normalize(s string) string {
	t := transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	folded, _, err := transform.String(t, s)
	if err != nil {
		folded = s
	}
	folded = strings.ToLower(folded)
	return strings.Join(strings.Fields(nonWord.ReplaceAllString(folded, " ")), " ")
}

// Contains reports whether the requirement appears in the normalized CV as
// whole words. Long requirements ("5+ years of Python") match when their
// significant words all appear.
func Contains(normalizedCV, requirement string) bool {
	req := Normalize(requirement)
	if req == "" {
		return false
	}
	if strings.Contains(normalizedCV, " "+req+" ") {
		return true
	}
	words := strings.Fields(req)
	if len(words) < 3 {
		return false
	}
	significant := 0
	for _, w := range words {
		if len([]rune(w)) < 4 || stop[w] {
			continue
		}
		significant++
		if !strings.Contains(normalizedCV, " "+w+" ") {
			return false
		}
	}
	return significant > 0
}

var stop = map[string]bool{
	"years": true, "year": true, "with": true, "from": true, "experience": true, "ans": true, "annees": true,
	"avec": true, "dans": true, "pour": true, "minimum": true, "least": true, "knowledge": true, "connaissance": true,
}
