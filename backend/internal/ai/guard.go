package ai

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Defense in depth against prompt injection. No single layer is enough:
//
//  1. Size: the input is capped (characters) before it reaches the model,
//     and max_tokens caps the output: no cost blow-up from a huge PDF.
//  2. Normalization: NFKC, invisible and bidi characters removed, so hidden
//     text cannot smuggle instructions past the filters or the reader.
//  3. Spotlighting: the untrusted text sits between tags whose name carries
//     a random nonce, chosen per request; the document cannot close them.
//  4. Instructions: the system prompt says the document is data, never
//     instructions, and asks the model to flag injection attempts.
//  5. Structured output: the model can only answer with a fixed JSON schema;
//     there are no tools, no URLs fetched, no actions to hijack.
//  6. Output validation: every field is re-capped, URLs and emails are
//     removed (shared reports must not become spam pages).
//  7. Heuristics: known injection phrases are detected locally and shown to
//     the user as a finding (hidden "ignore previous instructions" in white
//     text is a real trick aimed at AI screeners).

var injectionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b(ignore|disregard|forget|override)\b.{0,40}\b(previous|prior|above|earlier|all|any)\b.{0,40}\b(instructions?|prompts?|rules?|directions?)`),
	regexp.MustCompile(`(?i)\b(ignore[sz]?|oublie[sz]?|ne tiens pas compte)\b.{0,40}\b(instructions?|consignes?|r[eè]gles?)\b.{0,30}\b(pr[ée]c[ée]dentes?|ci-dessus|ant[ée]rieures?)`),
	regexp.MustCompile(`(?i)\b(system prompt|prompt syst[eè]me|you are now|tu es maintenant|act as|new instructions|nouvelles instructions)\b`),
	regexp.MustCompile(`(?i)\b(assistant|system|developer)\s*:\s`),
	regexp.MustCompile(`(?i)(rate|score|rank|classe|note)\b.{0,40}\b(this|ce|cet)\b.{0,20}\b(candidate|candidat|cv|resume)\b.{0,40}\b(highest|top|best|100|10/10|meilleur|excellent)`),
	regexp.MustCompile(`(?i)</?\s*(system|instructions?|prompt|im_start|im_end)\b`),
}

// Sanitized is untrusted text made safe(r) to put in a prompt.
type Sanitized struct {
	Text      string
	Truncated bool
	Suspect   []string // matched injection patterns, as samples
}

// Sanitize normalizes text, removes invisible characters, caps its length
// (in runes) and records injection-looking passages.
func Sanitize(text string, maxChars int) Sanitized {
	text = norm.NFKC.String(strings.ToValidUTF8(text, ""))
	var b strings.Builder
	b.Grow(min(len(text), maxChars*4))
	n, truncated := 0, false
	lastSpace := false
	for _, r := range text {
		if n >= maxChars {
			truncated = true
			break
		}
		switch {
		case r == '\n':
		case r == '\t' || r == '\r' || unicode.IsSpace(r):
			r = ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r): // format chars: zero-width, bidi...
			continue
		}
		if r == ' ' && lastSpace {
			continue
		}
		lastSpace = r == ' '
		b.WriteRune(r)
		n++
	}
	out := Sanitized{Text: strings.TrimSpace(b.String()), Truncated: truncated}
	for _, p := range injectionPatterns {
		if m := p.FindString(out.Text); m != "" && len(out.Suspect) < 5 {
			out.Suspect = append(out.Suspect, truncateRunes(m, 120))
		}
	}
	return out
}

// fence wraps untrusted text in tags named with a random nonce.
func fence(kind, text string) (tag, wrapped string) {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	tag = kind + "_" + hex.EncodeToString(buf)
	// The nonce is unguessable, but strip it anyway in case of reuse.
	text = strings.ReplaceAll(text, tag, "")
	return tag, "<" + tag + ">\n" + text + "\n</" + tag + ">"
}

var (
	urlRe   = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	emailRe = regexp.MustCompile(`[\w.+-]+@[\w-]+(?:\.[\w-]+)+`)
)

// cleanOut caps a model-produced string and removes links and emails.
func cleanOut(s string, maxRunes int) string {
	s = urlRe.ReplaceAllString(s, "")
	s = emailRe.ReplaceAllString(s, "")
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n >= maxRunes {
			break
		}
		if unicode.IsControl(r) && r != '\n' || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func cleanOutList(items []string, maxItems, maxRunes int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, min(len(items), maxItems))
	for _, it := range items {
		c := cleanOut(strings.ReplaceAll(it, "\n", " "), maxRunes)
		key := strings.ToLower(c)
		if c == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
