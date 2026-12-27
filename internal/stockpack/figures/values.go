package figures

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// amount is a number with where it came from.
type amount struct {
	value, original *big.Rat // original is what was first reported
	start, end      day
	formula         string
	filings         []int
}

// figure finds a metric for a period, trying its tags in order.
func (f *Facts) figure(m metric, p period) (Figure, bool) {
	for _, t := range m.tags {
		if fig, ok := f.tagged(m, t, p); ok {
			return fig, true
		}
	}
	return Figure{}, false
}

func (f *Facts) tagged(m metric, t tagName, p period) (Figure, bool) {
	units := f.tags[t.name]
	for _, unit := range dollarsFirst(units) {
		a, ok := f.amount(units[unit], m.kind, t.name, p)
		if !ok {
			continue
		}
		fig := Figure{
			Metric: m.id, Label: m.label, Tag: t.name, Unit: unit,
			Value: decimal(a.value), Basis: "reported", Period: Span{End: a.end.String()},
		}
		if t.extra != "" {
			fig.Label += ", " + t.extra
		}
		if a.formula != "" {
			fig.Basis, fig.Formula = "calculated", a.formula
		}
		if a.value.Cmp(a.original) != 0 {
			fig.Revised, fig.OriginalValue = true, decimal(a.original)
		}
		if a.start != noDay {
			fig.Period.Start = a.start.String()
		}
		// A cover date falls after the period, so naming the period would mislead.
		if a.end == p.end {
			fig.Period.Fiscal = name(p.fiscal())
			fig.Period.Calendar = name(p.calendar())
			// July to June isn't any ordinary year.
			if p.quarter == 0 && (fig.Period.Calendar == fig.Period.Fiscal || !nearNewYear(p.end)) {
				fig.Period.Calendar = ""
			}
		}
		for _, i := range a.filings {
			fig.Sources = append(fig.Sources, f.source(i))
		}
		return fig, true
	}
	return Figure{}, false
}

func dollarsFirst(units map[string][]fact) []string {
	var names []string
	for unit := range units {
		names = append(names, unit)
	}
	rank := func(unit string) int {
		if strings.HasPrefix(unit, "USD") {
			return 0
		}
		return 1
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a, b))
	})
	return names
}

func (f *Facts) amount(facts []fact, k kind, tag string, p period) (amount, bool) {
	switch {
	case tag == coverShares:
		counts := f.copies(facts, func(x fact) bool { return near(f.filings[x.filing].own, p.end) })
		if len(counts) == 0 {
			return amount{}, false
		}
		// An amended report counts shares on a later day, which isn't a revision.
		newest := counts[len(counts)-1].end
		return single(slices.DeleteFunc(counts, func(x fact) bool { return x.end != newest }))
	case k == balance || k == count:
		return single(f.copies(facts, func(x fact) bool { return x.end == p.end }))
	case p.quarter == 0:
		return single(f.between(facts, p.yearStart, p.end))
	}

	// Several facts can share an end: three months, and the year so far.
	direct := f.copies(facts, func(x fact) bool { return x.end == p.end && isQuarter(x.days()) })
	if len(direct) > 0 {
		start := direct[len(direct)-1].start
		return single(slices.DeleteFunc(direct, func(x fact) bool { return !near(x.start, start) }))
	}
	if k == perShare || p.prevEnd == noDay {
		return amount{}, false // the number of shares changes, so quarters don't add up
	}
	return f.subtract(f.between(facts, p.yearStart, p.end), f.between(facts, p.yearStart, p.prevEnd))
}

// between finds every copy of the number for one period, oldest filing first.
func (f *Facts) between(facts []fact, start, end day) []fact {
	return f.copies(facts, func(x fact) bool { return x.end == end && near(x.start, start) })
}

func (f *Facts) copies(facts []fact, fits func(fact) bool) []fact {
	var found []fact
	for _, x := range facts {
		if fits(x) {
			found = append(found, x)
		}
	}
	slices.SortStableFunc(found, func(a, b fact) int {
		x, y := f.filings[a.filing], f.filings[b.filing]
		return cmp.Or(cmp.Compare(x.filed, y.filed), cmp.Compare(x.Accession, y.Accession))
	})
	return found
}

