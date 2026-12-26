// Package quote checks that a quote really appears in a saved source.
package quote

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Find looks for quote in text and returns where it is, in bytes. Show
// text[start:end] to the reader, not the quote that was passed in.
//
// Words, numbers, capitals and punctuation must match exactly. Only differences
// a reader wouldn't notice are allowed: spacing and line breaks, curly or
// straight quote marks, the kind of hyphen, and invisible characters.
//
// A quote can't start or end partway through a word or number, or leave off a
// minus sign: "profitable" is not a quote from "unprofitable", nor "5%" from "-5%".
func Find(text, quote string) (start, end int, ok bool) {
	t, at := fold(text)
	q, _ := fold(quote)
	q = strings.TrimSpace(q)
	if q == "" {
		return 0, 0, false
	}
	for from := 0; ; {
		i := strings.Index(t[from:], q)
		if i < 0 {
			return 0, 0, false
		}
		i += from
		j := i + len(q)
		if !splits(t, i) && !splits(t, j) && !dropsBrackets(t, i) {
			_, last := utf8.DecodeLastRuneInString(t[:j])
			_, size := utf8.DecodeRuneInString(text[at[j-last]:])
			return at[i], at[j-last] + size, true
		}
		from = i + 1
	}
}

// fold evens out the differences Find allows. at[i] is where byte i of the
// result came from in s.
func fold(s string) (folded string, at []int) {
	var b strings.Builder
	at = make([]int, 0, len(s))
	space := false
	for i, r := range s {
		switch r {
		case '\u00ad', '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff': // invisible
			continue
		case '‘', '’':
			r = '\''
		case '“', '”':
			r = '"'
		case '\u2010', '\u2011', '\u2012', '–', '\u2212': // not the em dash, which separates words
			r = '-'
		}
		if unicode.IsSpace(r) {
			if space {
				continue
			}
			r = ' '
		}
		space = r == ' '
		n := b.Len()
		b.WriteRune(r)
		for range b.Len() - n {
			at = append(at, i)
		}
	}
	return b.String(), at
}

// splits reports whether position i in t is inside a word or number.
func splits(t string, i int) bool {
	before, size := utf8.DecodeLastRuneInString(t[:i])
	before2, _ := utf8.DecodeLastRuneInString(t[:i-size])
	after, size := utf8.DecodeRuneInString(t[i:])
	after2, _ := utf8.DecodeRuneInString(t[i+size:])
	return inWord(before) && inWord(after) ||
		joins(before2, before, after) || inWord(before) && joins(before, after, after2)
}

// joins reports whether mark ties its neighbours together, as in can't,
// non-recurring, 4.1 and -5.
func joins(left, mark, right rune) bool {
	switch mark {
	case '\'':
		return inWord(left) && inWord(right)
	case '-':
		return inWord(left) && inWord(right) || unicode.IsDigit(right) || unicode.Is(unicode.Sc, right)
	case '.', ',':
		return unicode.IsDigit(right) && !unicode.IsLetter(left) // a letter means a footnote: "sales.5"
	}
	return false
}

func inWord(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r))
}

// dropsBrackets reports whether a quote starting at i begins with a number in
// brackets but leaves the opening one off. Accounts write a loss of 5 as (5).
func dropsBrackets(t string, i int) bool {
	spaceOrCurrency := func(r rune) bool { return r == ' ' || unicode.Is(unicode.Sc, r) }
	if !strings.HasSuffix(strings.TrimRightFunc(t[:i], spaceOrCurrency), "(") {
		return false
	}
	number := strings.TrimLeftFunc(t[i:], spaceOrCurrency)
	rest := strings.TrimLeft(number, "0123456789.,")
	return rest != number && strings.HasPrefix(strings.TrimLeft(rest, " %"), ")")
}
