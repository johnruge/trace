package filings

import (
	"cmp"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxPassages = 8
	passageSize = 1500 // bytes
	maxWords    = 20
)

// split cuts a text into parts of at most passageSize bytes: between lines where
// it can, otherwise between words, and never through a character.
func split(text string) []string {
	var parts []string
	for text = strings.TrimSpace(text); len(text) > passageSize; text = strings.TrimSpace(text) {
		end := strings.LastIndexByte(text[:passageSize+1], '\n')
		if end <= 0 {
			end = strings.LastIndexByte(text[:passageSize+1], ' ')
		}
		if end <= 0 {
			for end = passageSize; !utf8.RuneStart(text[end]); {
				end--
			}
		}
		parts = append(parts, strings.TrimSpace(text[:end]))
		text = text[end:]
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}

// best returns the parts that match the query best, in the document's order, and
// how many match at all. A part scores for each different word it has, and rare
// words score more, so "the" hardly counts.
func best(parts []string, query string) (picked []int, matches int) {
	var wanted []string
	for _, w := range words(possessive.ReplaceAllString(query, " ")) {
		if !slices.Contains(wanted, w) && len(wanted) < maxWords {
			wanted = append(wanted, w)
		}
	}
	has := make([][]bool, len(parts)) // has[i][j]: part i has wanted word j
	found := make([]int, len(wanted)) // how many parts have each word
	for i, p := range parts {
		has[i] = make([]bool, len(wanted))
		in := words(p)
		for j, w := range wanted {
			if slices.ContainsFunc(in, func(s string) bool { return fits(s, w) }) {
				has[i][j] = true
				found[j]++
			}
		}
	}
	scores := make([]float64, len(parts))
	for i := range parts {
		for j := range wanted {
			if has[i][j] {
				scores[i] += math.Log(1 + float64(len(parts))/float64(found[j]))
			}
		}
		if scores[i] > 0 {
			picked = append(picked, i)
		}
	}
	matches = len(picked)
	// Stable, so equal scores keep the document's order.
	slices.SortStableFunc(picked, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
	picked = picked[:min(len(picked), maxPassages)]
	slices.Sort(picked)
	return picked, matches
}

// possessive is the end of "Tesla's". Alone, the s would match almost every part.
var possessive = regexp.MustCompile(`(?i)['’]s\b`)

// fits reports whether a document's word is, or starts with, the wanted one. A
// number must be the same: 20 is not 2025.
func fits(word, wanted string) bool {
	return word == wanted || !unicode.IsDigit(rune(wanted[0])) && strings.HasPrefix(word, wanted)
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