// single takes the newest copy, and remembers the oldest.
func single(copies []fact) (amount, bool) {
	if len(copies) == 0 {
		return amount{}, false
	}
	first, last := copies[0], copies[len(copies)-1]
	return amount{value: last.value, original: first.value, start: last.start, end: last.end, filings: []int{last.filing}}, true
}

// subtract gets one quarter from two totals that start on the same day.
func (f *Facts) subtract(longer, shorter []fact) (amount, bool) {
	if len(longer) == 0 {
		return amount{}, false
	}
	// The shorter total must be the one known when the longer was filed. A later
	// correction may count things differently.
	known := func(at fact) (fact, bool) {
		for _, x := range slices.Backward(shorter) {
			if f.filings[x.filing].filed <= f.filings[at.filing].filed {
				return x, true
			}
		}
		return fact{}, false
	}
	first, newest := longer[0], longer[len(longer)-1]
	before, ok := known(first)
	if !ok || !isQuarter(int(first.end-before.end)) {
		return amount{}, false
	}
	a, b := first, before
	if now, ok := known(newest); ok && now.value.Cmp(before.value) != 0 {
		// Both totals were revised, so the newer pair belongs together. If only the
		// longer one was, mixing old and new would give a wrong quarter.
		a, b = newest, now
	}
	formula := fmt.Sprintf("%s (%s to %s) minus %s (%s to %s)",
		decimal(a.value), a.start, a.end, decimal(b.value), b.start, b.end)
	if a.filing != newest.filing {
		formula += "; the first total was later changed to " + decimal(newest.value)
	}
	minus := func(x, y fact) *big.Rat { return new(big.Rat).Sub(x.value, y.value) }
	return amount{
		value: minus(a, b), original: minus(first, before),
		start: b.end + 1, end: a.end, filings: []int{a.filing, b.filing},
		formula: formula,
	}, true
}

// otherRevenue compares with revenue from customer contracts. It is often a part
// of the total, but if it is larger then neither is clearly the right one.
func (f *Facts) otherRevenue(m metric, p period, shown Figure) (*Figure, string) {
	if shown.Tag != "Revenues" {
		return nil, ""
	}
	other, ok := f.tagged(m, tagName{contractRevenue, "from customer contracts"}, p)
	if !ok || other.Unit != shown.Unit {
		return nil, ""
	}
	a, ok := new(big.Rat).SetString(shown.Value)
	b, ok2 := new(big.Rat).SetString(other.Value)
	if !ok || !ok2 {
		return nil, ""
	}
	gap := new(big.Rat).Sub(b, a)
	limit := new(big.Rat).Mul(new(big.Rat).Abs(a), big.NewRat(5, 1000))
	switch {
	case gap.Cmp(limit) > 0:
		return &other, fmt.Sprintf("The company tags two different revenues for the period that ended %s, and it isn't clear which is the total: %s or %s %s.",
			p.end.words(), shown.Value, other.Value, shown.Unit)
	case gap.Cmp(new(big.Rat).Neg(limit)) < 0:
		return nil, fmt.Sprintf("Revenue from customer contracts alone was %s %s for the period that ended %s.", other.Value, other.Unit, p.end.words())
	}
	return nil, ""
}

func (f *Facts) source(i int) Source {
	from := f.filings[i]
	return Source{
		Accession: from.Accession, Form: from.Form, Filed: from.Filed,
		SourceURL: fmt.Sprintf("https://www.sec.gov/Archives/edgar/data/%d/%s/%s-index.html",
			f.cik, strings.ReplaceAll(from.Accession, "-", ""), from.Accession),
	}
}

// nearNewYear reports whether a year that ends then is close to an ordinary one.
func nearNewYear(end day) bool {
	d := end.time().YearDay()
	return d <= 46 || d >= 320
}
