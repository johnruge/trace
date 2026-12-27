package figures

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
)

// Facts are one company's figures. They never change after Read, so several
// searches can share them.
type Facts struct {
	cik     int64
	filings []filing
	tags    map[string]map[string][]fact // by tag, then unit
	periods []period                     // newest first
	newest  int                          // the filing with the newest period, or -1
}

type filing struct {
	savedFiling
	filed day
	own   day // the end of the period the report is about
}

type fact struct {
	start, end day // start is noDay for a balance
	value      *big.Rat
	filing     int
}

func (f fact) days() int { return int(f.end-f.start) + 1 }

// period is one quarter or one year of the company's own calendar.
type period struct {
	start, end day
	quarter    int // 0 for a whole year
	// These three are missing if the quarter doesn't belong to a known fiscal year.
	year      int
	yearStart day
	prevEnd   day // the end of the quarter before, in the same year
}

const (
	minQuarter, maxQuarter = 75, 120 // days; some retailers have a 16-week quarter
	minYear, maxYear       = 350, 380
	slack                  = 3 // some filings start a period a day or two off
)

func near(a, b day) bool { return a-b <= slack && b-a <= slack }

func isQuarter(days int) bool { return days >= minQuarter && days <= maxQuarter }
func isYear(days int) bool    { return days >= minYear && days <= maxYear }

// Read loads what Trim made.
func Read(trimmed []byte) (*Facts, error) {
	var in saved
	if err := json.Unmarshal(trimmed, &in); err != nil {
		return nil, fmt.Errorf("figures: read saved facts: %w", err)
	}
	f := &Facts{cik: in.CIK, tags: map[string]map[string][]fact{}, newest: -1}
	for _, row := range in.Filings {
		filed, ok := parseDay(row.Filed)
		if !ok || !accessionShape.MatchString(row.Accession) {
			return nil, fmt.Errorf("figures: read saved facts: bad filing")
		}
		f.filings = append(f.filings, filing{savedFiling: row, filed: filed})
	}
	for tag, units := range in.Tags {
		f.tags[tag] = map[string][]fact{}
		for unit, rows := range units {
			for _, row := range rows {
				loaded, ok := f.load(row)
				if !ok {
					return nil, fmt.Errorf("figures: read saved facts: bad fact for %s", tag)
				}
				f.tags[tag][unit] = append(f.tags[tag][unit], loaded)
			}
		}
	}
	f.findPeriods()
	return f, nil
}

func (f *Facts) load(row savedFact) (fact, bool) {
	if row.Filing < 0 || row.Filing >= len(f.filings) || !numberShape.MatchString(row.Value) {
		return fact{}, false
	}
	value, ok := new(big.Rat).SetString(row.Value)
	end, ok2 := parseDay(row.End)
	start, ok3 := noDay, true
	if row.Start != "" {
		start, ok3 = parseDay(row.Start)
	}
	return fact{start, end, value, row.Filing}, ok && ok2 && ok3
}

type span struct{ start, end day }

func (s span) days() int { return int(s.end-s.start) + 1 }

// findPeriods works out the company's own calendar from the dates in its reports.
func (f *Facts) findPeriods() {
	spans := map[span]int{} // how many facts cover each one
	annual := map[span]int{}
	for _, tag := range anchors {
		for _, facts := range f.tags[tag] {
			for _, x := range facts {
				s := span{x.start, x.end}
				if x.start == noDay || s.days() < minQuarter || s.days() > maxYear {
					continue
				}
				spans[s]++
				from := &f.filings[x.filing]
				from.own = max(from.own, x.end)
				// A 10-Q may also show the last twelve months, which isn't a fiscal year.
				if isYear(s.days()) && annualForm(from.Form) {
					annual[s]++
				}
			}
		}
	}
	for i, from := range f.filings {
		if from.own == noDay {
			continue
		}
		if f.newest < 0 || from.own > f.filings[f.newest].own ||
			from.own == f.filings[f.newest].own && from.filed < f.filings[f.newest].filed {
			f.newest = i
		}
	}

	years := fiscalYears(annual)
	shift := f.yearShift()
	for _, y := range years {
		label := yearOf(y.end) + shift
		f.periods = append(f.periods, period{start: y.start, end: y.end, year: label, yearStart: y.start})
		f.addQuarters(y, label, 4, spans)
	}
	if len(years) > 0 { // the year that has begun but has no annual report yet
		last := years[0]
		open := span{last.end + 1, last.end + maxYear}
		f.addQuarters(open, yearOf(last.end)+shift+1, 3, spans)
	}
	f.addLooseQuarters(spans)
	slices.SortFunc(f.periods, func(a, b period) int {
		return cmp.Or(cmp.Compare(b.end, a.end), cmp.Compare(a.quarter, b.quarter))
	})
}

func annualForm(form string) bool { return form == "10-K" || form == "10-K/A" }

