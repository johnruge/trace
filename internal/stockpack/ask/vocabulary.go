package ask

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/stockpack/topics"
)

// figureWords is how people name each figure. The first is used in suggestions.
// Words with an s at the end work without being listed.
var figureWords = []struct {
	id  string
	say []string
}{
	{"revenue", []string{"revenue", "net revenue", "net sales", "sales", "turnover", "top line", "rev"}},
	{"net_income", []string{"net income", "net profit", "net loss", "net earnings", "profit", "loss", "profitable", "profitability", "bottom line"}},
	{"eps", []string{"eps", "earnings per share", "loss per share", "diluted eps", "diluted earnings per share"}},
	{"operating_income", []string{"operating income", "operating profit", "operating loss", "income from operations"}},
	{"gross_profit", []string{"gross profit"}},
	{"rnd", []string{"r&d", "rnd", "r and d", "research and development", "research development"}},
	{"operating_cash", []string{"operating cash flow", "operating cash", "cash from operations", "cash flow from operations", "net cash provided by operating activities",
		"cash provided by operating activities"}},
	{"capex", []string{"capex", "capital expenditure", "capital spending"}},
	{"cash", []string{"cash", "cash and cash equivalents", "cash and equivalents", "cash on hand", "cash position", "cash balance"}},
	{"assets", []string{"total assets", "assets"}},
	{"liabilities", []string{"total liabilities", "liabilities"}},
	{"equity", []string{"shareholders equity", "stockholders equity", "shareholder equity", "stockholder equity", "book value", "equity"}},
	{"inventory", []string{"inventory"}},
	{"shares", []string{"shares outstanding", "share count", "number of shares"}},
}

// onlyWords contain a figure's or topic's name but mean something else.
var onlyWords = []string{
	"current assets", "current liabilities", "other assets", "other liabilities", "book value per share", "revenue per share", "sales per share",
	"cash per share", "return on equity", "return on assets", "cost of equity", "credit loss", "loan loss", "job loss", "loss contingency",
	"sales of shares", "sale of shares", "sales and marketing", "stock based compensation", "share based compensation", "market share",
	"default search", "default browser",
	"same store sales", "comparable sales", "comparable store sales", "sales force", "sales tax", "asset sale", "sale of assets",
	"restricted cash", "cash tender offer", "cash bonus", "recurring revenue", "remaining performance obligation",
	"intangible assets", "net assets", "deferred tax assets", "tax assets", "lease liabilities", "tax liabilities", "contingent liabilities",
	"private equity", "equity method", "equity award", "trial results", "clinical results", "test results", "drilling results",
	"going concern", "contract manufacturer", "contract manufacturing",
}

// For these topics the section is long and covers many things, so the phrase that
// led there ("gross margin") is also worth searching for. Naming the section isn't.
var (
	longSections = map[string]bool{"discussion": true, "accounting": true, "business": true, "controls": true, "market-risk": true}
	sectionNames = map[string]bool{"md&a": true, "management discussion": true, "management's discussion": true,
		"what does it do": true, "business model": true, "business overview": true, "accounting policy": true, "accounting policies": true}
)

// filler carries no meaning for a search.
var filler = wordSet(`retrieve query fiscal may next a an the has have had is are was were be been being did do does doing done can
	could would will should shall you i me my we us it its he she his her they their them this that these those there here what
	whats which who whos whom whose when where why how much many of in on at to for from by with about and or as than then
	between into over during any some all every each anything something everything show give get got find fetch list look looking
	tell summarize summary overview explain describe details regarding concerning within search lookup see pull return need want know learn please pls plz thanks thank hi hey hello say says said saying mention
	mentions mentioned discuss discussed discussing disclose disclosed disclosure disclosures report reported reporting reports announce announced
	announcing filing filings filed file files document documents sec edgar company companys companies firm stock stocks news
	happen happened happening happens make made makes just also so if not no yes new changed change changes changing compare
	compared comparison vs versus section item items form forms information info number numbers figure figures value values
	ticker tickers symbol metric period periods nasdaq nyse topic topics latest newest recent recently most last current currently now up down caused cause reason
	reasons come comes go goes going went user question questions total overall quarter quarters year years month months week weeks
	day days amount biggest main major share shares ever yet still already since after before until ago tomorrow upcoming today per`)

// figureFiller adds nothing when a figure was asked for: "how much does it spend on R&D".
var figureFiller = wordSet(`expense expenses cost costs level hold holds held money consolidated statement operations higher lower more less better worse grow grew growth increase increased decrease decreased`)

// moneyMoves add nothing either, except for cash: what was spent isn't what is held.
var moneyMoves = wordSet(`spend spends spent spending earn earns earned earning generate generated lose loses lost losing`)

