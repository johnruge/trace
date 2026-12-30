// Package figures finds reported numbers, such as revenue, in the machine-readable
// facts that companies send with their 10-K and 10-Q.
package figures

import (
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
)

type Figure struct {
	Metric string `json:"metric"` // an ID, such as revenue
	Label  string `json:"label"`
	Tag    string `json:"tag"` // the SEC's own name for it
	// Value is text, so that nobody's software rounds it.
	Value         string   `json:"value"`
	Unit          string   `json:"unit"` // USD, USD/shares or shares; another currency by its code
	Period        Span     `json:"period"`
	Basis         string   `json:"basis"`             // reported, calculated, or announced: read from the results announcement, because it isn't in the data from a 10-Q or 10-K
	Formula       string   `json:"formula,omitempty"` // for a calculated figure
	Revised       bool     `json:"revised,omitempty"`
	OriginalValue string   `json:"originalValue,omitempty"`
	Sources       []Source `json:"sources"`
	Before        *Before  `json:"before,omitempty"` // the same time a year earlier
}

// Before is a figure's value a year earlier, by the same tag, so that nobody has
// to ask twice to see if it rose.
type Before struct {
	Value  string `json:"value"`
	End    string `json:"end"`
	Change string `json:"change,omitempty"` // such as +18.8%; missing if either is zero or a loss
}

type Span struct {
	Start    string `json:"start,omitempty"` // missing for a balance on one day
	End      string `json:"end"`
	Fiscal   string `json:"fiscal,omitempty"`   // by the company's year, such as Q4 2025
	Calendar string `json:"calendar,omitempty"` // by the ordinary year
}

type Source struct {
	Accession string `json:"accession"`
	Form      string `json:"form"`
	Filed     string `json:"filed"`
	SourceURL string `json:"sourceUrl"`
}

// Wanted is the time asked about. The zero value means the newest quarter, or for
// a balance the newest date.
type Wanted struct {
	Year, YearTo, Quarter int
	Fiscal, Calendar      bool
	NewestYear            bool
	Quarters              bool   // each quarter of the years, not their totals
	On                    string // for a balance: the day asked about, YYYY-MM-DD
}

type Answer struct {
	Figures     []Figure
	Notes       []string // what to be careful about
	Why         string   // why there is no figure at all
	Note        string   // both, as one text
	Newest      string   // the end of the newest reported period, YYYY-MM-DD
	NewestFiled string   // when that report was filed
	Untagged    bool     // the company never tags this figure, as banks have no operating income
}

const (
	maxFigures = 10
	staleAfter = 200 // days; reports normally come every 90 or so
)

// Answer finds one metric for one time.
func (f *Facts) Answer(metric string, w Wanted, now time.Time) Answer {
	m, ok := metricByID(metric)
	if !ok {
		return none("Trace doesn't know this figure.")
	}
	if f.newest < 0 {
		return none("The SEC's data has no quarterly or annual periods for this company.")
	}
	newest := f.filings[f.newest]
	a := Answer{Newest: newest.own.String(), NewestFiled: newest.Filed}

	periods, notes := f.choose(m, w, dayOf(now))
	var missing []period
	several := w.YearTo != 0 || len(periods) > 2
	for _, p := range periods {
		fig, ok := f.figure(m, p)
		if !ok {
			missing = append(missing, p)
			continue
		}
		if !several {
			fig.Before = f.before(m, p, fig)
		}
		a.Figures = append(a.Figures, fig)
		if m.id == "revenue" {
			also, note := f.otherRevenue(m, p, fig)
			// In a list, a smaller part of each total is only clutter.
			if note != "" && (also != nil || !several) {
				notes = append(notes, note)
			}
			if also != nil && !several {
				a.Figures = append(a.Figures, *also)
			}
		}
	}
	switch {
	case len(missing) > 0 && len(a.Figures) == 0:
		a.Untagged, a.Why = !f.reports(m, missing[0]), f.whyMissing(m, missing[0])
	case len(missing) > 0:
		notes = append(notes, f.whyMissing(m, missing[0]))
	case len(a.Figures) == 0:
		a.Why, notes = strings.Join(notes, " "), nil
	}
	if len(missing) > 1 {
		var ends []string
		for _, p := range missing[1:] {
			ends = append(ends, p.end.words())
		}
		notes = append(notes, m.label+" is also missing for the periods that ended "+strings.Join(ends, ", ")+".")
	}
	notes = append(notes, cautions(m, w, a.Figures)...)
	a.Notes = notes
	a.Note = strings.TrimSpace(strings.Join(notes, " ") + " " + a.Why)
	return a
}

