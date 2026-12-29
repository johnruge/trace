package ask

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/stockpack/topics"
)

// firstYear is when the SEC began taking filings by computer.
const firstYear = 1993

// Period is the time asked about, in New York dates.
type Period struct {
	From  string `json:"from,omitempty"` // YYYY-MM-DD
	To    string `json:"to,omitempty"`
	Basis string `json:"basis"` // filed, or covers: the time the report is about
	Label string `json:"label"` // such as "filed since Sep 28, 2026"

	// For figures, whose quarters follow the company's own year.
	Year    int `json:"year,omitempty"`
	YearTo  int `json:"yearTo,omitempty"` // set for a range of years
	Quarter int `json:"quarter,omitempty"`
	// Whose year it is. With neither, it is the company's own too, once its dates are
	// known; until then From and To are only close.
	Fiscal    bool `json:"fiscal,omitempty"`    // "fiscal" or "FY" was typed
	Calendar  bool `json:"calendar,omitempty"`  // "calendar" or real dates were typed
	AnyYear   bool `json:"anyYear,omitempty"`   // "Q1" without a year: the newest one, and Year is a guess
	Newest    bool `json:"newest,omitempty"`    // the newest reported quarter or year, not fixed dates
	WholeYear bool `json:"wholeYear,omitempty"` // with Newest: a year, not a quarter
	Quarters  bool `json:"quarters,omitempty"`  // each quarter of the years, not their totals

	On     string `json:"on,omitempty"`     // the one day asked about, for a balance
	Recent bool   `json:"recent,omitempty"` // came from a loose word such as "recently"
}

type unit int

const (
	day unit = iota
	week
	month
	quarter
	year
	half
	rolling // back from today, such as the last 6 months
	recent
)

// when is one date or stretch of time in the question.
type when struct {
	start, end int // bytes
	unit       unit
	y, m, d, q int // for a day, month, quarter, half or year; y is 0 if it wasn't said
	from, to   time.Time
	fiscal     bool
	calendar   bool
	relative   bool   // "last month", not "March"
	last       bool   // "last quarter": for reports, the newest one
	newest     bool   // "latest year" or "most recent"
	years      int    // for "last 3 years"
	edge       string // since, after, before or until
	yearGuess  bool   // the year wasn't said with it
	upTo       bool   // the end of a range that began with the date before it
	ends       unit   // for "quarter ended June 30": quarter or year, otherwise 0
}

// dates is everything about time in the question.
type dates struct {
	spans  []when
	future bool // "tomorrow" or "next year"
}

const (
	monthsRE  = `(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`
	countRE   = `(\d{1,3}|an?|one|two|three|four|five|six|seven|eight|nine|ten|twelve|couple of|few|several)`
	quarterRE = `(?:q([1-4])|([1-4])q|(first|second|third|fourth|1st|2nd|3rd|4th)[ -]quarter)`
)

var (
	monthNumbers = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
	counts       = map[string]int{"": 1, "a": 1, "an": 1, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
		"eight": 8, "nine": 9, "ten": 10, "twelve": 12, "couple of": 2, "few": 3, "several": 3,
		"first": 1, "second": 2, "third": 3, "fourth": 4, "1st": 1, "2nd": 2, "3rd": 3, "4th": 4}
	weekdays = map[string]int{"sun": 0, "mon": 1, "tues": 2, "wednes": 3, "thurs": 4, "fri": 5, "satur": 6}
)