// topicFiller are words that say what the topic already says: a dividend is always
// declared, and a filing may use another word for it.
var topicFiller = map[string]map[string]bool{
	"leadership": wordSet(`left leave leaves leaving join joined joins joining hire hired hires hiring name named replace replaced replaces replacing people person anyone someone who's fire`),
	"board":      wordSet(`left leave leaving join joined joins joining elect elected add added new named people person anyone someone`),
	"dividend":   wordSet(`declare declared declares declaring pay pays paid paying raise raised raising increase increased increasing size`),
	"buyback":    wordSet(`authorize authorized authorizes authorizing approve approved buy buying program plan programme`),
	"borrowing":  wordSet(`issue issued issues issuing sell sold selling raise raised raising take took taken taking`),
	"vote":       wordSet(`vote voted votes voting shareholders stockholders outcome result results`),
	"guidance":   wordSet(`give gave given gives giving issue issued expect expects expected expecting forecast forecasts forecasting project projecting provide provided`),
	"earnings":   wordSet(`earn earned earns do doing done perform performed performing versus expect expects expected`),
}

var priceWords = wordSet(`price prices priced quote valuation worth`)

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

type kind int

const (
	aTopic kind = iota
	aFigure
	justWords
)

// phrase is one way to say something.
type phrase struct {
	words  []string
	prefix bool // the last word may go on: resign, resigned, resigning
	kind   kind
	id     string
	say    string
}

// phrases by their first word, the longest first, so that "free cash flow" is
// tried before "cash". Single beginnings of words are kept apart.
var phrases, beginnings = buildPhrases()

func buildPhrases() (byFirst map[string][]phrase, starts []phrase) {
	byFirst = map[string][]phrase{}
	add := func(kind kind, id, say string) {
		p := phrase{kind: kind, id: id, say: say}
		for _, w := range tokens([]byte(strings.ToLower(say))) {
			p.words = append(p.words, w.forms()[0])
		}
		p.prefix = strings.HasSuffix(say, "*")
		if p.prefix && len(p.words) == 1 {
			starts = append(starts, p)
			return
		}
		byFirst[p.words[0]] = append(byFirst[p.words[0]], p)
	}
	for _, t := range topics.All {
		for _, say := range t.Say {
			add(aTopic, t.ID, say)
		}
	}
	for _, f := range figureWords {
		for _, say := range f.say {
			add(aFigure, f.id, say)
		}
	}
	for _, say := range onlyWords {
		add(justWords, "", say)
	}
	for _, list := range byFirst {
		slices.SortStableFunc(list, func(a, b phrase) int { return len(b.words) - len(a.words) })
	}
	return byFirst, starts
}

func figurePhrase(id string) string {
	for _, f := range figureWords {
		if f.id == id {
			return f.say[0]
		}
	}
	return ""
}

// mention is a topic or a figure that a question names.
type mention struct {
	kind   kind
	id     string
	typed  string
	listed bool // "and" or a comma stands between it and the one before
}

// other reports whether it isn't about a figure. Earnings are four of them.
func (m mention) other() bool { return m.kind != aFigure && m.id != "earnings" }

// readMeaning finds the topic and the figures. The first topic counts; any other
// becomes a word to search for.
func (q *Question) readMeaning(t *text) (said []mention) {
	words := tokens(t.low)
	last := 0 // where the mention before ended
	for i := 0; i < len(words); {
		p, n := phraseAt(t.low, words[i:])
		if n == 0 {
			i++
			continue
		}
		start, end := words[i].start, words[i+n-1].end
		if p.kind == aTopic {
			q.results = q.results || p.id == "earnings"
			q.Outlook = q.Outlook || p.id == "guidance"
		}
		typed := strings.Join(strings.FieldsFunc(string(t.low[start:end]), isGap), " ")
		said = append(said, mention{p.kind, p.id, typed, inList(string(t.low[last:start]))})
		last = end
		switch {
		case p.kind == aFigure:
			q.figure(p.id)
			switch p.say {
			case "profit", "profitable", "profitability":
				q.note("Profit was read as net income.")
			case "loss":
				q.note("Loss was read as net income, which is below zero for a loss.")
			}
		case p.kind == aTopic && (p.id == "earnings" && q.Topic == "guidance" || p.id == "guidance" && q.Topic == "earnings"):
			// Read decides below what both together mean.
		case p.kind == aTopic && (p.id == "board" && q.Topic == "leadership" || p.id == "leadership" && q.Topic == "board"):
			q.Topic = "leadership" // "who resigned from the board": both are in the same section
		case p.kind == aTopic && (q.Topic == "" || q.Topic == p.id):
			q.Topic = p.id
			q.earnings = q.earnings || p.words[0] == "earnings"
			if longSections[p.id] && !sectionNames[p.say] {
				q.word(typed)
			}
		default:
			q.word(typed)
		}
		t.cut(start, end)
		i += n
	}
	return said
}

// inList reports whether the words between two mentions only join them.
func inList(between string) bool {
	joined := strings.ContainsAny(between, ",&")
	for _, w := range tokens([]byte(between)) {
		switch {
		case w.text == "and", w.text == "plus":
			joined = true
		case !filler[w.plain()] && !figureFiller[w.text]:
			return false
		}
	}
	return joined
}

