package sec

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The SEC's list has the largest companies first. The further down a company is,
// the more likely that its name or ticker in a question is just a word.
const (
	familiar  = 500
	bigEnough = 1500
)

// Words that are also tickers or company names, but rarely mean the company.
// "$AI" still finds the ticker.
var ordinary = wordSet(`a i ai all an and api ar are as at be best big by can ceo cfo coo cto did do does doj down drop eps epa
	etf eu ev fall fda fed fell for from ftc fy gdp go good had has have hello how hr in ip ipo irs is it its last low march may
	me more move much new news next now of on one or out pc pe price q1 q2 q3 q4 rise rose sec share shares since so stock that
	the this to today tv uk up us usa usd vr was week what when where which who why will with year yesterday you your
	jan feb mar apr jun jul aug sep sept oct nov dec
	aov arpu arr aum bps cagr capex cogs cpi dau dei dtc ebit ebitda esg fcf fx gaap ir jv kpi loi m&a mau mrr nda nim oem
	opex pr r&d roa roe roi roic saas sg&a ttm yoy qoq ytd`)

// Company names that are also everyday words. They count only with a capital.
var everyday = wordSet(`affirm alight ally amplify array ball bill block booking carrier chase chewy clear coherent compass crane
	crown discover element enact energy everest exponent flex fox frontier gap gates global grab graham guardian guess hub
	insight installed integer key legacy liberty life lucid match nice oscar pool progressive range reliance root snap square
	stride sun target toast unity upstart vertex waters zoom
	blend bullish carnival chime circle confluent core dominion elastic equitable essential exact expand figure freedom genius
	globe granite harmony inspire kite legend lemonade monday nomad nova opera paramount planet post prosperity rocket sharp
	shell sonic sphere stem sterling strategy summit tapestry titan twist victory viking viper vulcan workday zebra`)

// Tickers that are also words. Someone typing in small letters means the word.
var wordTickers = wordSet(`ace act ago aim air ally any app arm ask bad ball bar bark base beam best big bill bit blue bold box
	bros bug bull cake camp car care cars cart cash cat chat city coin cold core cost crew cure dash data deck dog door dot dow
	ear eat edge edit elf ever exp fan farm fast fat fig fire fit five fix flag flex flow fold food foot form four free fuel full
	fun gain game gene glad gold golf good grab gut hall hand has hear heat hey high hit hog home hood hope host hot hut idea
	inn iron jack job joy key kids kind king lab lake lamb land laws lead learn life line link live loan long loop loud love low
	luck main man mark mass max meal met mind mode moon most must name near net nice oil old only open oral oval over pack park
	part pass path pay peak peg pen pet pick plan play plus pool port post power pro pump race rail ram rare real rely rent ride
	ring rock role root safe same save sea seat see self sell ship shop site sky slab slow snow son spin spot star stay stem
	step stop sum sun sure swim tap tax team tech ten term test tile time tip toy trip true two type unit use very wall war
	warm wash wave way well win wind wing wire wolf wood work yard zip`)

// First words that many company names share, or that are common in questions.
// One alone never settles which company was meant.
var sharedStarts = wordSet(`advanced alpha american applied arch atlantic bank battery best black blue capital central charter
	chart city clean clear climate columbia community consolidated consumer core credit data delta digital discovery diamond
	dollar eagle eastern electronic energy enterprise equity federal fidelity fifth financial first flow fortune free general
	global golden gold government great green growth health healthcare home independent industrial innovative intelligent
	interactive international investors iron lake liberty life live marine market medical merchants mid mobile motor national
	natural north northern northwest nuclear ocean oil open option pacific paid palo park peoples pinnacle planet power
	premier prime principal public pure quantum quest rapid real regional regions reliance republic research resources royal
	silver smart social solar solid south southern southwest space spirit standard state steel stock strategic summit super
	supply sustainable tactical technology texas trade trans travel tri union united universal value vision vital waste water
	west western wheels white world`)

// Endings that people leave out of a company's name.
var endings = wordSet(`inc incorporated corp corporation co company cos ltd limited plc llc lp sa nv ag se ab asa holdings holding
	group trust com the de new adr ads class a b`)

// Endings that are part of the name when they come right after it.
var legalEndings = wordSet(`inc incorporated corp corporation co company ltd limited plc llc`)