// patterns are tried in order, each on what the ones before it left. g holds the
// parts in brackets. A pattern that returns false leaves its words alone.
var patterns = []struct {
	re   *regexp.Regexp
	read func(g []string, today time.Time) (when, bool)
}{
	{regexp.MustCompile(`\b(\d{4})[-/](\d\d?)[-/](\d\d?)\b`), func(g []string, _ time.Time) (when, bool) {
		return theDay(number(g[1]), number(g[2]), number(g[3]))
	}},
	{regexp.MustCompile(`\b(\d\d?)/(\d\d?)/(\d{4}|\d\d)\b`), func(g []string, _ time.Time) (when, bool) {
		m, d := number(g[1]), number(g[2])
		if m > 12 { // 29/1/2025, the way most of the world writes it
			m, d = d, m
		}
		return theDay(fullYear(g[3]), m, d)
	}},
	{regexp.MustCompile(`\b` + monthsRE + `\.? (\d\d?)(?:st|nd|rd|th)?(?:,? (\d{4}))?\b`), func(g []string, _ time.Time) (when, bool) {
		return theDay(number(g[3]), monthNumbers[g[1][:3]], number(g[2]))
	}},
	{regexp.MustCompile(`\b(\d\d?)(?:st|nd|rd|th)? (?:of )?` + monthsRE + `(?:\.?,? (\d{4}))?\b`), func(g []string, _ time.Time) (when, bool) {
		w, ok := theDay(number(g[3]), monthNumbers[g[2][:3]], number(g[1]))
		return w, ok && (w.y > 0 || g[2] != "may")
	}},
	{regexp.MustCompile(`\b` + monthsRE + `\.?,? (?:of )?(\d{4})\b`), func(g []string, _ time.Time) (when, bool) {
		y := number(g[2])
		return when{unit: month, y: y, m: monthNumbers[g[1][:3]]}, y >= firstYear
	}},
	{regexp.MustCompile(`\b(\d{4})-(0[1-9]|1[0-2])\b`), func(g []string, _ time.Time) (when, bool) {
		y := number(g[1])
		return when{unit: month, y: y, m: number(g[2])}, y >= firstYear
	}},
	{regexp.MustCompile(`\b(0?[1-9]|1[0-2])/(\d{4})\b`), func(g []string, _ time.Time) (when, bool) {
		y := number(g[2])
		return when{unit: month, y: y, m: number(g[1])}, y >= firstYear
	}},
	{regexp.MustCompile(`\b(\d{4})[ -]?q([1-4])\b`), func(g []string, _ time.Time) (when, bool) {
		y := number(g[1])
		return when{unit: quarter, y: y, q: number(g[2])}, y >= firstYear
	}},
	{regexp.MustCompile(`\b(fiscal |calendar )?` + quarterRE + `(?:[ ,-]*(?:of |in )?(fy ?|fiscal (?:year )?|cy ?|calendar (?:year )?)?(\d{4})|[ -]?(?:(fy) ?'?|')(\d\d)|(\d\d))?\b`),
		func(g []string, _ time.Time) (when, bool) {
			w := when{unit: quarter, q: number(g[2] + g[3]), y: number(g[6])}
			if g[4] != "" {
				w.q = counts[g[4]]
			}
			if short := g[8] + g[9]; short != "" {
				w.y = fullYear(short)
			}
			kind := g[1] + g[5] + g[7]
			w.fiscal = strings.Contains(kind, "f")
			w.calendar = !w.fiscal && kind != ""
			return w, w.y == 0 || w.y >= firstYear
		}},
	{regexp.MustCompile(`\b(?:(first|second|1st|2nd) half|h([12])|([12])h)(?:,? (?:of |in )?(?:(\d{4})|(last|this) year))?\b`), func(g []string, today time.Time) (when, bool) {
		w := when{unit: half, y: number(g[4]), q: number(g[2] + g[3])}
		if g[1] != "" {
			w.q = counts[g[1]]
		}
		switch g[5] {
		case "last":
			w.y = today.Year() - 1
		case "this":
			w.y = today.Year()
		}
		return w, w.y == 0 || w.y >= firstYear
	}},
	{regexp.MustCompile(`\b(fy|fiscal(?: year)?|cy|calendar(?: year)?) ?'?(\d{4}|\d\d)\b`), func(g []string, _ time.Time) (when, bool) {
		y := fullYear(g[2])
		fiscal := g[1][0] == 'f'
		return when{unit: year, y: y, fiscal: fiscal, calendar: !fiscal}, y >= firstYear
	}},
	{regexp.MustCompile(`'(\d\d)\b`), func(g []string, today time.Time) (when, bool) {
		y := fullYear(g[1])
		return when{unit: year, y: y}, y <= today.Year()
	}},
	// A year still to come is more likely part of a plan: "2030 emissions goal".
	{regexp.MustCompile(`\b((?:19|20)\d\d)\b`), func(g []string, today time.Time) (when, bool) {
		y := number(g[1])
		return when{unit: year, y: y}, y >= firstYear && y <= today.Year()
	}},
	{regexp.MustCompile(`\b(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\b`), bareMonth},
	// "May" is a month only after one of these.
	{regexp.MustCompile(`\b(?:in|since|last|after|before|until|by|during|early|late|to|through) (may)\b`), bareMonth},
	{regexp.MustCompile(`\b(the day before yesterday|yesterday|today|tonight|this morning|right now)\b`), func(g []string, today time.Time) (when, bool) {
		back := map[string]int{"yesterday": -1, "the day before yesterday": -2}[g[1]]
		at := today.AddDate(0, 0, back)
		return when{unit: day, from: at, to: at, relative: true}, true
	}},
	{regexp.MustCompile(`\b(?:last|on|past|this) (mon|tues|wednes|thurs|fri|satur|sun)day\b`), func(g []string, today time.Time) (when, bool) {
		back := (int(today.Weekday()) - weekdays[g[1]] + 7) % 7
		if back == 0 {
			back = 7
		}
		at := today.AddDate(0, 0, -back)
		return when{unit: day, from: at, to: at, relative: true}, true
	}},
	{regexp.MustCompile(`\b` + countRE + ` (day|week|month|quarter|year)s? ago\b`), func(g []string, today time.Time) (when, bool) {
		n := count(g[1])
		if g[2] == "day" {
			at := today.AddDate(0, 0, -n)
			return when{unit: day, from: at, to: at, relative: true}, true
		}
		return unitsBack(g[2], n, today)
	}},
	{regexp.MustCompile(`\b(?:last|past|previous|trailing) (?:` + countRE + ` )?(?:(?:fiscal|full|reported|completed) )*(day|week|month|quarter|year)s?\b`), func(g []string, today time.Time) (when, bool) {
		n := count(g[1])
		if g[1] == "" && !strings.HasPrefix(g[0], "past") { // "last month", not "last 2 months"
			w, ok := unitsBack(g[2], 1, today)
			w.last = w.unit == quarter || w.unit == year
			return w, ok
		}
		w := when{unit: rolling, to: today, relative: true}
		switch g[2] {
		case "day":
			w.from = today.AddDate(0, 0, -n)
		case "week":
			w.from = today.AddDate(0, 0, -7*n)
		case "month":
			w.from = today.AddDate(0, -n, 0)
		case "quarter":
			w.from = today.AddDate(0, -3*n, 0)
		case "year":
			w.from, w.years = today.AddDate(-n, 0, 0), n
		}
		return w, w.from.Year() >= firstYear-1
	}},
	{regexp.MustCompile(`\b(this|current|prior) (?:(?:fiscal|full) )*(week|month|quarter|year)\b|\b(ytd|year to date|so far this year)\b`), func(g []string, today time.Time) (when, bool) {
		if g[3] != "" {
			return unitsBack("year", 0, today)
		}
		if g[1] == "prior" {
			return unitsBack(g[2], 1, today)
		}
		return unitsBack(g[2], 0, today)
	}},
	{regexp.MustCompile(`\b(?:most recent|latest|newest|recent)(?: fiscal| full| reported| completed)? (quarter|year)\b`), func(g []string, today time.Time) (when, bool) {
		w, ok := unitsBack(g[1], 1, today)
		w.last, w.newest = true, true
		return w, ok
	}},
	{regexp.MustCompile(`\b(most )?(recently|lately|recent|these days)\b`), func(g []string, today time.Time) (when, bool) {
		return when{unit: recent, from: today.AddDate(0, 0, -90), to: today, relative: true, newest: g[1] != ""}, true
	}},
}

