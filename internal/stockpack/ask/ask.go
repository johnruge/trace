// Package ask reads a question by rules: which company, what about, and when.
//
// Each step takes the words it understood out of the text, so that no later step
// can use them again. The order of the steps in Read is therefore the rule for
// which reading wins.
package ask

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/topics"
)

// Results are the figures that answer "what were the earnings?".
var Results = []string{"revenue", "operating_income", "net_income", "eps"}

const (
	maxBytes = 300
	maxWords = 12
)

// Question is what the rules made of someone's words. If Code is set, the
// question can't be searched and Message says why.
type Question struct {
	Company *sec.Company
	Topic   string   // an ID from the topics package
	Figure  string   // the first figure asked for, an ID from the figures package
	Figures []string // all of them. A question about earnings means the main four.
	Form    string   // 8-K, 10-Q or 10-K
	Item    string   // an 8-K section number
	Words   []string
	Period  *Period   // nil means the newest
	Why     bool      // asked why a price moved: show filings from around then
	Outlook bool      // asked what the company expects, with or without its results
	Also    *Question // a topic asked about beside the figures, as in "cash and debt"
	Notes   []string

	Code        string
	Message     string
	Suggestions []Suggestion

	earnings bool // the word itself was used, not only "results"
	results  bool // earnings or results were named, even after another topic
}

type Suggestion struct {
	Label string `json:"label"`
	Q     string `json:"q"`
}

// Given are filters sent separately. They win over what the question says.
type Given struct{ Company, Form, From, To string }

// Why a question can't be searched.
const (
	Empty           = "empty"
	TooLong         = "too_long"
	BadFilter       = "bad_filter"
	Advice          = "advice"
	UnsupportedForm = "unsupported_form"
	Price           = "price"
	Everyone        = "everyone"
	SeveralFound    = "several_companies"
	NoCompany       = "no_company"
	Future          = "future"
)

var messages = map[string]string{
	Empty:           "Type a company and what you want to know, such as: Tesla leadership change.",
	TooLong:         "That's too long. Please use 300 characters or fewer.",
	Advice:          "Trace can't say whether to buy, sell or hold, or where a price will go. It can show what the company told the SEC.",
	UnsupportedForm: "Trace only reads forms 8-K, 10-Q and 10-K, so it can't look that up.",
	Price:           "Trace has no share prices or market values, only what companies told the SEC.",
	Everyone:        "Trace searches one company at a time, so it can't look across all of them. Add a company, such as $TSLA.",
	SeveralFound:    "Trace looks into one company at a time. Which one's filings do you want?",
	NoCompany:       "Trace couldn't tell which company you mean. Add its ticker, such as $TSLA. Only companies on the SEC's list can be found, so private and many foreign ones can't.",
	Future:          "That date hasn't come yet, so there are no filings from then.",
}

const transcripts = "Transcripts of calls aren't in forms 8-K, 10-Q and 10-K, which are all Trace reads. Try the earnings announcement."