func none(why string) Answer { return Answer{Why: why, Note: why} }

// NewestFiled is when the newest report with figures was filed, YYYY-MM-DD.
func (f *Facts) NewestFiled() string {
	if f.newest < 0 {
		return ""
	}
	return f.filings[f.newest].Filed
}

// QuarterFor is the one quarter that was asked for, if it is one.
func (f *Facts) QuarterFor(w Wanted, now time.Time) (Quarter, bool) {
	m, _ := metricByID("net_income")
	if f.newest < 0 {
		return Quarter{}, false
	}
	periods, _ := f.choose(m, w, dayOf(now))
	if len(periods) != 1 || periods[0].quarter <= 0 {
		return Quarter{}, false
	}
	return f.QuarterEnding(periods[0].end.String())
}

// naming is whose calendar the question means. "Q1" and "2025" are the company's own,
// as in its reports, unless "calendar" was said. guessed is whether nothing was said.
func (f *Facts) naming(w Wanted) (by func(period) (year, quarter int), guessed bool) {
	guessed = !w.Fiscal && !w.Calendar
	_, named := f.first(func(p period) bool { return p.year != 0 })
	if w.Calendar && !w.Fiscal || guessed && !named {
		return period.calendar, guessed
	}
	return period.fiscal, guessed
}

// Meaning is which days one named quarter or year was read as.
type Meaning struct {
	From, To      string
	Year, Quarter int
	Own           bool // the company's own, more than ten days from the ordinary one
	// Other is the period that the same name means by the ordinary calendar, if it
	// is another one and is reported. Its name is the company's own.
	Other *Meaning
}

// Meaning works that out. ok is false if there is no report about it.
func (f *Facts) Meaning(w Wanted) (Meaning, bool) {
	if w.YearTo != 0 || w.Quarters || w.NewestYear || w.Year == 0 && w.Quarter == 0 {
		return Meaning{}, false
	}
	naming, guessed := f.naming(w)
	p, ok := f.first(func(p period) bool {
		year, quarter := naming(p)
		return (w.Year == 0 || year == w.Year) && quarter == w.Quarter && (p.quarter == 0) == (w.Quarter == 0)
	})
	if !ok {
		return Meaning{}, false
	}
	year, quarter := naming(p)
	m := Meaning{From: p.start.String(), To: p.end.String(), Year: year, Quarter: quarter}
	last := time.Date(year, 13, 0, 0, 0, 0, 0, time.UTC)
	if quarter != 0 {
		last = time.Date(year, time.Month(quarter*3+1), 0, 0, 0, 0, 0, time.UTC)
	}
	apart := p.end - dayOf(last)
	m.Own = apart > 10 || apart < -10
	if other, ok := f.find(year, quarter, period.calendar); ok && guessed && other != p {
		year, quarter := other.fiscal()
		m.Other = &Meaning{From: other.start.String(), To: other.end.String(), Year: year, Quarter: quarter}
	}
	return m, true
}