var (
	futureRE = regexp.MustCompile(`\b(tomorrow|(?:next|coming|upcoming) (?:week|month|quarter|year))\b`)
	edgeRE   = regexp.MustCompile(`\b(since|starting|after|before|prior to|until|till|up to|by|through)(?: in| the)? *$`)
	upToRE   = regexp.MustCompile(`^ *(to|through|until|till|-) *$`)
	endedRE  = regexp.MustCompile(`\b(?:(fiscal year|year|(?:twelve|12)[- ]months?) |(?:quarter|(?:three|3)[- ]months?) )?(?:periods? )?(?:ended|ending)(?: on)? *$`)
)

func bareMonth(g []string, _ time.Time) (when, bool) {
	return when{unit: month, m: monthNumbers[g[1][:3]]}, true
}

func theDay(y, m, d int) (when, bool) {
	check := y
	if y == 0 {
		check = 2024 // a leap year, so that Feb 29 passes
	}
	at := date(check, m, d)
	return when{unit: day, y: y, m: m, d: d}, int(at.Month()) == m && at.Day() == d && check >= firstYear
}

// unitsBack is the calendar week, month, quarter or year n before this one.
func unitsBack(name string, n int, today time.Time) (when, bool) {
	switch name {
	case "week":
		monday := today.AddDate(0, 0, -(int(today.Weekday())+6)%7-7*n)
		return when{unit: week, from: monday, to: monday.AddDate(0, 0, 6), relative: true}, true
	case "month":
		at := date(today.Year(), int(today.Month())-n, 1)
		return when{unit: month, y: at.Year(), m: int(at.Month()), relative: true}, at.Year() >= firstYear
	case "quarter":
		at := date(today.Year(), int(today.Month())-3*n, 1)
		return when{unit: quarter, y: at.Year(), q: quarterOf(at), relative: true}, at.Year() >= firstYear
	}
	return when{unit: year, y: today.Year() - n, relative: true}, today.Year()-n >= firstYear
}