var (
	adviceRE = regexp.MustCompile(`\bshould (i|we|you) (\w+ )?(buy|sell|hold|short|invest|own|dump|trade)\b` +
		`|\b(good|bad|safe|better|best) (buy|investment)\b|\ba (buy|sell|hold)\b|\bworth (buying|investing)\b` +
		`|\b(buy|sell|hold),? or (buy|sell|hold)( now| it| the stock| stock| shares)*\W*($|\|)|\b(time|safe) to (buy|sell)\b|^\W*(buy|sell|short) \|` +
		`|\bprice target\b|\b(under|over)valued\b|\b(do|would) you recommend\b` +
		`|\bwill (\w+ )?(\| ?|it |they )?((the |its )?(stocks?|shares?|share price|stock price) )?((go (up|down)|crash|moon|rally)\b|(rise|fall|recover|double)( (by|to|in|next|again|today|tomorrow|this|after|before|soon|more|further)\b|\W*$))`)
	unsupportedRE = regexp.MustCompile(`\b(def ?14a|proxy statements?|form [345]|s-[134]|form s-?[134]|424b\d?|20-?f|40-?f|6-k|form 6k|13-?[dfg]|11-k|form sd` +
		`|insider (buy|sell|trad|transaction)\w*|nt 10-?[kq]|prospectus|transcripts?|earnings calls?)\b`)
	transcriptRE = regexp.MustCompile(`\b(transcripts?|earnings calls?)\b`)
	priceRE      = regexp.MustCompile(`\b((share|stock) ?prices?|price of (the )?(stock|share)|market (cap|capitali[sz]ation|value)|p/e( ratio)?|pe ratio|trading at|(stock|share|price) (chart|quote|history)|52.week (high|low)|how much (is|are) (\S+ ){1,2}(stocks?|shares?))\b|\bprice of \||\bpe\W*$`)
	everyoneRE   = regexp.MustCompile(`\b(which|what|all|any|every|list) (public )?(company|companies|stocks|firms)\b|\bcompanies (that|with|which)\b|\b(biggest|largest|top)( \d+)? (companies|stocks|firms)\b`)

	cutRE = regexp.MustCompile(`\|+`)

	whyRE   = regexp.MustCompile(`\b(why|what (caused|made|drove|happened)|how come|reasons?)\b`)
	moveRE  = regexp.MustCompile(`\b(fall(ing)?|fell|drop(ped|ping)?|down|up|ris(e|ing)|rose|jump(ed|ing)?|surg(e|ed|ing)|crash(ed|ing)?|plung(e|ed|ing)|tank(ed|ing)?|spik(e|ed|ing)|mov(e|ed|ing)|soar(ed|ing)?|slid|sank|rall(y|ied|ying))\b`)
	stockRE = regexp.MustCompile(`\b(stocks?|shares?)\b`)
	filedRE = regexp.MustCompile(`\bfiled\b`)

	// With the company in the middle, these can't be phrases in a list.
	doesRE   = regexp.MustCompile(`\bwhat (does|do) (\S+ ?){1,2}\bdo\b`)
	didRE    = regexp.MustCompile(`\bhow (?:did|has|is|was) (\S+ ?){1,4}\b(do|doing|done|perform|performed|performing)\b|\bwhat (?:did|does|has) (\S+ ?){1,4}(?:earn(?:ed)?\b|ma[dk]e(?:\W*$| (?:last|this|during)\b))`)
	expectRE = regexp.MustCompile(`\bwhat (?:did|does|do|is|are) (\S+ ?){1,4}\b(expect|expecting|forecast|forecasting|project|projecting)\b`)
	earnsRE  = regexp.MustCompile(`\bhow much (money )?(did|does|do|has|is) (\S+ ?){1,2}\b(make|made|making|earn|earned|earning|lose|lost|losing)\b`)

	sharesRE      = regexp.MustCompile(`\bhow many shares\b.*\boutstanding\b|\boutstanding (shares|stock)\b`)
	outstandingRE = regexp.MustCompile(`\boutstanding\b`)

	amendedRE     = regexp.MustCompile(`\b(10-?k|10-?q|8-?k)s? ?/ ?a\b|\bamended\b`)
	itemRE        = regexp.MustCompile(`\b(?:item\W{0,4})?([1-9]\.\d\d)\b`)
	excludeRE     = regexp.MustCompile(`\b(except|excluding|without|other than|not including|ignoring)\b`)
	threeMonthsRE = regexp.MustCompile(`\b(three|3)[- ]months? (periods? )?end(ed|ing)\b`)
	fullYearRE    = regexp.MustCompile(`\bfull[- ]?(fiscal )?year\b`)
	recordRE      = regexp.MustCompile(`\b(biggest|largest|highest|lowest|smallest|best|worst|record|peak|ever|all[- ]time)\b`)
	yearAgoRE     = regexp.MustCompile(`(?:\b(?:as )?(?:compare[ds]?|comparison|vs\.?|versus|relative|against|than|and|from|over|with|to) (?:(?:to|with|from|against|what it was|it was|in) )*(?:the |its )?)` +
		`(?:(?:same|prior-year|year-ago|corresponding) (?:quarter|period|time)(?: (?:of |in |from )?(?:the |a )?(?:(?:last|prior|previous|one) )?year(?: (?:ago|earlier|before))?)?|(?:a |one )?year (?:ago|earlier|before)|(?:last|the prior|prior|previous|the previous) year)\b` +
		`|\byo?y\b|\byear[- ](?:over|on)[- ]year\b|\bversus last year\b`)
	perRE     = regexp.MustCompile(`\bper (user|day|week|month|employee|customer|store|unit|vehicle|car|barrel|subscriber|person|head|hour|room|mile|order)\b`)
	compareRE = regexp.MustCompile(`\b(compare|compared|comparison|vs|versus)\b`)
)

