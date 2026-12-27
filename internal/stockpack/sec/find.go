package sec

import (
	"slices"
	"strings"
	"unicode"
)

// bigEnough is how far down the list, largest companies first, a one-word name
// counts when nothing was typed in capitals. Further down, many are ordinary words.
const bigEnough = 1500

// Words that are also tickers or company names, but rarely mean the company.
// "$AI" still finds the ticker.
var ordinary = set(`a i ai all an and are as at be best big by can ceo cfo coo cto did do does down drop eps etf ev
	fall fda fell for from fy gdp go good had has have how in ipo is it its last low march may me more move much new news
	next now of on one or out pe price q1 q2 q3 q4 rise rose sec share shares since so stock that the this to today uk up us
	usa was week what when where which who why will with year yesterday you your
	aov arpu arr aum bps cagr capex cogs cpi dau dei dtc ebit ebitda esg fcf fx gaap ir jv kpi loi m&a mau mrr nda nim oem
	opex pr r&d roa roe roi roic saas sg&a ttm yoy qoq ytd`)

// Company names that are also everyday words. They count only with a capital.
var everyday = set(`ball block carrier energy gap global key match progressive root snap sun target unity`)

// Endings that people leave out of a company's name.
var endings = set(`inc incorporated corp corporation co company cos ltd limited plc llc lp sa nv ag se ab asa holdings holding
	group trust com the de new adr ads class a b`)

// What people call a few companies whose official name is different.
var nicknames = map[string]string{"google": "GOOGL", "facebook": "META", "meta": "META", "disney": "DIS"}

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// Find returns the companies a question names, by ticker or by name. More than
// one means the question isn't clear, or is about several. sure is false if they
// only share the first word of their names, which may just be a word: "First
// quarter". list has the largest companies first, as the SEC's does.
func Find(list []Company, question string) (found []Company, sure bool) {
	typed := strings.Fields(question)
	hasLower := strings.IndexFunc(question, unicode.IsLower) >= 0
	add := func(co Company) {
		// One company can have several tickers, one for each class of share.
		if !slices.ContainsFunc(found, func(c Company) bool { return c.CIK == co.CIK }) {
			found = append(found, co)
		}
	}

	certain := false // written as $TSLA, or with nothing else
	for _, w := range typed {
		w = strings.TrimFunc(w, func(r rune) bool { return r != '$' && !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		w = strings.TrimSuffix(strings.TrimSuffix(w, "'s"), "’s")
		clear := strings.HasPrefix(w, "$") || len(typed) == 1
		capitals := hasLower && len(w) > 1 && w == strings.ToUpper(w)
		if !clear && (!capitals || ordinary[strings.ToLower(w)]) {
			continue
		}
		if ticker, ok := CleanTicker(w); ok {
			if i := slices.IndexFunc(list, func(c Company) bool { return c.Ticker == ticker }); i >= 0 {
				if clear && !certain {
					certain, found = true, nil
				}
				if clear || !certain {
					add(list[i])
				}
			}
		}
	}
	if certain {
		return found, true
	}
	tickers := found
	found = nil

	asked := nameWords(question)
	noCapitals := !slices.ContainsFunc(asked[min(1, len(asked)):], func(w nameWord) bool { return w.capital })
	byFirst := map[string][]int{}
	names := make([][]nameWord, len(list))
	for i, co := range list {
		names[i] = shortName(co.Name)
		if len(names[i]) > 0 {
			byFirst[names[i][0].text] = append(byFirst[names[i][0].text], i)
		}
	}
	for at := 0; at < len(asked); {
		longest := 0
		var matches []int
		for _, form := range asked[at].forms() {
			for _, i := range byFirst[form] {
				n := len(names[i])
				if n < longest || !startsWith(asked[at:], names[i]) {
					continue
				}
				if n == 1 && (ordinary[form] || !asked[at].capital && (everyday[form] || !noCapitals || i >= bigEnough)) {
					continue
				}
				if n > longest {
					longest, matches = n, nil
				}
				matches = append(matches, i)
			}
			if ticker := nicknames[form]; ticker != "" && longest <= 1 {
				if i := slices.IndexFunc(list, func(c Company) bool { return c.Ticker == ticker }); i >= 0 {
					longest, matches = 1, []int{i}
				}
			}
		}
		for _, i := range matches {
			add(list[i])
		}
		at += max(longest, 1)
	}
	// Capitals can be a ticker or an abbreviation. A name that agrees settles it;
	// one that doesn't means asking.
	named := found
	found = nil
	for _, co := range tickers {
		if slices.ContainsFunc(named, func(c Company) bool { return c.CIK == co.CIK }) {
			add(co)
		}
	}
	if len(found) == 0 {
		found = append(tickers, named...)
	}
	if len(found) > 0 {
		return found, true
	}

	// "JPMorgan" for JPMorgan Chase: only the first word of a longer name.
	for _, w := range asked {
		for _, form := range w.forms() {
			if w.capital && len(form) >= 4 && !ordinary[form] {
				for _, i := range byFirst[form] {
					add(list[i])
				}
			}
		}
	}
	return found, len(found) == 1
}

type nameWord struct {
	text    string // in small letters
	owner   string // without a final 's, if there was one
	capital bool
}

// forms are the ways to read a word: "McDonald's" is a name, "Tesla's" isn't.
func (w nameWord) forms() []string {
	if w.owner == "" {
		return []string{w.text}
	}
	return []string{w.text, w.owner}
}

func nameWords(s string) []nameWord {
	var out []nameWord
	s = strings.ReplaceAll(s, "’", "'")
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return r != '\'' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		low := strings.ToLower(w)
		n := nameWord{text: strings.ReplaceAll(low, "'", ""), capital: unicode.IsUpper([]rune(w)[0])}
		if owner, ok := strings.CutSuffix(low, "'s"); ok {
			n.owner = strings.ReplaceAll(owner, "'", "")
		}
		if n.text != "" {
			out = append(out, n)
		}
	}
	return out
}

func shortName(name string) []nameWord {
	w := nameWords(name)
	if len(w) > 1 && w[0].text == "the" {
		w = w[1:]
	}
	for len(w) > 1 && endings[w[len(w)-1].text] {
		w = w[:len(w)-1]
	}
	return w
}

func startsWith(asked, name []nameWord) bool {
	if len(asked) < len(name) {
		return false
	}
	for i, n := range name {
		if !slices.Contains(asked[i].forms(), n.text) {
			return false
		}
	}
	return true
}

// Index finds companies in the SEC's list.
type Index struct{}

// NewIndex prepares a list, which has the largest companies first.
func NewIndex(list []Company) *Index { return &Index{} }