// findDates takes everything about time out of the text.
func findDates(t *text, today time.Time) (found dates) {
	found.future = t.cutAll(futureRE)
	for _, p := range patterns {
		for _, m := range p.re.FindAllSubmatchIndex(t.low, -1) {
			g := make([]string, len(m)/2)
			for i := range g {
				if m[2*i] >= 0 {
					g[i] = string(t.low[m[2*i]:m[2*i+1]])
				}
			}
			w, ok := p.read(g, today)
			if !ok {
				continue
			}
			w.start, w.end = m[0], m[1]
			if g[len(g)-1] == "may" { // leave "since" to be read below
				w.start = m[2]
			}
			t.cut(w.start, w.end)
			found.spans = append(found.spans, w)
		}
	}
	slices.SortFunc(found.spans, func(a, b when) int { return a.start - b.start })
	for i := range found.spans {
		w := &found.spans[i]
		w.yearGuess = w.y == 0 && !w.relative
		w.upTo = i > 0 && upToRE.Match(t.low[found.spans[i-1].end:w.start])
		if m := endedRE.FindSubmatchIndex(t.low[:w.start]); m != nil && w.unit == day {
			w.ends = quarter
			if m[2] >= 0 {
				w.ends = year
			}
			t.cut(m[0], m[1])
			w.start = m[0]
		}
		if m := edgeRE.FindSubmatchIndex(t.low[:w.start]); m != nil {
			switch string(t.low[m[2]:m[3]]) {
			case "since", "starting":
				w.edge = "since"
			case "after":
				w.edge = "after"
			case "before", "prior to":
				w.edge = "before"
			default:
				w.edge = "until"
			}
			t.cut(m[0], m[1])
		}
	}
	// "Recent" adds nothing to a real date, and "most recent" only means the newest.
	exact := slices.ContainsFunc(found.spans, func(w when) bool { return w.unit != recent })
	found.spans = slices.DeleteFunc(found.spans, func(w when) bool { return w.unit == recent && (exact || w.newest) })
	// In "Q1 to Q3 2024" the year belongs to both. In "the Q1 report for 2024" the
	// year isn't a date of its own.
	for i := len(found.spans) - 2; i >= 0; i-- {
		w, next := &found.spans[i], &found.spans[i+1]
		if w.relative || next.relative || w.unit == recent || (w.y == 0) == (next.y == 0) {
			continue
		}
		if w.unit == year && next.y == 0 { // "2024 Q1"
			w, next = next, w
		}
		if next.unit == year && next.edge != "" { // "Q1 deliveries since 2022"
			continue
		}
		if w.y == 0 {
			w.y, w.fiscal, w.calendar = next.y, w.fiscal || next.fiscal, w.calendar || next.calendar
			if next.unit == year {
				at := slices.IndexFunc(found.spans, func(s when) bool { return s.start == next.start })
				found.spans = slices.Delete(found.spans, at, at+1)
			}
		}
	}
	return found
}