var forms = []struct {
	id string
	re *regexp.Regexp
}{
	{"10-K", regexp.MustCompile(`\b(form )?10[- ]?ks?( ?/ ?a)?\b|\bannual (report|filing)s?\b`)},
	{"10-Q", regexp.MustCompile(`\b(form )?10[- ]?qs?( ?/ ?a)?\b|\bquarterly (report|filing)s?\b`)},
	{"8-K", regexp.MustCompile(`\b(form )?8[- ]?ks?( ?/ ?a)?\b|\bcurrent reports?\b|\bpress releases?\b`)},
}

// text is the question with understood words replaced by |, which no phrase can
// run across. Both copies keep the same length, so positions always agree.
type text struct {
	typed string // as it was typed
	left  []byte // what is left of it
	low   []byte // the same in small letters
}

func (t *text) cut(start, end int) {
	for i := start; i < end; i++ {
		t.left[i], t.low[i] = '|', '|'
	}
}

func (t *text) cutAll(re *regexp.Regexp) (found bool) {
	for _, m := range re.FindAllIndex(t.low, -1) {
		t.cut(m[0], m[1])
		found = true
	}
	return found
}

// Read never repeats the question in its messages, so a link can't put words in
// Trace's mouth.
func Read(ix *sec.Index, question string, given Given, now time.Time) Question {
	q := Question{Words: []string{}, Notes: []string{}, Suggestions: []Suggestion{}}
	now = now.In(sec.NewYork)
	today := date(now.Year(), int(now.Month()), now.Day())

	question = strings.TrimSpace(question)
	if len(question) > maxBytes {
		return q.refuse(TooLong)
	}
	t := clean(question)
	if given.Company == "" && !strings.ContainsFunc(t.typed, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		q.suggestTopics(ix)
		return q.refuse(Empty)
	}
	filter, problem := readFilters(ix, given)
	if problem != "" {
		q.Code, q.Message = BadFilter, problem
		return q
	}

	// The company, if it is clearly named. A filter wins, and then another
	// company's name is something to search for.
	var found []sec.Match
	take := func(matches []sec.Match) {
		for _, m := range matches {
			if filter.company != nil && m.CIK != filter.company.CIK {
				q.note("The company filter was used, not the other company in the question.")
				continue
			}
			found = append(found, m)
			if m.Brand {
				q.word(string(t.low[m.Start:m.End]))
			}
			t.cut(m.Start, m.End)
		}
	}
	strong := ix.Strong(t.typed)
	take(strong)
	q.mend(t, ix)
	rest := cutRE.ReplaceAllString(string(t.low), "|") // everything, with | for each company

	refusal := ""
	whyWord, moved, stock := whyRE.MatchString(rest), moveRE.MatchString(rest), stockRE.MatchString(rest)
	switch {
	case adviceRE.MatchString(rest):
		refusal = Advice
	case unsupportedRE.MatchString(rest):
		refusal = UnsupportedForm
	case priceRE.MatchString(rest) && !(whyWord && moved):
		refusal = Price
	}

	q.readForm(t)
	if filter.form != "" {
		q.Form = filter.form
	}
	for _, m := range itemRE.FindAllSubmatchIndex(t.low, -1) {
		item := string(t.low[m[2]:m[3]])
		if topics.Items[item] == "" {
			continue
		}
		if q.Item == "" {
			q.Item = item
		} else if q.Item != item {
			q.note("Trace looks for one 8-K section at a time, so it used the first.")
		}
		t.cut(m[0], m[1])
	}
	// Otherwise "8-Ks excluding earnings" would search for earnings.
	if m := excludeRE.FindIndex(t.low); m != nil {
		t.cut(m[0], len(t.low))
		q.note("Trace can't leave things out, so it ignored that part of the question.")
	}
	// Each figure comes with the one from a year before, so this asks for no more.
	if yearAgoRE.Match(t.low) {
		try, copied := Question{}, *t
		copied.left, copied.low = bytes.Clone(t.left), bytes.Clone(t.low)
		try.readMeaning(&copied)
		if try.Figure != "" || try.results || didRE.MatchString(rest) || earnsRE.MatchString(rest) {
			t.cutAll(yearAgoRE)
		}
	}
	fullYear := t.cutAll(fullYearRE)
	when := findDates(t, today)
	threeMonths := t.cutAll(threeMonthsRE)

	said := q.readMeaning(t)
	if q.Figure != "" && q.Topic == "earnings" {
		q.Topic = ""    // the number itself is better than the announcement of it
		if q.earnings { // "revenue and earnings" is more than revenue
			for _, id := range Results {
				q.figure(id)
			}
		}
	}
	if q.Topic == "" && q.Figure == "" && didRE.MatchString(rest) || q.Outlook && (q.results || len(q.Figures) > 1) {
		// The announcement of results is also where a company says what it expects next.
		q.Topic = "earnings"
		if slices.ContainsFunc(q.Figures, func(id string) bool { return !slices.Contains(Results, id) }) {
			for _, id := range Results {
				q.figure(id)
			}
		} else {
			q.Figure, q.Figures = "", nil // the main four, as for any question about earnings
		}
	}
	if q.Topic == "" && q.Figure == "" && expectRE.MatchString(rest) {
		q.Topic = "guidance"
	}
	if q.Topic == "" && doesRE.MatchString(rest) {
		q.Topic = "business"
	}
	if q.Figure == "" && earnsRE.MatchString(rest) {
		q.figure("net_income")
		q.note("What a company makes or loses was read as net income.")
	}
	if q.Figure == "" && sharesRE.MatchString(rest) {
		q.figure("shares")
		t.cutAll(outstandingRE)
	}
	nothingElse := q.Topic == "" && q.Figure == ""
	// "Why did the CFO step down?" isn't about a price.
	q.Why = whyWord && (moved && (stock || nothingElse) || stock && nothingElse)
	if q.Why || stock && nothingElse {
		t.cutAll(moveRE)
	}
	if q.Why && q.Figure != "" { // what was filed around then, not the figure
		for _, id := range q.Figures {
			q.word(figurePhrase(id))
		}
		q.Figure, q.Figures = "", nil
	}
	record := false
	if q.Figure != "" {
		for _, m := range recordRE.FindAllIndex(t.low, -1) {
			if !bytes.HasPrefix(t.low[m[1]:], []byte(" date")) { // of a dividend
				record = true
				t.cut(m[0], m[1])
			}
		}
		// "Revenue per user" isn't revenue, so the other word must be found.
		for _, m := range perRE.FindAllSubmatchIndex(t.low, -1) {
			q.word(string(t.low[m[2]:m[3]]))
			t.cut(m[0], m[1])
		}
	}
	every := q.dropFiller(t)
	// "Full year guidance" is about a year that isn't over, so it isn't a date.
	if fullYear && every == "" && (q.Figure != "" || q.Form == "10-K") {
		every = "year"
	}
	if threeMonths && every == "" {
		every = "quarter"
	}

	// Only now look for a company in the words that nothing explained.
	if len(strong) == 0 {
		take(ix.Weak(string(t.left)))
	} else if compareRE.MatchString(rest) {
		if more := ix.Weak(string(t.left)); len(distinct(more)) == 1 {
			take(more)
		}
	}
	for _, w := range tokens(t.low) {
		if w.text = strings.Trim(w.text, "'"); len(w.text) > 1 || w.text >= "0" && w.text <= "9" {
			q.word(w.text)
		}
	}

	q.Also = q.split(said)
	all := slices.Clone(q.Figures)
	switch {
	case q.Topic == "earnings" && q.Figure == "" && len(q.Words) == 0 && !q.Why && q.Item == "" && q.Form != "8-K":
		q.Figures = Results
	case len(q.Figures) > 1 && (len(q.Words) > 0 || q.Topic != "" && q.Topic != "earnings"):
		// Trace's figures are for the whole company, so this becomes a search for words.
		for _, id := range q.Figures[1:] {
			q.word(figurePhrase(id))
		}
		q.Figures = q.Figures[:1]
	}
	if record && len(q.Words) == 0 {
		q.note("Trace can't look for the largest or smallest figure. This is only the one for the time shown.")
	}

	companies := distinct(found)
	if filter.company != nil {
		q.Company = filter.company
	} else if len(companies) == 1 {
		q.Company = &companies[0]
	}
	future := q.setPeriod(when, filter, every, filedRE.MatchString(rest), today)
	if q.Also != nil {
		q.Also.Company = q.Company
		q.Also.setPeriod(when, filter, every, filedRE.MatchString(rest), today)
		// "Cash and debt last quarter": the newest report has both, but was filed after it.
		if topic, _ := topics.Find(q.Also.Topic); len(topic.Quarterly) > 0 && q.Period != nil && q.Period.Newest && !q.Period.WholeYear {
			q.Also.Period = nil
		}
	}

	if q.Why {
		q.note("Trace can't say why a price moved. These are the filings from around then.")
	}
	if nothingElse && len(q.Words) > 0 && !slices.ContainsFunc(q.Words, func(w string) bool { return !priceWords[w] }) && refusal == "" {
		refusal = Price
	}
	switch {
	case refusal != "":
		if q.Company != nil {
			q.suggestTopics(ix)
		}
		if refusal == UnsupportedForm && transcriptRE.MatchString(rest) {
			q.Code, q.Message = refusal, transcripts
			return q
		}
		return q.refuse(refusal)
	case q.Company != nil && future:
		q.Period = nil
		q.Suggestions = append(q.Suggestions, q.about(*q.Company))
		return q.refuse(Future)
	case q.Company != nil:
		return q
	case len(companies) > 1:
		q.suggest(companies)
		return q.refuse(SeveralFound)
	case everyoneRE.MatchString(rest):
		return q.refuse(Everyone)
	}
	q.Figures = all // the word that seemed to change them may be the company
	q.suggest(distinct(ix.Guess(t.typed, string(t.left))))
	return q.refuse(NoCompany)
}