// choose turns the time asked about into periods, with notes about any it can't find.
func (f *Facts) choose(m metric, w Wanted, today day) ([]period, []string) {
	if w.YearTo != 0 && w.Year == 0 {
		w.Year, w.YearTo = w.YearTo, 0
	}
	if w.Quarter < 0 || w.Quarter > 4 {
		return nil, []string{"A year has four quarters."}
	}
	if w.Year == 0 {
		return f.chooseNewest(m, w, today)
	}
	if on, ok := parseDay(w.On); ok && m.kind == balance {
		if p, ok := f.first(func(p period) bool { return p.quarter != 0 && p.end-on <= 7 && on-p.end <= 7 }); ok {
			return []period{p}, nil
		}
	}
	naming, guessed := f.naming(w)
	if w.Quarters && w.Quarter == 0 {
		if found, notes := f.chooseQuarters(w, naming); len(found) > 0 {
			return found, notes
		}
	}
	if w.YearTo != 0 {
		return f.chooseRange(m, w, today, naming)
	}

	if p, ok := f.find(w.Year, w.Quarter, naming); ok {
		return []period{p}, nil
	}
	asked := name(w.Year, w.Quarter)
	if f.isLater(w, naming) {
		// The quarters so far are closer to what was asked than last year's total.
		if w.Quarter == 0 && (m.kind == flow || m.kind == perShare) {
			if so, _ := f.chooseQuarters(w, naming); len(so) > 0 {
				return so, []string{asked + " isn't reported in full yet, so these are its quarters so far."}
			}
		}
		return f.insteadOf(asked, m, w, today)
	}
	// Some periods have no name of the company's own, as after it changed its year.
	if p, ok := f.find(w.Year, w.Quarter, period.calendar); ok && guessed {
		return []period{p}, nil
	}
	return nil, []string{fmt.Sprintf("The SEC's data has no period for this company that matches %s.", asked)}
}

func (f *Facts) chooseNewest(m metric, w Wanted, today day) ([]period, []string) {
	notes := f.staleNote(today)
	switch {
	case w.NewestYear:
		p, ok := f.first(func(p period) bool { return p.quarter == 0 })
		if !ok {
			return nil, append(notes, "The SEC's data has no annual report for this company yet.")
		}
		if today > p.end+53*7 { // the next year is over too; some have 53 weeks
			notes = append(notes, fmt.Sprintf("Fiscal %d isn't reported yet.", p.year+1))
		}
		if w.Quarter == 0 {
			return []period{p}, notes
		}
		w.Year, w.Fiscal, w.Calendar, w.NewestYear = p.year, true, false, false
		found, more := f.choose(m, w, today)
		return found, append(notes, more...)

	case w.Quarter != 0: // "Q3" without a year
		naming, _ := f.naming(w)
		p, ok := f.first(func(p period) bool { _, q := naming(p); return q == w.Quarter })
		if !ok {
			return nil, append(notes, fmt.Sprintf("The SEC's data has no Q%d for this company.", w.Quarter))
		}
		return []period{p}, notes
	}
	p, _ := f.first(func(p period) bool { return p.quarter != 0 })
	return []period{p}, notes
}

// chooseRange gives one period a year, newest first.
func (f *Facts) chooseRange(m metric, w Wanted, today day, naming func(period) (int, int)) ([]period, []string) {
	from, to := max(1900, min(w.Year, w.YearTo)), max(w.Year, w.YearTo)
	last, _, ok := f.latestName(w.Quarter, naming)
	if !ok || from > last {
		w.Year, w.YearTo = from, 0
		return f.choose(m, w, today)
	}
	var notes []string
	if to > last {
		notes = append(notes, fmt.Sprintf("%s isn't reported yet.", name(last+1, w.Quarter)))
		to = last
	}
	if to-from >= maxFigures {
		from = to - maxFigures + 1
		notes = append(notes, fmt.Sprintf("Only the newest %d years are shown.", maxFigures))
	}
	var found []period
	var gaps []string
	for year := to; year >= from; year-- {
		if p, ok := f.find(year, w.Quarter, naming); ok {
			found = append(found, p)
		} else {
			gaps = append(gaps, name(year, w.Quarter))
		}
	}
	if len(gaps) > 0 {
		notes = append(notes, "The SEC's data has no period for "+strings.Join(gaps, ", ")+".")
	}
	return found, notes
}