// resolve gives the first and last day. Without a year it is the most recent one
// that has started or, if ended is set, that is over.
func (w *when) resolve(today time.Time, ended bool) {
	if w.unit == rolling || w.unit == recent || !w.from.IsZero() {
		return
	}
	noYear := w.y == 0
	if noYear {
		w.y = today.Year()
	}
	w.set()
	if noYear && (w.from.After(today) || ended && !w.to.Before(today)) {
		w.y--
		w.set()
	}
}

// set works out the first and last day from the parts.
func (w *when) set() {
	switch w.unit {
	case day:
		w.from = date(w.y, w.m, w.d)
		w.to = w.from
	case month:
		w.from, w.to = date(w.y, w.m, 1), date(w.y, w.m+1, 0)
	case quarter:
		w.from, w.to = date(w.y, w.q*3-2, 1), date(w.y, w.q*3+1, 0)
	case half:
		w.from, w.to = date(w.y, w.q*6-5, 1), date(w.y, w.q*6+1, 0)
	case year:
		w.from, w.to = date(w.y, 1, 1), date(w.y, 12, 31)
	}
}

// periodEnding turns the last day of a report's time into the ordinary quarter or
// year that holds the middle of it, which is how the figures package names them.
func (w *when) periodEnding() {
	middle := w.to.AddDate(0, 0, -45)
	if w.ends == year {
		middle = w.to.AddDate(0, 0, -182)
	}
	*w = when{unit: w.ends, y: middle.Year(), q: quarterOf(middle), calendar: true, edge: w.edge}
	w.set()
}

var withResults = map[string]bool{"buyback": true, "dividend": true, "guidance": true}