// What people call companies whose official name is different.
var nicknames = map[string]string{
	"google": "GOOGL", "facebook": "META", "meta": "META", "disney": "DIS", "tsmc": "TSM", "coke": "KO", "lilly": "LLY",
	"ford": "F", "jp morgan": "JPM", "bofa": "BAC", "p&g": "PG", "j&j": "JNJ", "amex": "AXP", "pepsi": "PEP", "square": "XYZ",
	"microstrategy": "MSTR", "citi": "C", "citibank": "C", "exxonmobil": "XOM", "exxon mobil": "XOM", "exxon": "XOM", "raytheon": "RTX", "att": "T",
	"ge aerospace": "GE", "t rowe": "TROW", "t rowe price": "TROW", "u s bancorp": "USB",
}

// Brands are not the whole company, so the brand is worth searching for too.
var brands = map[string]string{
	"youtube": "GOOGL", "waymo": "GOOGL", "instagram": "META", "whatsapp": "META", "aws": "AMZN", "linkedin": "MSFT",
}

// The SEC adds a state or country to some names: "FORD MOTOR CO /DE/".
var placeEnding = regexp.MustCompile(`[/\\] ?\w{0,5}[/\\]?$`)

var comparing = wordSet(`compare compared comparison versus vs`)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// Match is a company named in a text, and the bytes that name it.
type Match struct {
	Company
	Start, End int
	Brand      bool // named by one of its brands, such as YouTube
}

// Index finds companies in the SEC's list. It never changes once built, so any
// number of people can use it at the same time.
type Index struct {
	list     []Company
	byTicker map[string]int
	byCIK    map[int64]int
	byFirst  map[string][]name // by the first word of the name
	starts   []name            // first words worth checking for typing mistakes
}

type name struct {
	words []string
	rank  int // place in the list
	brand bool
}

// NewIndex prepares a list, which has the largest companies first.
func NewIndex(list []Company) *Index {
	ix := &Index{
		list: list, byTicker: make(map[string]int, len(list)), byCIK: make(map[int64]int, len(list)),
		byFirst: make(map[string][]name, len(list)),
	}
	add := func(n name) {
		if len(n.words) == 0 {
			return
		}
		first := n.words[0]
		ix.byFirst[first] = append(ix.byFirst[first], n)
		if n.rank < familiar && len(first) >= 5 && !sharedStarts[first] {
			ix.starts = append(ix.starts, n)
		}
	}
	for i, co := range list {
		if _, ok := ix.byTicker[co.Ticker]; !ok {
			ix.byTicker[co.Ticker] = i
		}
		// A company has one ticker for each class of share. The first is the main one.
		if _, ok := ix.byCIK[co.CIK]; !ok {
			ix.byCIK[co.CIK] = i
			add(name{words: shortName(co.Name), rank: i})
		}
	}
	for _, more := range []struct {
		names map[string]string
		brand bool
	}{{nicknames, false}, {brands, true}} {
		for text, ticker := range more.names {
			if i, ok := ix.byTicker[ticker]; ok {
				add(name{words: texts(nameWords(text)), rank: i, brand: more.brand})
			}
		}
	}
	// The maps above come out in any order. Sorting keeps answers the same every time.
	slices.SortFunc(ix.starts, func(a, b name) int {
		return cmp.Or(a.rank-b.rank, strings.Compare(a.words[0], b.words[0]))
	})
	return ix
}

func (ix *Index) Ticker(ticker string) (Company, bool) {
	ticker, ok := CleanTicker(ticker)
	if !ok {
		return Company{}, false
	}
	i, ok := ix.byTicker[ticker]
	if !ok {
		return Company{}, false
	}
	return ix.list[i], true
}

// Company finds a company by the SEC's number for it.
func (ix *Index) Company(cik int64) (Company, bool) {
	i, ok := ix.byCIK[cik]
	if !ok {
		return Company{}, false
	}
	return ix.list[i], true
}