// chooseQuarters gives every reported quarter of the years, newest first.
func (f *Facts) chooseQuarters(w Wanted, naming func(period) (int, int)) (found []period, notes []string) {
	from, to := w.Year, max(w.Year, w.YearTo)
	for _, p := range f.periods {
		if year, quarter := naming(p); quarter != 0 && year >= from && year <= to {
			found = append(found, p)
		}
	}
	if len(found) > maxFigures {
		found = found[:maxFigures]
		notes = append(notes, fmt.Sprintf("Only the newest %d quarters are shown.", maxFigures))
	}
	return found, notes
}

// Dates returns the first and last day of the company's own year or quarter, or of
// several years. ok is false if a report about it isn't in the data.
func (f *Facts) Dates(year, yearTo, quarter int) (from, to string, ok bool) {
	first, ok := f.find(year, quarter, period.fiscal)
	last, okLast := first, ok
	if yearTo > year {
		last, okLast = f.find(yearTo, quarter, period.fiscal)
	}
	if !ok || !okLast {
		return "", "", false
	}
	return first.start.String(), last.end.String(), true
}

// insteadOf offers the newest report when the asked one doesn't exist yet.
func (f *Facts) insteadOf(asked string, m metric, w Wanted, today day) ([]period, []string) {
	wholeYear := w.Quarter == 0 && (m.kind == flow || m.kind == perShare)
	p, ok := f.first(func(p period) bool { return (p.quarter == 0) == wholeYear })
	if !ok {
		p, _ = f.first(func(p period) bool { return p.quarter != 0 })
	}
	kind := "quarter"
	if p.quarter == 0 {
		kind = "full year"
	}
	note := fmt.Sprintf("%s isn't reported in a 10-K or 10-Q yet. The newest %s, which ended %s, is used instead.", asked, kind, p.end.words())
	return []period{p}, append(f.staleNote(today), note)
}

func (f *Facts) staleNote(today day) []string {
	if end := f.newestEnd(); today-end > staleAfter {
		return []string{fmt.Sprintf("There is no newer quarterly or annual report in this data since the period that ended %s.", end.words())}
	}
	return nil
}

func (f *Facts) first(fits func(period) bool) (period, bool) {
	if i := slices.IndexFunc(f.periods, fits); i >= 0 {
		return f.periods[i], true
	}
	return period{}, false
}

func (f *Facts) find(year, quarter int, naming func(period) (int, int)) (period, bool) {
	return f.first(func(p period) bool {
		y, q := naming(p)
		return y == year && q == quarter && (p.quarter == 0) == (quarter == 0)
	})
}

// latestName is the newest year that has the quarter, or a whole year for 0. It
// also gives the newest quarter of any number.
func (f *Facts) latestName(quarter int, naming func(period) (int, int)) (year, newest int, ok bool) {
	for _, p := range f.periods {
		y, q := naming(p)
		if y == 0 || (p.quarter == 0) != (quarter == 0) {
			continue
		}
		newest = max(newest, y*10+q)
		if q == quarter {
			year, ok = max(year, y), true
		}
	}
	return year, newest, ok
}

// IsLater reports whether the time asked about comes after every report.
func (f *Facts) IsLater(w Wanted) bool {
	naming, _ := f.naming(w)
	return w.Year != 0 && f.isLater(w, naming)
}

func (f *Facts) isLater(w Wanted, naming func(period) (int, int)) bool {
	_, newest, _ := f.latestName(w.Quarter, naming)
	return newest != 0 && w.Year > newest/10 || newest != 0 && w.Year == newest/10 && w.Quarter > newest%10
}

// whyMissing explains a period that exists but has no such number.
func (f *Facts) whyMissing(m metric, p period) string {
	when := "the period that ended " + p.end.words()
	if m.kind == perShare && p.quarter == 4 && f.reports(m, p) {
		note := "Fourth-quarter earnings per share isn't reported separately in this data, and subtracting would give a wrong number. " +
			"The company's results announcement (an 8-K, Item 2.02) from after " + p.end.words() + " should have it."
		year := period{start: p.yearStart, end: p.end, year: p.year, yearStart: p.yearStart}
		if full, ok := f.figure(m, year); ok {
			note += fmt.Sprintf(" The full year, %s to %s, was %s %s (%s).",
				year.start.words(), year.end.words(), full.Value, full.Unit, full.Label)
		}
		return note
	}
	var last day
	longer := false // a longer total ends on the same day
	for _, t := range m.tags {
		for _, facts := range f.tags[t.name] {
			for _, x := range facts {
				last = max(last, x.end)
				longer = longer || x.end == p.end
			}
		}
	}
	note := fmt.Sprintf("%s isn't tagged for %s.", m.label, when)
	switch {
	case last == noDay:
		return m.label + " isn't in the machine-readable data that this company sends to the SEC. Its own statements may still show it."
	case longer:
		return fmt.Sprintf("%s isn't given on its own for %s, and it can't be worked out from this data.", m.label, when)
	}
	return note + " It was last tagged for " + last.words() + ". The company's own statements may still show it."
}