// setPeriod decides what the dates mean, which depends on what was asked. It
// reports whether they haven't come yet.
func (q *Question) setPeriod(asked dates, filter filters, every string, filedTyped bool, today time.Time) (future bool) {
	spans := asked.spans
	figures := len(q.Figures) > 0
	about := figures && !q.Outlook // guidance is about the future
	for _, w := range q.Words {
		if y := number(w); len(w) == 4 && y > today.Year() && y < 2100 && (about || q.Topic == "" && len(q.Words) == 1) {
			return true
		}
	}
	if !filter.from.IsZero() || !filter.to.IsZero() {
		if len(spans) > 0 {
			q.note("The date filters were used, not the dates in the question.")
		}
		if filter.from.After(today) {
			return true
		}
		if figures {
			q.Period = q.figureDates(filter.from, filter.to, today)
			q.Period.setYear(false, true)
			q.byQuarter(every, spans)
		} else {
			q.Period = filed(filter.from, filter.to, today)
		}
		return false
	}
	if asked.future && about {
		return true
	}
	if len(spans) == 0 {
		switch {
		case q.Why:
			q.Period = filed(today.AddDate(0, 0, -30), today, today)
		case every != "":
			q.Period = newest(every == "year")
		}
		return false
	}

	topic, _ := topics.Find(q.Topic)
	yearly := strings.HasPrefix(q.Form, "10-")
	reports := figures || yearly ||
		!topic.Event && q.Item == "" && q.Form != "8-K" && (q.Topic != "" || len(q.Words) > 0)
	reports = reports && !q.Why && (!filedTyped || figures)
	if filedTyped && figures {
		q.note("Figures are looked up by the time they cover, not by when they were filed.")
	}

	first := spans[0]
	// These come with a company's results, and those of the last quarter are announced
	// in the next. The newest first is then what was meant.
	if withResults[q.Topic] && !figures && len(spans) == 1 && first.last && first.unit == quarter && q.Form == "" && !filedTyped {
		return false
	}
	if reports && len(spans) == 1 && first.edge == "" {
		switch {
		case first.last && first.unit == quarter:
			q.Period = newest(false)
			return false
		case first.last && first.unit == year && (first.newest || figures):
			q.Period = newest(true)
			return false
		case first.unit == recent && (figures || yearly):
			q.Period = newest(!figures && q.Form == "10-K")
			q.Period.Recent = true
			return false
		case figures && first.years > 1:
			q.Period = covers(date(today.Year()-first.years, 1, 1), date(today.Year()-1, 12, 31), today)
			return false
		case figures && first.years == 1:
			q.Period = newest(true)
			return false
		}
	}

	anyYear := len(spans) == 1 && first.unit == quarter && first.y == 0 && first.edge == ""
	var from, to time.Time
	whole, fiscal, calendar, relative := true, false, false, true
	for i := range spans {
		w := &spans[i]
		w.resolve(today, reports && w.unit == quarter)
		if w.unit == day && w.ends == 0 && reports && yearly && w.to.AddDate(0, 0, 1).Day() == 1 {
			w.ends = quarter // "10-Q June 30, 2024" is the report's date, not its filing's
			if q.Form == "10-K" {
				w.ends = year
			}
		}
		if w.ends != 0 {
			ended := w.to
			w.periodEnding()
			if w.unit == year && w.y != ended.Year() {
				q.note(fmt.Sprintf("Most of the year that ended %s was in %d, so this looks there.", human(ended), w.y))
			}
		}
		// "November to February" began the year before.
		if i > 0 && w.upTo && spans[i-1].yearGuess && spans[i-1].from.After(w.from) {
			spans[i-1].y--
			spans[i-1].set()
		}
	}
	for i := range spans {
		w := &spans[i]
		whole = whole && (w.unit == quarter || w.unit == year)
		fiscal, calendar = fiscal || w.fiscal, calendar || w.calendar
		// "This year" and "March 2026" are on everyone's calendar, not the company's.
		calendar = calendar || figures && (w.relative || w.unit == day || w.unit == month || w.unit == week || w.unit == rolling)
		relative = relative && w.relative && w.unit != quarter && w.unit != year
		a, b := w.from, w.to
		switch w.edge {
		case "since":
			b = time.Time{}
		case "after":
			a, b = w.to.AddDate(0, 0, 1), time.Time{}
		case "before":
			a, b = time.Time{}, w.from.AddDate(0, 0, -1)
		case "until":
			a = time.Time{}
		}
		if from.IsZero() || !a.IsZero() && a.Before(from) {
			from = a
		}
		if to.IsZero() || b.After(to) {
			to = b
		}
	}
	if !from.IsZero() && !to.IsZero() && from.After(to) {
		q.note("The dates in the question don't fit together, so they were ignored.")
		return false
	}
	// A company's year can start most of a year early: fiscal 2027 began in 2026.
	if from.After(today) && !(fiscal && from.Year() == today.Year()+1) {
		if about || filedTyped || q.Topic == "" && len(q.Words) == 0 {
			return true
		}
		q.word(strconv.Itoa(from.Year())) // "notes due March 2030"
		return false
	}

	switch {
	case figures && reports && relative:
		q.Period = newest(false)
		q.note("Figures are reported by quarter, so this looks at the newest one.")
	case figures && reports:
		q.Period = q.figureDates(from, to, today)
		q.Period.AnyYear = anyYear
		q.Period.setYear(fiscal, calendar)
		q.byQuarter(every, spans)
	case reports && whole:
		q.Period = covers(from, to, today)
		q.Period.AnyYear = anyYear
		q.Period.setYear(fiscal, calendar)
	default:
		if q.Why && !from.IsZero() {
			from = from.AddDate(0, 0, -4) // over a weekend and a holiday
		}
		q.Period = filed(from, to, today)
		q.Period.Recent = first.unit == recent
		if from.Equal(to) && (from.Weekday() == time.Saturday || from.Weekday() == time.Sunday) {
			q.note("That day was at a weekend, when the SEC doesn't take filings.")
		}
	}
	return false
}