// Strong finds companies that are clearly named: $TSLA, a full name or nickname,
// or a ticker in capitals among small letters. More than one may be found, and
// the same one more than once.
func (ix *Index) Strong(q string) []Match {
	words := nameWords(q)
	var dollars []Match
	for i, w := range words {
		if w.start > 0 && q[w.start-1] == '$' {
			if m, ok := ix.tickerAt(q, words, i); ok {
				m.Start--
				dollars = append(dollars, m)
			}
		}
	}
	if len(dollars) > 0 {
		return dollars
	}

	// Capitals say nothing about a word in a title, or at the start of a sentence.
	capitals, capitalNames := 0, 0
	for i, w := range words {
		if w.capital {
			capitals++
			if i > 0 && !w.allCaps {
				capitalNames++
			}
		}
	}
	title := len(words) >= 3 && capitals*3 >= len(words)*2
	compared := slices.ContainsFunc(words, func(w nameWord) bool { return comparing[w.text] })

	var named, maybe []Match
	for i := 0; i < len(words); {
		w := words[i]
		found, n := ix.nameAt(q, words, i, capitalNames == 0)
		// "GE HealthCare" isn't GE, and "Apple Hospitality" isn't Apple.
		if _, ticker := ix.tickerAt(q, words, i); n == 1 || n == 0 && ticker && w.allCaps {
			if longer, k := ix.startAt(q, words, i, capitalNames == 0); k > 1 {
				found, n = longer, k
			}
		}
		// A small company's name without its capitals is often only words, such as
		// "supply chain". Those count if there is nothing better.
		doubtful := n == 1 && everyday[w.text] && (title || i == 0) ||
			n > 0 && !compared && (title || !w.capital) && ix.byCIK[found[0].CIK] >= bigEnough
		if n == 0 && len(w.text) > 5 && strings.HasSuffix(w.text, "s") { // "nvidias revenue"
			w.owner = strings.TrimSuffix(w.text, "s")
			found, _ = ix.nameAt(q, []nameWord{w}, 0, false)
			doubtful = true
		}
		if doubtful {
			maybe = append(maybe, found...)
		} else {
			named = append(named, found...)
		}
		i += max(n, 1)
	}

	names := slices.Concat(named, maybe)
	var tickers []Match
	if strings.IndexFunc(q, unicode.IsLower) >= 0 {
		for i, w := range words {
			if !w.allCaps || len(w.text) < 2 || ordinary[w.text] || wordTickers[w.text] && len(named) > 0 {
				continue
			}
			m, ok := ix.tickerAt(q, words, i)
			// "FORD" is Ford Motor, not the small company with that ticker. A longer
			// name settles it too: "GE" is part of "GE Vernova".
			if ok && !slices.ContainsFunc(names, func(n Match) bool {
				return n.Start <= m.Start && m.End <= n.End && (n.End-n.Start > len(w.text)+2 || ix.byCIK[n.CIK] < ix.byCIK[m.CIK])
			}) {
				tickers = append(tickers, m)
			}
		}
	}
	// Capitals can be a ticker or an abbreviation. A name that agrees settles it:
	// in "Tesla (TSLA) FSD", FSD isn't another company.
	agrees := func(m Match) bool {
		return slices.ContainsFunc(named, func(n Match) bool { return n.CIK == m.CIK })
	}
	if slices.ContainsFunc(tickers, agrees) {
		tickers = slices.DeleteFunc(tickers, func(m Match) bool { return !agrees(m) })
	}
	if found := append(tickers, named...); len(found) > 0 {
		slices.SortStableFunc(found, func(a, b Match) int { return a.Start - b.Start })
		return found
	}
	return maybe
}

// Weak finds companies by a ticker in small letters, or by the first word of
// their name. Give it only the words that nothing else explained, with the others
// blanked out: in "capital expenditures", capital isn't Capital One.
func (ix *Index) Weak(left string) []Match {
	words := nameWords(left)
	if found := ix.weakTickers(left, words, bigEnough); len(found) > 0 {
		return found
	}
	var sure, unsure []Match
	for i := 0; i < len(words); {
		found, n := ix.startAt(left, words, i, false)
		if n == 1 && sharedStarts[words[i].text] {
			unsure = append(unsure, found...)
		} else {
			sure = append(sure, found...)
		}
		i += max(n, 1)
	}
	if len(sure) > 0 {
		return sure
	}
	if several(unsure) {
		return unsure // worth asking which one
	}
	return ix.weakTickers(left, words, len(ix.list))
}