// reports is false if the company hasn't used any of the metric's tags for more than
// a year before the period: banks, for one, have no operating income.
func (f *Facts) reports(m metric, p period) bool {
	for _, t := range m.tags {
		for _, facts := range f.tags[t.name] {
			if slices.ContainsFunc(facts, func(x fact) bool { return x.end > p.end-maxYear-maxQuarter }) {
				return true
			}
		}
	}
	return false
}

func (f *Facts) before(m metric, p period, fig Figure) *Before {
	last, ok := f.yearBefore(p)
	if !ok || m.kind == count { // counts aren't changed for later stock splits
		return nil
	}
	old, ok := f.tagged(m, tagName{name: fig.Tag}, last)
	if !ok || old.Unit != fig.Unit {
		return nil
	}
	// After a stock split or a correction, only numbers from the same report compare.
	if m.kind == perShare && fig.Revised != old.Revised && !slices.ContainsFunc(old.Sources, func(s Source) bool {
		return slices.ContainsFunc(fig.Sources, func(x Source) bool { return x.Accession == s.Accession })
	}) {
		return nil
	}
	return &Before{Value: old.Value, End: old.Period.End, Change: change(old.Value, fig.Value)}
}

// change is the growth in percent, or nothing where a percentage would mislead.
func change(from, to string) string {
	a, ok := new(big.Rat).SetString(from)
	b, ok2 := new(big.Rat).SetString(to)
	if !ok || !ok2 || a.Sign() <= 0 || b.Sign() <= 0 {
		return ""
	}
	percent := new(big.Rat).Sub(b, a)
	percent.Quo(percent, a).Mul(percent, big.NewRat(100, 1))
	s := percent.FloatString(1)
	if s == "-0.0" {
		s = "0.0"
	}
	if percent.Sign() > 0 {
		s = "+" + s
	}
	return s + "%"
}

// cautions are the things to know about figures that were found.
func cautions(m metric, w Wanted, figures []Figure) []string {
	if len(figures) == 0 {
		return nil
	}
	var notes []string
	var currencies []string
	for _, f := range figures {
		if currency, _, _ := strings.Cut(f.Unit, "/"); m.kind != count && !slices.Contains(currencies, currency) {
			currencies = append(currencies, currency)
		}
	}
	switch {
	case len(currencies) > 1:
		notes = append(notes, "Amounts are in different currencies ("+strings.Join(currencies, ", ")+"), so don't compare them.")
	case len(currencies) == 1 && currencies[0] != "USD":
		notes = append(notes, "Amounts are in "+currencies[0]+", not US dollars.")
	}
	revised := slices.ContainsFunc(figures, func(f Figure) bool { return f.Revised })
	switch {
	case m.kind == perShare && w.YearTo != 0:
		notes = append(notes, "Older years may not be adjusted for later stock splits, so don't compare them.")
	case (m.kind == perShare || m.kind == count) && revised:
		notes = append(notes, "A later report changed this number, possibly for a stock split.")
	case revised:
		notes = append(notes, "A later report changed this number.")
	}
	if m.id == "cash" {
		notes = append(notes, "Cash excludes marketable securities.")
	}
	if figures[0].Tag == coverShares {
		notes = append(notes, "Share counts come from the report's cover, dated after the period ended.")
	}
	return append(notes, "Figures are for the whole company, not one product or region.")
}