func filed(from, to, today time.Time) *Period {
	if to.IsZero() || to.After(today) {
		to = today
	}
	p := &Period{Basis: "filed", From: iso(from), To: iso(to)}
	switch {
	case from.IsZero():
		p.Label = "filed up to " + human(to)
	case from.Equal(to):
		p.Label = "filed on " + human(to)
	case to.Equal(today):
		p.Label = "filed since " + human(from)
	case wholeYears(from, to) && from.Year() == to.Year():
		p.Label = fmt.Sprint("filed in ", from.Year())
	default:
		p.Label = "filed from " + human(from) + " to " + human(to)
	}
	return p
}

// covers also works out which years or quarter the dates are.
func covers(from, to, today time.Time) *Period {
	if to.IsZero() {
		to = date(today.Year(), 12, 31)
	}
	p := &Period{Basis: "covers", From: iso(from), To: iso(to)}
	if from.IsZero() {
		p.Label = "covers up to " + human(to)
		return p
	}
	if q := quarterOf(from); from.Equal(date(from.Year(), q*3-2, 1)) && to.Equal(date(from.Year(), q*3+1, 0)) {
		p.Year, p.Quarter = from.Year(), q
	} else if wholeYears(from, to) {
		p.Year = from.Year()
		if to.Year() > p.Year {
			p.YearTo = to.Year()
		}
	}
	p.setYear(false, false)
	return p
}

// setYear writes the label of a period made of years or one quarter.
func (p *Period) setYear(fiscal, calendar bool) {
	p.Fiscal, p.Calendar = fiscal, calendar && !fiscal
	switch {
	case p.Year > 0:
		p.Label = "covers " + p.yearName()
		if p.AnyYear {
			p.Label = "covers the newest " + p.yearName()
		}
	case p.From != "":
		from, _ := time.Parse(time.DateOnly, p.From)
		to, _ := time.Parse(time.DateOnly, p.To)
		p.Label = "covers " + human(from) + " to " + human(to)
	}
}

func (p *Period) yearName() string {
	name := strconv.Itoa(p.Year)
	if p.AnyYear {
		name = ""
	}
	if p.YearTo > 0 {
		name += " to " + strconv.Itoa(p.YearTo)
	}
	if p.Quarter > 0 {
		name = strings.TrimSpace(fmt.Sprintf("Q%d %s", p.Quarter, name))
	}
	if p.Fiscal {
		name = "fiscal " + name
	} else if p.Calendar {
		name = "calendar " + name
	}
	return name
}