func (q Question) refuse(code string) Question {
	q.Code, q.Message = code, messages[code]
	return q
}

func (q *Question) note(s string) {
	if !slices.Contains(q.Notes, s) {
		q.Notes = append(q.Notes, s)
	}
}

func (q *Question) word(w string) {
	if len(q.Words) < maxWords && !slices.Contains(q.Words, w) {
		q.Words = append(q.Words, w)
	}
}

func (q *Question) figure(id string) {
	if q.Figure == "" {
		q.Figure = id
	}
	if !slices.Contains(q.Figures, id) {
		q.Figures = append(q.Figures, id)
	}
}

func (q *Question) readForm(t *text) {
	amended := amendedRE.Match(t.low)
	named := 0
	for _, f := range forms {
		if t.cutAll(f.re) {
			named++
			q.Form = f.id
		}
	}
	if named > 1 {
		q.Form = ""
		q.note("More than one form was named, so all of them are searched.")
	}
	if named > 0 && amended {
		q.note("Trace can't look for amended filings only, so the originals are searched too.")
		t.cutAll(amendedRE)
	}
}

// clean makes typing variations plain. Bytes that aren't text are dropped.
func clean(s string) *text {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == '’' || r == '‘':
			return '\''
		case r == '“' || r == '”':
			return '"'
		case r == '‐' || r == '‑' || r == '–' || r == '—' || r == '−':
			return '-'
		case unicode.IsControl(r) || unicode.IsSpace(r) || r == '|':
			return ' '
		case unicode.Is(unicode.Cf, r) || r == unicode.ReplacementChar:
			return -1 // invisible, or broken
		}
		return r
	}, s)
	t := &text{typed: s, left: []byte(s), low: []byte(s)}
	// Other alphabets keep their capitals: small ones can take a different number
	// of bytes, which would move every position after them.
	for i, c := range t.low {
		if 'A' <= c && c <= 'Z' {
			t.low[i] = c + 'a' - 'A'
		}
	}
	return t
}