// split takes one topic out of a list with figures, such as "cash and debt". Trace
// has no figure for debt, and searching for both as words would lose the cash. It
// returns the question about that topic, and leaves the one about the figures. Any
// word that isn't in the list may be about a part of the company, as in "cloud
// revenue and debt", so then it does nothing.
func (q *Question) split(said []mention) *Question {
	topic, figures := "", false
	var words []string
	for i, m := range said {
		switch {
		case m.kind == justWords || m.id == "guidance" || i > 0 && !m.listed && m.other() != said[i-1].other():
			return nil
		case !m.other():
			figures = true
		case topic != "" && topic != m.id:
			return nil
		default:
			topic = m.id
			if longSections[m.id] && !sectionNames[m.typed] {
				words = append(words, m.typed)
			}
		}
	}
	if !figures || topic == "" || q.Why || q.Outlook || q.Item != "" || q.Form == "8-K" {
		return nil
	}
	for _, w := range q.Words {
		if !slices.ContainsFunc(said, func(m mention) bool { return m.typed == w }) {
			return nil
		}
	}
	also := &Question{Topic: topic, Form: q.Form, Words: append([]string{}, words...)}
	q.Topic, q.Words = "", []string{}
	switch {
	case !q.results:
	case q.Figure == "":
		q.Topic = "earnings"
	default:
		for _, id := range Results {
			q.figure(id)
		}
	}
	return also
}

// phraseAt finds the longest phrase that words begin with, and how many words it has.
func phraseAt(low []byte, words []token) (phrase, int) {
	for _, form := range words[0].forms() {
		for _, p := range phrases[form] {
			if len(p.words) <= len(words) && p.matches(low, words) {
				return p, len(p.words)
			}
		}
	}
	for _, p := range beginnings {
		if strings.HasPrefix(words[0].text, p.words[0]) {
			return p, 1
		}
	}
	return phrase{}, 0
}

func (p phrase) matches(low []byte, words []token) bool {
	for i, want := range p.words {
		// Nothing but spaces, dashes and & may stand between: "board, director" is two things.
		if i > 0 && strings.ContainsFunc(string(low[words[i-1].end:words[i].start]), func(r rune) bool { return !isGap(r) && r != '&' }) {
			return false
		}
		if i == len(p.words)-1 && p.prefix && strings.HasPrefix(words[i].text, want) {
			continue
		}
		// In a longer phrase, "risk factor" is as clear as "risk factors".
		if !slices.Contains(words[i].forms(), want) && (i == 0 || words[i].plain()+"s" != want) {
			return false
		}
	}
	return true
}

func isGap(r rune) bool { return r == ' ' || r == '-' || r == '_' }

// dropFiller cuts the words that carry no meaning. every is "year" or "quarter"
// for "annual revenue" and "quarterly revenue".
func (q *Question) dropFiller(t *text) (every string) {
	for _, w := range tokens(t.low) {
		drop := filler[w.plain()] || topicFiller[q.Topic][w.text] || q.Figure != "" && figureFiller[w.text] || q.Figure != "" && q.Figure != "cash" && moneyMoves[w.text]
		if q.Figure != "" {
			switch w.text {
			case "annual", "annually", "yearly":
				every, drop = "year", true
			case "quarterly":
				every, drop = "quarter", true
			}
		}
		if drop {
			t.cut(w.start, w.end)
		}
	}
	return every
}

type token struct {
	text       string
	start, end int
}

// tokens splits a text into words. & and ' stay inside a word, as in R&D and what's.
func tokens(low []byte) (out []token) {
	inside := func(r rune) bool { return r == '&' || r == '\'' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	for start := 0; start < len(low); {
		end := start
		for end < len(low) {
			r, size := utf8.DecodeRune(low[end:])
			if !inside(r) {
				break
			}
			end += size
		}
		if end == start {
			_, size := utf8.DecodeRune(low[start:])
			start += size
			continue
		}
		if word := strings.Trim(string(low[start:end]), "&'"); word != "" {
			out = append(out, token{word, start, end})
		}
		start = end
	}
	return out
}

func (w token) plain() string { return strings.ReplaceAll(w.text, "'", "") }

// forms are the word itself, and without an s at the end. "Product" in a list
// also finds "products", but not the other way round.
func (w token) forms() []string {
	word := w.plain()
	switch {
	case len(word) < 4:
	case strings.HasSuffix(word, "ies"):
		return []string{word, word[:len(word)-3] + "y"}
	case strings.HasSuffix(word, "sses"), strings.HasSuffix(word, "ches"), strings.HasSuffix(word, "xes"):
		return []string{word, word[:len(word)-2]}
	case strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss"):
		return []string{word, word[:len(word)-1]}
	}
	return []string{word}
}