// Is gives the period its real days, once the company's own calendar is known.
func (p Period) Is(from, to string, year int, own bool) *Period {
	p.From, p.To, p.Year, p.AnyYear = from, to, year, false
	p.setYear(p.Fiscal, p.Calendar)
	if own && !p.Calendar {
		name := p
		name.Fiscal = false
		a, _ := time.Parse(time.DateOnly, from)
		b, _ := time.Parse(time.DateOnly, to)
		p.Label = "the company's own " + name.yearName() + ": " + human(a) + " to " + human(b)
	}
	return &p
}

// figureDates widens dates to a whole quarter or whole years, because that is how
// figures are reported, and says so.
func (q *Question) figureDates(from, to, today time.Time) *Period {
	if to.IsZero() {
		to = date(today.Year(), 12, 31)
	}
	if from.IsZero() {
		from = date(to.Year(), 1, 1)
		q.note(fmt.Sprintf("Figures are looked up for one time, so this looks at %d.", to.Year()))
		return covers(from, date(to.Year(), 12, 31), today)
	}
	p := covers(from, to, today)
	if p.Year > 0 {
		return p
	}
	if n := quarterOf(from); from.Year() == to.Year() && n == quarterOf(to) {
		p = covers(date(from.Year(), n*3-2, 1), date(from.Year(), n*3+1, 0), today)
		if from.Equal(to) {
			p.On = iso(from)
		}
	} else {
		p = covers(date(from.Year(), 1, 1), date(to.Year(), 12, 31), today)
	}
	q.note("Figures are reported by quarter and year, so this looks at " + p.yearName() + ".")
	return p
}

// byQuarter lists the quarters of the years, if quarters are what was asked for.
func (q *Question) byQuarter(every string, spans []when) {
	asked := every == "quarter" || q.Form == "10-Q" || slices.ContainsFunc(spans, func(w when) bool { return w.unit == quarter || w.unit == half })
	if p := q.Period; asked && p.Year > 0 && p.Quarter == 0 {
		p.Quarters = true
		p.Label += ", by quarter"
	}
}

func newest(wholeYear bool) *Period {
	p := &Period{Basis: "covers", Newest: true, WholeYear: wholeYear, Label: "newest reported quarter"}
	if wholeYear {
		p.Label = "newest reported year"
	}
	return p
}

// phrase says the period in words that Read understands.
func (p *Period) phrase() string {
	switch {
	case p.On != "":
		return "on " + p.On
	case p.Recent && p.Basis == "filed":
		return "filed recently"
	case p.Recent:
		return "recently"
	case p.Newest && p.WholeYear:
		return "latest year"
	case p.Newest:
		return "latest quarter"
	case p.Year > 0:
		if p.Quarters {
			return "quarterly " + p.yearName()
		}
		return p.yearName()
	case p.Basis == "covers" && p.From == "":
		return "until " + quarterName(p.To)
	case p.Basis == "covers":
		return quarterName(p.From) + " to " + quarterName(p.To)
	case p.From == "":
		return "filed until " + p.To
	case p.From == p.To:
		return "filed on " + p.From
	}
	return "filed from " + p.From + " to " + p.To
}

func quarterName(day string) string {
	t, _ := time.Parse(time.DateOnly, day)
	return fmt.Sprintf("Q%d %d", quarterOf(t), t.Year())
}

func date(y, m, d int) time.Time { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC) }

func quarterOf(t time.Time) int { return (int(t.Month()) + 2) / 3 }

func wholeYears(from, to time.Time) bool {
	return from.YearDay() == 1 && to.Month() == time.December && to.Day() == 31
}

func iso(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.DateOnly)
}

func human(t time.Time) string { return t.Format("Jan 2, 2006") }

// number is 0 for anything that isn't one.
func number(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func fullYear(s string) int {
	if n := number(s); n < 100 {
		return 2000 + n
	}
	return number(s)
}

func count(s string) int {
	if n := number(s); n > 0 {
		return n
	}
	return counts[s]
}