func (ix *Index) weakTickers(left string, words []nameWord, worst int) (found []Match) {
	for i, w := range words {
		m, ok := ix.tickerAt(left, words, i)
		if !ok || ordinary[w.text] || wordTickers[w.text] || everyday[w.text] && !w.allCaps {
			continue
		}
		// One letter is a ticker in "F revenue", but not in "vitamin C" or "T. Boone".
		if len(w.text) == 1 && (!w.allCaps || i > 0 || strings.HasPrefix(left[w.end:], ".")) {
			continue
		}
		if longer, k := ix.startAt(left, words, i, true); k > 1 { // "ge healthcare"
			found = append(found, longer...)
			continue
		}
		if rank := ix.byTicker[m.Ticker]; rank < bigEnough || w.allCaps && rank < worst {
			found = append(found, m)
		}
	}
	return found
}

// Guess finds companies that may have been meant. Offer them, but never search on
// them: a word in capitals that is also a ticker, a name that is also a word, or a
// name with one typing mistake. left is q with the explained words blanked out.
func (ix *Index) Guess(q, left string) (found []Match) {
	words := nameWords(q)
	hasLower := strings.IndexFunc(q, unicode.IsLower) >= 0
	for i, w := range words {
		if m, ok := ix.tickerAt(q, words, i); ok && w.allCaps && w.text != "a" && w.text != "i" && (hasLower || !ordinary[w.text]) {
			found = append(found, m)
		}
	}
	words = nameWords(left)
	for i, w := range words {
		if ordinary[w.text] {
			continue
		}
		if m, n := ix.startAt(left, words, i, false); n > 0 && !several(m) {
			found = append(found, m...)
		}
		for _, n := range ix.byFirst[w.text] {
			if len(n.words) == 1 && n.rank < bigEnough {
				found = append(found, ix.match(left, words, i, 1, n))
			}
		}
		if len(w.text) < 5 {
			continue
		}
		for _, n := range ix.starts {
			if OneMistake(w.text, n.words[0]) {
				found = append(found, ix.match(left, words, i, 1, n))
			}
		}
	}
	return found
}

func several(found []Match) bool {
	return slices.ContainsFunc(found, func(m Match) bool { return m.CIK != found[0].CIK })
}

// tickerAt reads the ticker at word i, including one with a part after a dot or
// a dash, such as BRK.B, however the two are joined.
func (ix *Index) tickerAt(q string, words []nameWord, i int) (Match, bool) {
	w := words[i]
	before, after := byte(' '), byte(' ')
	if w.start > 0 {
		before = q[w.start-1]
	}
	if w.end < len(q) {
		after = q[w.end]
	}
	if i+1 < len(words) && strings.IndexByte(".-/ ", after) >= 0 && words[i+1].start == w.end+1 {
		next := words[i+1]
		if at, ok := ix.byTicker[strings.ToUpper(w.text+"-"+next.bare())]; ok {
			return Match{Company: ix.list[at], Start: w.start, End: next.end}, true
		}
	}
	// Part of something longer, such as 8-K or R&D.
	if before == '-' || before == '&' || after == '&' || after == '-' && len(w.text) < 3 {
		return Match{}, false
	}
	at, ok := ix.byTicker[strings.ToUpper(w.bare())]
	if !ok {
		return Match{}, false
	}
	return Match{Company: ix.list[at], Start: w.start, End: w.end}, true
}

// nameAt finds the longest full name starting at word i, and how many words it has.
func (ix *Index) nameAt(q string, words []nameWord, i int, noCapitals bool) (found []Match, longest int) {
	w := words[i]
	var best []name
	for _, form := range w.forms() {
		for _, n := range ix.byFirst[form] {
			if len(n.words) < longest || shared(words[i:], n.words) < len(n.words) {
				continue
			}
			if len(n.words) == 1 {
				if len(form) == 1 || ordinary[form] {
					continue
				}
				if !w.capital && (everyday[form] || n.rank >= bigEnough || n.rank >= familiar && !noCapitals) {
					continue
				}
			} else if !w.capital && n.rank >= bigEnough && !noCapitals {
				continue
			}
			if len(n.words) > longest {
				longest, best = len(n.words), nil
			}
			best = append(best, n)
		}
	}
	return ix.matches(q, words, i, longest, best), longest
}

