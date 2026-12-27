package passages

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxTerms must fit in the 32 bits of candidate.hits.
const maxTerms = 20

// term is one word of the question.
type term struct {
	word  string
	whole bool // the document's word must be the same, or its plural
}

// possessive is the end of "Tesla's". Alone, the s would match almost every part.
var possessive = regexp.MustCompile(`(?i)['’]s\b`)

// ending is what changes between one and many, after the part that stays.
var ending = regexp.MustCompile(`(\w{3}[^aeiou])(?:y|ies)$|(ss|x|ch|sh)es$`)

func newTerms(words []string) []term {
	var terms []term
	text := strings.ToLower(possessive.ReplaceAllString(strings.Join(words, " "), " "))
	for w := range strings.FieldsFuncSeq(text, notWord) {
		t := term{word: w}
		first, _ := utf8.DecodeRuneInString(w)
		switch {
		case unicode.IsDigit(first) || len(w) < 4:
			t.whole = true // 20 is not 2025, and "ai" is not "aim"
		case w == "taxes":
			t = term{"tax", true}
		case len(w) > 5 && ending.MatchString(w): // "battery" should find "batteries", and "losses" "loss"
			t.word = ending.ReplaceAllString(w, "$1$2")
		case len(w) > 4 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
			t.word = strings.TrimSuffix(w, "s") // "chips" should find "chip"
		}
		if !slices.Contains(terms, t) {
			terms = append(terms, t)
		}
		if len(terms) == maxTerms {
			break
		}
	}
	return terms
}

func (t term) fits(word string) bool {
	rest, ok := strings.CutPrefix(word, t.word)
	return ok && (!t.whole || rest == "" || rest == "s" || rest == "es")
}

func hits(lower string, terms []term) (bits uint32) {
	if len(terms) == 0 {
		return 0
	}
	for w := range strings.FieldsFuncSeq(lower, notWord) {
		for j, t := range terms {
			if t.fits(w) {
				bits |= 1 << j
			}
		}
	}
	return bits
}

func notWord(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// starting returns the first word, or run of words, that starts with this one,
// or "". It doesn't look inside words: "elect" isn't in "select".
func starting(lower, stem string) string {
	stem = strings.TrimSuffix(stem, "*")
	for from := 0; stem != ""; {
		i := strings.Index(lower[from:], stem)
		if i < 0 {
			break
		}
		i += from
		from = i + len(stem)
		if before, _ := utf8.DecodeLastRuneInString(lower[:i]); i > 0 && !notWord(before) {
			continue
		}
		end := strings.IndexFunc(lower[from:], notWord)
		if end < 0 {
			end = len(lower) - from
		}
		return lower[i : from+end]
	}
	return ""
}

// countStarting counts how many of these the text has.
func countStarting(lower string, stems []string) (n int) {
	for _, stem := range stems {
		if starting(lower, stem) != "" {
			n++
		}
	}
	return n
}