// fiscalYears puts the years in order, newest first, and drops any that overlap.
func fiscalYears(annual map[span]int) []span {
	var years []span
	for _, s := range mostUsed(annual) {
		if len(years) == 0 || s.end < years[len(years)-1].start+slack {
			years = append(years, s)
			continue
		}
		// One mistyped date must not hide the real year that the other facts give.
		last := &years[len(years)-1]
		if last.end-s.end < 20 && annual[s] > annual[*last] {
			*last = s
		}
	}
	return years
}

// mostUsed sorts by the end, newest first, then by how often each span is used.
func mostUsed(spans map[span]int) []span {
	var sorted []span
	for s := range spans {
		sorted = append(sorted, s)
	}
	slices.SortFunc(sorted, func(a, b span) int {
		return cmp.Or(cmp.Compare(b.end, a.end), cmp.Compare(spans[b], spans[a]), cmp.Compare(a.start, b.start))
	})
	return sorted
}

// yearOf is the year a fiscal year mostly belongs to by its end. Ten days are
// taken off because a 52-week year can end in the first days of January.
func yearOf(end day) int { return (end - 10).time().Year() }

// yearShift is what to add to yearOf to get the company's own name for a year. A
// retailer calls the year that ended in January 2026 "2025"; NVIDIA calls it 2026.
// One annual report can have the wrong year typed in, so the last five vote.
func (f *Facts) yearShift() int {
	var reports []filing
	for _, from := range f.filings {
		if annualForm(from.Form) && from.own != noDay && from.Year != 0 {
			reports = append(reports, from)
		}
	}
	slices.SortFunc(reports, func(a, b filing) int { return cmp.Compare(b.own, a.own) })
	votes := map[int]int{}
	best := 0
	for _, r := range reports[:min(5, len(reports))] {
		shift := r.Year - yearOf(r.own)
		if shift < -1 || shift > 1 {
			continue
		}
		votes[shift]++
		if votes[shift] > votes[best] {
			best = shift
		}
	}
	return best
}

// addQuarters finds where each quarter of a year ended. Only periods counted from
// the first day of that year are used, so a company that changed its year doesn't
// get wrong quarter numbers.
func (f *Facts) addQuarters(year span, label, last int, spans map[span]int) {
	var ends [5]day
	var votes [5]int
	for s, n := range spans {
		if !near(s.start, year.start) || s.end >= year.end {
			continue
		}
		q := (s.days()*10 + 456) / 913 // rounded: a quarter is about 91.3 days
		if q < 1 || q > min(last, 3) {
			continue
		}
		if n > votes[q] || n == votes[q] && s.end > ends[q] {
			ends[q], votes[q] = s.end, n
		}
	}
	if last == 4 {
		ends[4] = year.end
	}
	for q := 1; q <= last; q++ {
		if ends[q] == noDay {
			continue
		}
		p := period{start: ends[q] - 90, end: ends[q], quarter: q, year: label, yearStart: year.start}
		if q == 1 {
			p.start = year.start
		} else if ends[q-1] != noDay {
			p.prevEnd = ends[q-1]
			p.start = p.prevEnd + 1
		}
		f.periods = append(f.periods, p)
	}
}

// addLooseQuarters adds quarters that fit no known year, as when a company is new
// to the market or changed its year. They have dates but no fiscal name.
func (f *Facts) addLooseQuarters(spans map[span]int) {
	known := func(end day) bool {
		return slices.ContainsFunc(f.periods, func(p period) bool {
			return p.quarter != 0 && p.end-end < 20 && end-p.end < 20
		})
	}
	for _, s := range mostUsed(spans) {
		if isQuarter(s.days()) && !known(s.end) {
			f.periods = append(f.periods, period{start: s.start, end: s.end, quarter: -1})
		}
	}
	if end := f.newestEnd(); end != noDay && !known(end) {
		f.periods = append(f.periods, period{start: end - 90, end: end, quarter: -1})
	}
}

func (f *Facts) newestEnd() day {
	if f.newest < 0 {
		return noDay
	}
	return f.filings[f.newest].own
}

// calendar is the ordinary year and quarter that hold the middle of the period.
func (p period) calendar() (year, quarter int) {
	middle := (p.start + (p.end-p.start)/2).time()
	if p.quarter == 0 {
		return middle.Year(), 0
	}
	return middle.Year(), (int(middle.Month())-1)/3 + 1
}

// fiscal is the company's own name for the period, or zeros if it isn't known.
func (p period) fiscal() (year, quarter int) {
	if p.year == 0 {
		return 0, 0
	}
	return p.year, p.quarter
}

func name(year, quarter int) string {
	switch {
	case year == 0:
		return ""
	case quarter == 0:
		return fmt.Sprint(year)
	}
	return fmt.Sprintf("Q%d %d", quarter, year)
}
