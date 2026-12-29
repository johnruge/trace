package ask

import (
	"fmt"
	"slices"
	"strings"

	"github.com/johnruge/trace/internal/stockpack/sec"
)

// spelled are the words worth finding behind a typing mistake: those that decide
// what a question is about. Short ones are left out, because a slip in them often
// makes another real word.
var spelled = strings.Fields(`quarter quarterly yesterday annual
	earnings revenue revenues income profit profits profitable equity inventory liabilities expenditure expenditures operating turnover
	dividend dividends buyback buybacks repurchase guidance outlook forecast
	leadership executive executives president chairman director directors resigned resignation compensation
	acquisition acquisitions acquired merger mergers takeover partnership agreement bankruptcy bankrupt cybersecurity
	restructuring layoffs impairment restatement auditor shareholder shareholders stockholder stockholders
	lawsuit lawsuits litigation investigation settlement antitrust competition competitors employees customers liquidity`)

// realWords are one letter away from those, but mean something else.
var realWords = wordSet(`annul annal anneal quartet quartets quartered divided divider earrings revenge revenged revenges mercers meagers inventor inventors
	directory directed employers employee employed customer competitor prophet profited profiteer profitably
	acquire reigned resignee resined antirust foremast menger merker
	repurchased repurchaser operation operated acquirer acquires mercer merged merges merge meager
	executed execution forecasts forecaster outlooks auditory audition designed incomes incoming equities`)

// Singular words that people use for a topic known by its plural, unless one of
// these comes next: "interest earning assets", "as a result of".
var (
	plurals      = map[string]string{"earning": "earnings", "result": "results"}
	notThePlural = wordSet(`asset assets power of in from`)
)

// mend corrects a word with one mistake: a letter wrong, missing or extra, or two
// swapped. It says so, because it may be wrong. Words that could be a company's
// name stay as they are, and so does everything when ix has a name for them.
func (q *Question) mend(t *text, ix *sec.Index) {
	words := tokens(t.low)
	singular := !earnsRE.Match(t.low) // "how much is it earning" is about net income
	// From the end, so that the positions of the words before stay right.
	for i := len(words) - 1; i >= 0; i-- {
		w := words[i]
		if more, ok := plurals[w.plain()]; ok {
			if singular && (i+1 == len(words) || !notThePlural[words[i+1].plain()]) {
				t.replace(w.start, w.end, more)
			}
			continue
		}
		if right := correct(w.text); right != "" && len(ix.Weak(t.typed[w.start:w.end])) == 0 {
			t.replace(w.start, w.end, right)
			q.note(fmt.Sprintf("One word looked misspelled and was read as %q.", right))
		}
	}
}

// correct returns the word that was meant, or nothing if that isn't clear.
func correct(typed string) (meant string) {
	if len(typed) < 5 || realWords[typed] {
		return ""
	}
	for _, right := range spelled {
		switch {
		case slices.Contains(token{text: typed}.forms(), right), slices.Contains(token{text: right}.forms(), typed):
			return "" // it is right, or only its s is different
		case typed[0] != right[0] || !sec.OneMistake(typed, right):
		case meant != "" && strings.TrimSuffix(right, "s") != strings.TrimSuffix(meant, "s"):
			return "" // it could be either
		case meant == "":
			meant = right
		}
	}
	return meant
}

// replace puts another word in all copies, so that positions still agree.
func (t *text) replace(start, end int, word string) {
	t.typed = t.typed[:start] + word + t.typed[end:]
	t.left = append(append(append([]byte{}, t.left[:start]...), word...), t.left[end:]...)
	t.low = append(append(append([]byte{}, t.low[:start]...), word...), t.low[end:]...)
}