func distinct(found []sec.Match) (out []sec.Company) {
	for _, m := range found {
		if !slices.ContainsFunc(out, func(c sec.Company) bool { return c.CIK == m.CIK }) {
			out = append(out, m.Company)
		}
	}
	return out
}

type filters struct {
	company  *sec.Company
	form     string
	from, to time.Time
}

func readFilters(ix *sec.Index, given Given) (f filters, problem string) {
	if s := strings.TrimSpace(given.Company); s != "" {
		co, ok := ix.Ticker(s)
		if !ok && len(s) <= maxBytes {
			name := clean(s).typed
			found := ix.Strong(name)
			if len(found) == 0 {
				found = ix.Weak(name)
			}
			if all := distinct(found); len(all) == 1 {
				co, ok = all[0], true
			}
		}
		if !ok {
			return f, "The company filter isn't a ticker on the SEC's list. Use one such as TSLA."
		}
		f.company = &co
	}
	if s := strings.ToUpper(strings.TrimSpace(given.Form)); s != "" {
		switch strings.TrimSuffix(strings.ReplaceAll(s, "-", ""), "/A") {
		case "8K":
			f.form = "8-K"
		case "10Q":
			f.form = "10-Q"
		case "10K":
			f.form = "10-K"
		default:
			return f, "The form filter must be 8-K, 10-Q or 10-K."
		}
	}
	for _, d := range []struct {
		in  string
		out *time.Time
	}{{given.From, &f.from}, {given.To, &f.to}} {
		if d.in == "" {
			continue
		}
		at, err := time.Parse(time.DateOnly, d.in)
		if err != nil || at.Year() < firstYear {
			return f, "The from and to filters must be real dates since 1993, written like 2026-01-31."
		}
		*d.out = at
	}
	if !f.from.IsZero() && !f.to.IsZero() && f.from.After(f.to) {
		return f, "The from filter is later than the to filter."
	}
	return f, ""
}