// startAt finds names that start with the words at i: "JPMorgan" for JPMorgan
// Chase. Those with the most words in common win, so "Capital One" isn't
// Capital Southwest. In small letters, one word must be of a large company, and so
// must more than one unless anySize is set.
func (ix *Index) startAt(q string, words []nameWord, i int, anySize bool) (found []Match, most int) {
	w := words[i]
	var best []name
	for _, form := range w.forms() {
		if ordinary[form] {
			continue
		}
		for _, n := range ix.byFirst[form] {
			if len(n.words) < 2 {
				continue
			}
			k := shared(words[i:], n.words)
			if k == 0 || !w.capital && n.rank >= familiar && !(anySize && k > 1) {
				continue
			}
			// Short words need the next one too: "T-Mobile", "Six Flags".
			if len(form) < 4 && (k < 2 || len(n.words[1]) < 2) {
				continue
			}
			if k > most {
				most, best = k, nil
			}
			if k == most {
				best = append(best, n)
			}
		}
	}
	return ix.matches(q, words, i, most, best), most
}

func (ix *Index) matches(q string, words []nameWord, i, n int, names []name) (found []Match) {
	// A household name beats tiny companies with the same one.
	if slices.ContainsFunc(names, func(n name) bool { return n.rank < familiar }) {
		names = slices.DeleteFunc(names, func(n name) bool { return n.rank >= bigEnough })
	}
	for _, name := range names {
		found = append(found, ix.match(q, words, i, n, name))
	}
	return found
}

func (ix *Index) match(q string, words []nameWord, i, n int, from name) Match {
	last := i + n - 1
	official := texts(nameWords(ix.list[from.rank].Name))
	// Take in "Inc." too, or "Holdings" if it is in the name, so that it isn't searched for.
	for last+1 < len(words) && (legalEndings[words[last+1].text] || last+1-i < len(official) && official[last+1-i] == words[last+1].text) &&
		strings.Trim(q[words[last].end:words[last+1].start], " ,.") == "" {
		last++
	}
	return Match{Company: ix.list[from.rank], Start: words[i].start, End: words[last].end, Brand: from.brand}
}

// shared counts how many words the two have in common from the start.
func shared(asked []nameWord, name []string) int {
	n := 0
	for n < len(asked) && n < len(name) && slices.Contains(asked[n].forms(), name[n]) {
		n++
	}
	return n
}

// OneMistake reports whether one letter was added, missed or changed, or two
// neighbours were swapped.
func OneMistake(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 || a == b {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) < len(b) {
		return a[i:] == b[i+1:]
	}
	return a[i+1:] == b[i+1:] || i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && a[i+2:] == b[i+2:]
}

type nameWord struct {
	text       string // in small letters, without apostrophes
	owner      string // without a final 's, if there was one
	capital    bool   // starts with one
	allCaps    bool
	start, end int // bytes in the text it came from
}

// forms are the ways to read a word: "McDonald's" is a name, "Tesla's" isn't.
func (w nameWord) forms() []string {
	if w.owner == "" {
		return []string{w.text}
	}
	return []string{w.text, w.owner}
}

func (w nameWord) bare() string {
	if w.owner != "" {
		return w.owner
	}
	return w.text
}

func nameWords(s string) (out []nameWord) {
	part := func(r rune) bool { return r == '\'' || r == '’' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for start := 0; start < len(s); {
		r, size := utf8.DecodeRuneInString(s[start:])
		if !part(r) {
			start += size
			continue
		}
		end := len(s)
		if n := strings.IndexFunc(s[start:], func(r rune) bool { return !part(r) }); n >= 0 {
			end = start + n
		}
		typed := strings.ReplaceAll(s[start:end], "’", "'")
		low := strings.ToLower(typed)
		w := nameWord{text: strings.ReplaceAll(low, "'", ""), start: start, end: end}
		if owner, ok := strings.CutSuffix(low, "'s"); ok {
			w.owner = strings.ReplaceAll(owner, "'", "")
			typed = typed[:len(typed)-2]
		}
		first, _ := utf8.DecodeRuneInString(strings.TrimLeft(typed, "'"))
		w.capital = unicode.IsUpper(first)
		w.allCaps = w.capital && typed == strings.ToUpper(typed)
		if w.text != "" {
			out = append(out, w)
		}
		start = end
	}
	return out
}

func texts(words []nameWord) (out []string) {
	for _, w := range words {
		out = append(out, w.text)
	}
	return out
}

func shortName(name string) []string {
	w := texts(nameWords(placeEnding.ReplaceAllString(name, "")))
	if len(w) > 1 && w[0] == "the" {
		w = w[1:]
	}
	for len(w) > 1 && endings[w[len(w)-1]] {
		w = w[:len(w)-1]
	}
	return w
}
