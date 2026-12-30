package figures

import (
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A results announcement comes out days or weeks before the report with the
// machine-readable figures. Its tables have no tags, but they show last year's
// number beside the new one, and last year's is already known. So a row with
// exactly that number is the right row, and the number next to it is the new one.
// Anything less clear is refused: no number is better than a wrong one.

// Announced is a number read from a results announcement.
type Announced struct {
	Figure     Figure
	Start, End int // the row, in bytes of the document's text
}

// Quarter is the quarter a results announcement would be about.
type Quarter struct {
	p       period
	yearAgo period
}

// End is the last day of the quarter, YYYY-MM-DD.
func (q Quarter) End() string { return q.p.end.String() }

// Number is which quarter of the company's year it is.
func (q Quarter) Number() int { return q.p.quarter }

// Is reports whether this is the quarter asked about. Any is, if none was named.
func (q Quarter) Is(w Wanted) bool {
	named := func(year, quarter int) bool {
		return (w.Year == 0 || w.Year == year) && (w.Quarter == 0 || w.Quarter == quarter)
	}
	if w.Calendar && !w.Fiscal || q.p.year == 0 {
		return named(q.p.calendar())
	}
	return named(q.p.fiscal())
}

// NewestQuarter is the newest quarter that has figures.
func (f *Facts) NewestQuarter() (Quarter, bool) {
	p, ok := f.first(func(p period) bool { return p.quarter > 0 })
	if !ok {
		return Quarter{}, false
	}
	return f.QuarterEnding(p.end.String())
}

// QuarterEnding finds a quarter that has figures by its last day.
func (f *Facts) QuarterEnding(day string) (Quarter, bool) {
	end, ok := parseDay(day)
	if !ok {
		return Quarter{}, false
	}
	p, ok := f.first(func(p period) bool { return p.quarter > 0 && near(p.end, end) })
	if !ok {
		return Quarter{}, false
	}
	before, ok := f.yearBefore(p)
	return Quarter{p, before}, ok
}

// yearBefore finds the same quarter or year of the year before.
func (f *Facts) yearBefore(p period) (period, bool) {
	return f.first(func(b period) bool {
		gap := p.end - b.end
		return b.quarter == p.quarter && gap >= minYear && gap <= maxYear
	})
}

// dateInText finds dates written the American way.
var dateInText = regexp.MustCompile(`\b(January|February|March|April|May|June|July|August|September|October|November|December) (\d{1,2}), ?(\d{4})\b`)

var endedInText = regexp.MustCompile(`(?i:\b(?:ended|ending)\s+(?:on\s+)?)` + dateInText.String())

// NextQuarter is a quarter after the newest one with figures, if this text, filed on
// this day, is about it. The text must name the quarter's last day. Usually it is the
// very next one, but for some companies the SEC's data is several quarters behind.
func (f *Facts) NextQuarter(text, filed string) (Quarter, bool) {
	last, ok := f.first(func(p period) bool { return p.quarter > 0 })
	by, dated := parseDay(filed)
	if !ok || !dated || last.year == 0 {
		return Quarter{}, false
	}
	var best day
	var before period
	var bestOff int
	count := func(found []string) {
		seen := map[day]int{}
		for _, m := range found {
			m = dateInText.FindString(m)
			at, err := time.Parse("January 2, 2006", strings.Replace(strings.Replace(m, ", ", ",", 1), ",", ", ", 1))
			if err != nil {
				continue
			}
			d := dayOf(at)
			if d >= by || d-last.end < minQuarter {
				continue
			}
			// 52 or 53 weeks later, or the same date.
			yearAgo, ok := f.first(func(b period) bool { return b.quarter > 0 && d-b.end >= 364-slack && d-b.end <= 371+slack })
			if !ok {
				continue
			}
			seen[d]++
			// A quarter's last day is a year after another's. The day of the
			// announcement rarely is.
			gap := int(d - yearAgo.end)
			off := max(1, min(abs(gap-365), abs(gap-371)))
			if n := seen[d]; best == noDay || n > seen[best] || n == seen[best] && (off < bestOff || off == bestOff && d > best) {
				best, before, bestOff = d, yearAgo, off
			}
		}
	}
	// "Quarter ended September 30, 2026" is surer than the date at the top.
	if count(endedInText.FindAllString(text, -1)); best == noDay {
		count(dateInText.FindAllString(text, -1))
	}
	if best == noDay {
		return Quarter{}, false
	}
	p := period{start: best - (before.end - before.start), end: best, quarter: before.quarter, year: before.year + 1}
	if before.year == 0 {
		p.year = 0
	}
	if isQuarter(int(best - last.end)) { // so what this year had before it is known
		p.start, p.yearStart, p.prevEnd = last.end+1, last.yearStart, last.end
		if last.quarter == 4 {
			p.yearStart, p.prevEnd = last.end+1, noDay
		}
	}
	return Quarter{p, before}, true
}

// row is a line of a table: a name, then numbers.
type row struct {
	label      string
	cells      []cell
	doubtful   bool // a first number that may be a footnote
	recast     bool // under a heading that compares two versions of the same time
	start, end int
}

type cell struct {
	value    *big.Rat
	decimals int
	digits   int // without leading zeros
}

var (
	cellRE  = regexp.MustCompile(`[—–]|\(?\s*(?:-\$?\s?\(?|\$\s*\(?\s*-?|\(?\s*-?)(?:\d{1,3}(?:,\d{3})+|\d+)?(?:\.\d+)?\s*\)?\s*%?`)
	numRE   = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?|\.\d+`)
	yearRE  = regexp.MustCompile(`^(?:19|20)\d\d$`)
	minusRE = regexp.MustCompile(`(?:^|[\s($])[−–]\$?\s?[\d.]`) // a minus sign other than the keyboard's
	dashRE  = regexp.MustCompile(`(?:^|\s)-\s\$?\s?[\d.]`)      // a minus sign, or a dash after the name?
	markRE  = regexp.MustCompile(`^\(\d\)$`)
	letters = regexp.MustCompile(`[A-Za-z]`)
	middle  = regexp.MustCompile(`^([$(—–]?[ $(]*\d[^A-Za-z]*)([A-Za-z][^\d$]*?)([$(—–][^A-Za-z]*|\d[^A-Za-z]*)$`)
	unseen  = regexp.MustCompile(`[\x{200B}\x{FEFF}\x{00A0}\x{2009}]`) // spaces that look like nothing, which some put in tables
	noteRE  = regexp.MustCompile(`\((?:[a-z]{1,2}|\d[a-z])\)|\*+`)
)

// mostCells keeps odd files from taking long. Real tables have fewer.
const mostCells = 12

// readRow splits a line. It fails on prose, where words stand between numbers.
func readRow(line string, at int) (row, bool) {
	r := row{start: at, end: at + len(line)}
	if len(line) > 400 {
		return r, false
	}
	first := -1
	blank := func(s string) string { return strings.Repeat(" ", len(s)) } // so that places don't move
	line = noteRE.ReplaceAllStringFunc(unseen.ReplaceAllStringFunc(line, blank), blank)
	line = minusRE.ReplaceAllStringFunc(line, func(s string) string {
		return strings.NewReplacer("−", "  -", "–", "  -").Replace(s)
	})
	if dashRE.MatchString(line) {
		return r, false
	}
	name := ""
	if m := middle.FindStringSubmatch(line); m != nil { // some put the name between the columns
		name, line = m[2], m[1]+" "+m[3]
	}
	for _, m := range cellRE.FindAllStringIndex(line, -1) {
		s := strings.TrimSpace(line[m[0]:m[1]])
		dash := s == "—" || s == "–"
		number := numRE.FindString(s)
		if number == "" && !dash {
			continue
		}
		// The name may have numbers: "Class A", "Level 3 assets", "401(k)".
		if m[1] < len(line) && letters.MatchString(line[m[1]:]) {
			continue
		}
		if first < 0 {
			first = m[0]
		}
		switch {
		case strings.HasSuffix(s, "%"):
			continue
		case dash:
			r.cells = append(r.cells, cell{value: new(big.Rat)})
			continue
		case len(r.cells) == 0 && markRE.MatchString(s):
			r.doubtful = true
			continue
		}
		if yearRE.MatchString(number) { // "Net income, third quarter 2025"
			return r, false
		}
		v, ok := new(big.Rat).SetString(strings.ReplaceAll(number, ",", ""))
		if !ok {
			return r, false
		}
		if strings.ContainsAny(s, "(-") {
			v.Neg(v)
		}
		c := cell{value: v, digits: len(strings.TrimLeft(strings.NewReplacer(",", "", ".", "").Replace(number), "0"))}
		if _, after, ok := strings.Cut(number, "."); ok {
			c.decimals = len(after)
		}
		r.cells = append(r.cells, c)
	}
	if first < 0 {
		return r, false
	}
	r.label = strings.ToLower(strings.TrimSpace(line[:first]))
	if name != "" {
		r.label = strings.ToLower(strings.TrimSpace(name))
	}
	return r, len(r.cells) >= 2 && len(r.cells) <= mostCells
}

// is reports whether the cell shows this amount, rounded as the table rounds.
func (c cell) is(amount *big.Rat, scale int64) bool {
	if amount == nil || c.digits == 0 {
		return false
	}
	half := big.NewRat(scale, 2)
	for range c.decimals {
		half.Quo(half, big.NewRat(10, 1))
	}
	gap := new(big.Rat).Sub(new(big.Rat).Mul(c.value, big.NewRat(scale, 1)), amount)
	return gap.Abs(gap).Cmp(half) <= 0
}

// rowNames are the words one of which a row must have, by metric. skipRE marks
// numbers that a company worked out its own way.
var (
	rowNames = map[string]*regexp.Regexp{
		"revenue":          regexp.MustCompile(`revenue|sales`),
		"net_income":       regexp.MustCompile(`net (?:\(?loss\)? )?(?:income|earnings|loss|\(loss\))|profit|earnings attributable`),
		"operating_income": regexp.MustCompile(`operating (?:income|profit|loss|earnings|\(loss\))|(?:income|earnings|profit|loss|\(loss\)) from operations`),
		"eps":              regexp.MustCompile(`dilut`),
		"gross_profit":     regexp.MustCompile(`gross (?:profit|margin)`),
	}
	skipRE       = regexp.MustCompile(`non-gaap|adjusted|constant|pro forma|managed|organic|core|excluding|comparable|underlying|normali[sz]ed|before special|special items|cost of|as a percentage|segment`)
	discontinued = regexp.MustCompile(`(?i)discontinued operations?`)
	perRE        = regexp.MustCompile(`per (?:common |ordinary |diluted )*share|per share|\beps\b`)
	commonRE     = regexp.MustCompile(`(?:available|applicable|attributable) to common`)
	recastRE     = regexp.MustCompile(`\bas (?:previously |originally )?(?:reported|recast|restated|revised|adjusted)\b|\brecast\b|\brestated\b`)
	sharesRE     = regexp.MustCompile(`shares outstanding|weighted|average|number of shares|shares used`)
)

// Reads are the metrics that can be read from an announcement.
func Reads(metric string) bool { return rowNames[metric] != nil }

// known is what the figures already say about a quarter and the ones before it.
type known struct {
	yearAgo   *big.Rat   // the same quarter a year earlier
	between   []*big.Rat // the three quarters after that
	hole      bool       // some of those aren't known
	soFar     *big.Rat   // this year up to the quarter before
	toDate    *big.Rat   // the year to date a year earlier; for a fourth quarter, that whole year
	older     []*big.Rat // totals from before, which can't be the new number
	thisYear  *big.Rat   // for a fourth quarter, this whole year, if it is reported
	now       *big.Rat   // the quarter itself, if its report is out
	workedOut bool       // now or yearAgo is a year's total minus nine months, both rounded
}

func (f *Facts) known(m metric, t tagName, unit string, q Quarter) known {
	var k known
	facts := f.tags[t.name][unit]
	get := func(p period) *big.Rat {
		if a, ok := f.amount(facts, m.kind, t.name, p); ok {
			k.workedOut = k.workedOut || a.formula != "" && (p.end == q.p.end || p.end == q.yearAgo.end)
			return a.value
		}
		return nil
	}
	total := func(from, to day) *big.Rat {
		if from == noDay || to == noDay {
			return nil
		}
		if a, ok := single(f.between(facts, from, to)); ok {
			return a.value
		}
		return nil
	}
	k.yearAgo, k.now = get(q.yearAgo), get(q.p)
	for _, p := range f.periods {
		if p.quarter != 0 && p.end > q.yearAgo.end+slack && p.end < q.p.end-slack {
			k.between = append(k.between, get(p))
		}
	}
	k.hole = len(k.between) != 3
	if q.p.quarter > 1 {
		k.soFar = total(q.p.yearStart, q.p.prevEnd)
		k.toDate = total(q.yearAgo.yearStart, q.yearAgo.end)
	}
	for _, v := range []*big.Rat{k.toDate, k.soFar} {
		if v != nil {
			k.older = append(k.older, v)
		}
	}
	for _, p := range f.periods {
		if p.quarter == 0 && p.end < q.p.start && p.end > q.yearAgo.end-maxYear {
			if v := get(p); v != nil {
				k.older = append(k.older, v)
			}
		}
	}
	if q.p.quarter == 4 {
		k.thisYear = total(q.p.yearStart, q.p.end)
	}
	return k
}

// reading is one row's answer. A lower rank is surer.
type reading struct {
	now, before int // places in the row
	scale       int64
	rank        int
	row         row
}

const (
	addsUp     = iota // the year to date is what was known before plus this
	everything        // every number in the row is accounted for
	likely            // the usual two columns, and others beside them
	forCommon         // profit after preferred dividends, if there is no other
)

func (r reading) amount() *big.Rat { return r.row.cells[r.now].times(r.scale) }

func (c cell) times(scale int64) *big.Rat { return new(big.Rat).Mul(c.value, big.NewRat(scale, 1)) }

// layout is where a table keeps the new quarter and the one a year before.
type layout struct {
	cells, now, before int
	scale              int64
	at                 int // where the row is
}

// Announced reads one metric for a quarter from the text of an announcement.
func (f *Facts) Announced(metric string, q Quarter, text string) (Announced, bool) {
	m, ok := metricByID(metric)
	if !ok || rowNames[metric] == nil {
		return Announced{}, false
	}
	var layouts []layout
	for _, id := range []string{"net_income", "revenue"} {
		if id == metric {
			continue
		}
		other, _ := metricByID(id)
		if r, ok := f.announced(other, q, text, nil); ok && (r.rank <= everything || r.rank == likely && len(r.row.cells) == 2) {
			layouts = append(layouts, layout{len(r.row.cells), r.now, r.before, r.scale, r.row.start})
		}
	}
	best, ok := f.announced(m, q, text, layouts)
	if !ok {
		return Announced{}, false
	}
	label, unit := m.label, "USD"
	if m.kind == perShare {
		label, unit = label+", diluted", "USD/shares"
	}
	value, before := decimal(best.amount()), decimal(best.row.cells[best.before].times(best.scale))
	return Announced{
		Figure: Figure{Before: &Before{Value: before, End: q.yearAgo.end.String(), Change: change(before, value)},
			Metric: m.id, Label: label, Value: value, Unit: unit, Basis: "announced",
			Period: Span{Start: q.p.start.String(), End: q.p.end.String(), Fiscal: name(q.p.fiscal()), Calendar: name(q.p.calendar())}},
		Start: best.row.start, End: best.row.end,
	}, true
}

func (f *Facts) announced(m metric, q Quarter, text string, layouts []layout) (reading, bool) {
	unit, scales := "USD", []int64{1_000_000, 1000, 1}
	if m.kind == perShare {
		unit, scales = "USD/shares", []int64{1}
	}
	rows := rowsFor(m, text)
	for _, t := range m.tags {
		k := f.known(m, t, unit, q)
		var found []reading
		unread := false // a row has last year's number, but not clearly the new one
		for _, r := range rows {
			before, shown := len(found), false
			for _, scale := range scales {
				if got, ok := k.read(m, r, scale, layouts); ok {
					if commonRE.MatchString(r.label) {
						got.rank = forCommon
					}
					found = append(found, got)
					break
				}
				shown = shown || shows(r, k.yearAgo, scale)
			}
			unread = unread || shown && len(found) == before
		}
		if len(found) == 0 {
			// The next tag means something else, such as profit including what belongs
			// to minority owners.
			if k.yearAgo != nil {
				return reading{}, false
			}
			continue
		}
		best := slices.MinFunc(found, func(a, b reading) int { return a.rank - b.rank })
		for _, x := range found {
			if x.rank == best.rank && x.amount().Cmp(best.amount()) != 0 {
				return reading{}, false // two equally good rows disagree
			}
		}
		// Two numbers alone may be last year's told two ways, before and after a change.
		// Then the new one is in the rows that weren't clear, and this one isn't.
		if unread && best.rank == likely && len(best.row.cells) == 2 && !slices.ContainsFunc(rows, func(r row) bool {
			return len(r.cells) > 2 && shows(r, best.amount(), best.scale)
		}) {
			return reading{}, false
		}
		return best, true
	}
	if m.kind != perShare {
		return reading{}, false // a company without this figure may still give it for its parts
	}
	return byColumn(rows, layouts, f.known(m, m.tags[0], unit, q))
}

// byColumn reads earnings per share whose value a year ago isn't known, from the same
// table and columns as a number that was recognized.
func byColumn(rows []row, layouts []layout, k known) (best reading, ok bool) {
	for _, l := range layouts {
		for _, r := range rows {
			if len(r.cells) != l.cells || r.doubtful || abs(r.start-l.at) > 3000 || r.cells[l.now].digits == 0 ||
				r.recast || r.cells[l.before].is(k.toDate, 1) || r.cells[l.now].is(k.thisYear, 1) { // or it is for the whole year
				continue
			}
			got := reading{now: l.now, before: l.before, scale: 1, rank: likely, row: r}
			if ok && got.amount().Cmp(best.amount()) != 0 {
				return reading{}, false
			}
			best, ok = got, true
		}
	}
	return best, ok
}

func abs(n int) int { return max(n, -n) }

// rowsFor finds the rows with a metric's name.
func rowsFor(m metric, text string) (rows []row) {
	sinceRecast := 99               // lines since a heading that says the numbers were changed later
	sinceShares, sincePer := 99, 99 // lines since a heading about shares, or per share
	diluted := false                // the line before is a heading for diluted earnings per share
	// A company that is selling a part of itself gives its profit with and without it.
	// The one without is not the total.
	selling := discontinued.MatchString(text)
	at := 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		start := at
		at += len(line)
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		sinceShares, sincePer, sinceRecast = sinceShares+1, sincePer+1, sinceRecast+1
		if len(line) < 150 && !strings.HasSuffix(line, ".") && recastRE.MatchString(low) {
			sinceRecast = 0
		}
		if sharesRE.MatchString(low) {
			sinceShares = 0 // "shares used in per share calculations" too
		} else if perRE.MatchString(low) {
			sincePer = 0
		}
		if m.kind != perShare && !rowNames[m.id].MatchString(low) {
			continue
		}
		r, ok := readRow(line, start)
		r.recast = sinceRecast < 15
		// Visa gives one for each class of its shares, and class A is the one traded.
		if classA := diluted && strings.HasPrefix(low, "class a common stock"); classA && ok && m.kind == perShare {
			r.label = "diluted, " + r.label
		}
		diluted = !ok && strings.Contains(low, "diluted") && perRE.MatchString(low)
		if !ok || !rowNames[m.id].MatchString(r.label) || skipRE.MatchString(r.label) ||
			selling && m.id != "revenue" && strings.Contains(r.label, "continuing") {
			continue
		}
		if m.kind == perShare {
			// "Diluted" stands under both the amount and the number of shares.
			if sincePer > 4 || sinceShares < sincePer {
				continue
			}
		} else if perRE.MatchString(r.label) {
			continue
		}
		rows = append(rows, r)
	}
	return rows
}

// read finds the quarter's number in a row by the ones that are known.
func (k known) read(m metric, r row, scale int64, layouts []layout) (reading, bool) {
	if got, ok := k.readNew(m, r, scale, layouts); ok {
		return got, true
	}
	return k.readReported(m, r, scale)
}

// readNew needs only what was known before the announcement.
func (k known) readNew(m metric, r row, scale int64, layouts []layout) (reading, bool) {
	cells := r.cells
	got := reading{scale: scale, row: r}
	fewest := 3 // digits; shorter numbers match by chance
	if m.kind == perShare {
		fewest = 2
	}
	find := func(amount *big.Rat) int {
		return slices.IndexFunc(cells, func(c cell) bool { return c.digits >= fewest && c.is(amount, scale) })
	}
	i := find(k.yearAgo)
	if i < 0 {
		if k.yearAgo == nil && m.kind == perShare {
			return k.readYearEnd(r, scale)
		}
		return got, false
	}
	got.before = i

	if m.kind != perShare && k.soFar != nil && find(k.toDate) >= 0 {
		pairs := 0
		for a := range cells {
			for b := range cells {
				if a != b && a != i && b != i && k.addsUp(cells[a], cells[b], scale) && alike(m, cells[a], cells[i]) {
					if pairs == 0 || cells[a].value.Cmp(cells[got.now].value) != 0 {
						pairs++
					}
					got.now, got.rank = a, addsUp
				}
			}
		}
		if pairs == 1 {
			return got, true
		}
	}
	for _, l := range layouts {
		if m.kind == perShare && l.cells == len(cells) && l.before == i && alike(m, cells[l.now], cells[i]) {
			got.now, got.rank = l.now, everything
			return got, true
		}
	}
	if r.doubtful || r.recast {
		return got, false
	}

	// Without that, the new number is beside last year's, or the quarters between
	// them are all known. On its other side nothing may be left unexplained.
	for _, by := range []int{-1, 1} {
		j := i + by
		var passed *big.Rat
		steps := 0
		for j >= 0 && j < len(cells) {
			at := slices.IndexFunc(k.between, func(v *big.Rat) bool { return cells[j].is(v, scale) })
			if at < 0 {
				break
			}
			passed = k.between[at]
			steps++
			j += by
		}
		if j < 0 || j >= len(cells) {
			continue
		}
		// k.between is newest first, and the newest stands next to the new one. Either
		// it stands there alone or all three do: with two, the row may be this year's
		// quarters and their total.
		if passed != nil && (k.hole || passed != k.between[0] || steps == 2) || !alike(m, cells[j], cells[i]) {
			return got, false
		}
		if slices.ContainsFunc(k.older, func(v *big.Rat) bool { return cells[j].is(v, scale) }) {
			return got, false
		}
		// Three years, the oldest first, look like the new number, last year's and a third.
		if by < 0 && len(cells) == 3 && i == 1 && !isChange(cells[2], cells[0], cells[1]) &&
			!slices.ContainsFunc(k.between, func(v *big.Rat) bool { return cells[2].is(v, scale) }) {
			return got, false
		}
		if edge := j + by; edge >= 0 && edge < len(cells) {
			// Two years of quarters, the older first: 2025 and 2026, then the totals.
			if by < 0 || !(len(cells) == 4 && i == 0 && j == 1 && m.kind == perShare && cells[2].is(k.toDate, scale)) {
				if by < 0 || len(cells) != 3 || !isChange(cells[2], cells[1], cells[0]) {
					return got, false
				}
			}
		}
		if len(cells) > 3 && passed == nil && !k.fits(cells, i, j, scale) {
			return got, false
		}
		got.now = j
		switch {
		case passed != nil || len(cells) == 3 && isChange(cells[2], cells[0], cells[1]):
			got.rank = everything
		case k.toDate != nil && find(k.toDate) == i+2:
			got.rank = everything
		case len(cells) <= 4:
			got.rank = likely
		default:
			return got, false
		}
		return got, true
	}
	return got, false
}

// fits checks a row of two years' quarters and their totals, whichever comes first.
// A table by division can have last year's number in it by chance.
func (k known) fits(cells []cell, before, now int, scale int64) bool {
	if k.toDate == nil { // a first quarter has no other total
		return !k.hole
	}
	if k.soFar == nil || len(cells) != 4 {
		return false
	}
	total := slices.IndexFunc(cells, func(c cell) bool { return c.digits > 0 && c.is(k.toDate, scale) })
	if total < 2 {
		return false
	}
	return k.nearly(cells[now], cells[5-total], scale)
}

// nearly reports whether the year so far and this quarter come close to a total.
// Earnings per share don't add up exactly, because the number of shares moves.
func (k known) nearly(quarter, total cell, scale int64) bool {
	gap := new(big.Rat).Add(k.soFar, quarter.times(scale))
	gap.Sub(gap, total.times(scale))
	most := new(big.Rat).Abs(total.times(scale))
	most.Mul(most, big.NewRat(2, 100)).Add(most, big.NewRat(3*scale, 100))
	return gap.Abs(gap).Cmp(most) <= 0
}

// shows reports whether a row has an amount.
func shows(r row, amount *big.Rat, scale int64) bool {
	return !r.recast && slices.ContainsFunc(r.cells, func(c cell) bool { return c.digits >= 3 && c.is(amount, scale) })
}

// isChange reports whether c is how much a number changed, as a percentage without
// its sign or as an amount.
func isChange(c, now, before cell) bool {
	gap := new(big.Rat).Sub(now.value, before.value)
	if d := new(big.Rat).Sub(gap, c.value); c.decimals == now.decimals && d.Abs(d).Cmp(big.NewRat(1, 1)) <= 0 && c.digits > 0 && gap.Sign() != 0 && now.decimals == 0 {
		return true
	}
	if now.decimals > 0 && c.decimals == now.decimals { // in dollars, not percent
		return c.digits > 0 && gap.Abs(gap).Cmp(new(big.Rat).Abs(c.value)) == 0
	}
	if before.value.Sign() <= 0 || c.digits == 0 {
		return false
	}
	percent := gap.Quo(gap, before.value)
	percent.Mul(percent, big.NewRat(100, 1)).Sub(percent, c.value)
	most := big.NewRat(3, 2)
	if c.decimals > 0 {
		most = big.NewRat(1, 2)
	}
	if now.decimals > 0 { // amounts per share are too short to say more
		most = big.NewRat(2, 1)
	}
	return percent.Abs(percent).Cmp(most) <= 0
}

// addsUp reports whether total is the year so far plus this quarter.
func (k known) addsUp(quarter, total cell, scale int64) bool {
	if quarter.digits == 0 || total.digits == 0 {
		return false
	}
	gap := new(big.Rat).Add(k.soFar, quarter.times(scale))
	gap.Sub(gap, total.times(scale))
	most := big.NewRat(2*scale, 1) // each is rounded
	for range quarter.decimals {
		most.Quo(most, big.NewRat(10, 1))
	}
	return gap.Abs(gap).Cmp(most) <= 0
}

// readYearEnd is for earnings per share in a fourth quarter, which no report gives
// alone. The row is recognized by last year's total.
func (k known) readYearEnd(r row, scale int64) (reading, bool) {
	cells := r.cells
	got := reading{now: 0, before: 1, scale: scale, rank: everything, row: r}
	if k.toDate == nil || k.soFar == nil || len(cells) != 4 || r.doubtful {
		return got, false
	}
	year := 2
	switch {
	case cells[3].is(k.toDate, scale):
	case cells[2].is(k.toDate, scale):
		got.now, got.before, year = 1, 0, 3
	default:
		return got, false
	}
	if k.thisYear != nil && !cells[year].is(k.thisYear, scale) {
		return got, false
	}
	return got, k.nearly(cells[got.now], cells[year], scale)
}

// readReported is for a quarter whose report is already out, so that both numbers are
// known. Side by side in a row, they are the surest sign. A fourth quarter is a year's
// total minus nine months. Those are rounded, so its last digit can differ from what
// the company says.
func (k known) readReported(m metric, r row, scale int64) (got reading, ok bool) {
	if k.now == nil || k.yearAgo == nil || r.doubtful || r.recast {
		return got, false
	}
	shows := func(c cell, amount *big.Rat) bool {
		return c.digits >= 3 && c.is(amount, scale) || k.workedOut && c.nearly(amount, scale)
	}
	for i := range len(r.cells) - 1 {
		for _, at := range [][2]int{{i, i + 1}, {i + 1, i}} { // the new quarter first, or last
			a, b := r.cells[at[0]], r.cells[at[1]]
			if !shows(a, k.now) || !shows(b, k.yearAgo) || !alike(m, a, b) {
				continue
			}
			if ok {
				return got, false
			}
			got, ok = reading{now: at[0], before: at[1], scale: scale, rank: everything, row: r}, true
			if len(r.cells) > 3 { // a plainer row shows better where the columns are
				got.rank = likely
			}
		}
	}
	return got, ok
}

// nearly is like is, but the last digit may be one off.
func (c cell) nearly(amount *big.Rat, scale int64) bool {
	if c.digits < 4 {
		return false
	}
	one := big.NewRat(1, 1)
	for range c.decimals {
		one.Quo(one, big.NewRat(10, 1))
	}
	for _, off := range []*big.Rat{new(big.Rat), one, new(big.Rat).Neg(one)} {
		if (cell{value: new(big.Rat).Add(c.value, off), decimals: c.decimals, digits: c.digits}).is(amount, scale) {
			return true
		}
	}
	return false
}

// alike refuses a neighbour that can't be the same kind of number, such as the
// earnings per share beside the earnings.
func alike(m metric, a, b cell) bool {
	if a.digits == 0 || a.decimals != b.decimals {
		return false
	}
	most := big.NewRat(100, 1)
	if m.id == "revenue" {
		most = big.NewRat(10, 1)
	}
	x, y := new(big.Rat).Abs(a.value), new(big.Rat).Abs(b.value)
	return new(big.Rat).Mul(y, most).Cmp(x) >= 0 && new(big.Rat).Mul(x, most).Cmp(y) >= 0
}