// about is the same question for one company, made only of words Trace knows.
func (q *Question) about(co sec.Company) Suggestion {
	parts := []string{"$" + co.Ticker}
	if q.Form != "" {
		parts = append(parts, q.Form)
	}
	if q.Item != "" {
		parts = append(parts, q.Item)
	}
	topic, ok := topics.Find(q.Topic)
	if q.Topic == "guidance" { // "revenue guidance" would be one phrase
		parts, ok = append(parts, topic.Say[0]), false
	}
	if q.Figure != "" {
		for _, id := range q.Figures {
			parts = append(parts, figurePhrase(id))
		}
	}
	if ok && q.Topic == "earnings" && q.Figure != "" {
		parts = append(parts, "earnings guidance") // figures beyond the main four, with those
	} else if ok {
		parts = append(parts, topic.Say[0])
	}
	if q.Also != nil {
		if topic, ok := topics.Find(q.Also.Topic); ok {
			parts = append(parts, "and", topic.Say[0])
		}
	}
	if q.Period != nil {
		parts = append(parts, q.Period.phrase())
	}
	return Suggestion{Label: co.Name + " (" + co.Ticker + ")", Q: strings.Join(parts, " ")}
}

// Instead is the same question about the calendar's quarter of that name, or about
// another of the company's own years. ok is false if words would be lost.
func (q Question) Instead(year, quarter int) (_ Suggestion, ok bool) {
	if q.Company == nil || len(q.Words) > 0 || q.Period == nil || year == 0 {
		return Suggestion{}, false
	}
	p := &Period{Basis: "covers", Year: year, Quarter: quarter}
	p.setYear(quarter == 0, quarter != 0)
	q.Period = p
	return Suggestion{Label: upperFirst(p.yearName()), Q: q.about(*q.Company).Q}, true
}

func upperFirst(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func (q *Question) suggest(companies []sec.Company) {
	for _, co := range companies[:min(4, len(companies))] {
		q.Suggestions = append(q.Suggestions, q.about(co))
	}
}

// suggestTopics offers questions that do work.
func (q *Question) suggestTopics(ix *sec.Index) {
	co, ok := ix.Ticker("TSLA")
	if q.Company != nil {
		co, ok = *q.Company, true
	}
	if !ok {
		return
	}
	for _, id := range []string{"earnings", "guidance", "risks"} {
		if topic, ok := topics.Find(id); ok {
			q.Suggestions = append(q.Suggestions, Suggestion{Label: topic.Label, Q: "$" + co.Ticker + " " + topic.Say[0]})
		}
	}
}
