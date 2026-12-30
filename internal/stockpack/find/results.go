package find

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/figures"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/passages"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

// figures answers a question about numbers in one reply: each figure with the
// year before, what the results announcement says, and what is missing.
func (s *Service) figures(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q ask.Question, question string, limit int) error {
	facts, err := s.facts(ctx, deadline, savedOnly, r, list, q)
	if err != nil {
		return err
	}
	if facts == nil {
		for _, id := range q.Figures {
			if r.Status != Fetching {
				r.Missing = append(r.Missing, Gap{Figure: id, Label: figures.Label(id), Why: "Trace has no machine-readable figures for this company."})
			}
		}
		return nil
	}
	w := wanted(q)
	newest := w.Year == 0
	r.Searched.Forms = []string{"10-Q", "10-K"}

	// Results are announced in an 8-K, often weeks before the report with the
	// machine-readable figures.
	results := q.Topic == "earnings" || len(q.Figures) > 1
	var news, words *announcement // words is one whose numbers couldn't be read
	var unread []sec.Filing
	latest, announced := newerResults(list, facts)
	announced = announced && (newest || facts.IsLater(w))
	switch oneTime := !w.NewestYear && !w.Quarters && w.YearTo == 0 && (newest || w.Quarter != 0); {
	case !announced:
	case oneTime && q.Form == "" && slices.ContainsFunc(q.Figures, figures.Reads):
		if news, err = s.newer(ctx, deadline, savedOnly, r, *q.Company, list, facts, q.Figures); err != nil {
			return err
		}
		if news != nil {
			if !news.quarter.Is(w) {
				news.leave()
				news = nil
			} else {
				defer news.leave()
				if !slices.ContainsFunc(q.Figures, func(id string) bool { _, ok := news.found[id]; return ok }) {
					news, words = nil, news
				}
			}
		}
		if news == nil && (newest && w.Quarter != 0 && words == nil) { // "Q1", and it was another
			break
		}
		if news == nil {
			unread = append(unread, latest)
			if r.Status == Fetching || r.Code == "busy" {
				r.say("There is a newer filing about results that isn't read yet. The figures here are from the last report before it.")
			} else {
				r.say("There is a newer filing about results, but Trace couldn't read these figures in it. The ones here are from the last report before it.")
			}
		}
	case newest && w.Quarter != 0: // the newest first quarter stays that after the second
	case w.NewestYear && !beforeYearEnd(facts): // no new year in it
	default:
		unread = append(unread, latest)
		r.say("Newer results were announced on " + latest.FilingDate + ", but this is from the last report before that.")
	}

	if news == nil {
		r.explainPeriod(facts, q, w)
	}
	var ends []string // the last days of the quarters that were found
	for _, id := range q.Figures {
		if news != nil && figures.Reads(id) {
			r.addAnnounced(s, id, news, facts.Answer(id, figures.Wanted{}, s.Now()), question)
			continue
		}
		a := facts.Answer(id, w, s.Now())
		if news != nil && len(a.Figures) > 0 {
			r.say(figures.Label(id) + " is from the last report, before the newest results.")
		}
		for _, n := range a.Notes {
			r.say(n)
		}
		for _, f := range a.Figures {
			r.Results = append(r.Results, Result{Kind: "figure", Why: "Reported to the SEC as " + f.Tag, Figure: &f})
			if !slices.Contains(ends, f.Period.End) {
				ends = append(ends, f.Period.End)
			}
		}
		if len(a.Figures) == 0 {
			r.Missing = append(r.Missing, Gap{Figure: id, Label: figures.Label(id), Untagged: a.Untagged, Why: a.Why})
		}
	}

	// A second source for one quarter, and for what the report leaves out.
	if quarter, ok := oneQuarter(facts, ends, w, s.Now()); ok && news == nil && len(unread) == 0 && q.Form == "" && (results || len(r.Missing) > 0) {
		if news, err = s.announcementOf(ctx, deadline, savedOnly, r, *q.Company, list, facts, quarter, q.Figures); err != nil {
			return err
		}
		if news != nil {
			defer news.leave()
			r.confirm(s, news, question)
		}
	}
	if q.Topic == "earnings" && news != nil {
		s.quoteAnnouncement(r, news, question, limit, q.Outlook)
	}
	if slices.ContainsFunc(r.Missing, func(g Gap) bool { return !g.Untagged || everyone[g.Figure] }) && r.Status == Complete && len(r.Results) > 0 {
		r.Status, r.Code = Partial, "figures_missing"
	}
	if len(unread) > 0 {
		if r.Status != Fetching && r.Code != "busy" {
			r.Status, r.Code = Partial, "newer_results"
		}
		if words != nil && q.Topic == "earnings" {
			older := r.Results // what the company just said comes before older numbers
			r.Results = []Result{}
			s.quoteAnnouncement(r, words, question, limit, q.Outlook)
			r.Results = append(r.Results, older...)
			return nil
		}
	}
	return s.addFilings(ctx, r, unread, "Item 2.02; may announce newer results", false)
}

// wanted is the time asked about, for the figures package.
func wanted(q ask.Question) figures.Wanted {
	p := q.Period
	if p == nil {
		return figures.Wanted{NewestYear: q.Form == "10-K"}
	}
	w := figures.Wanted{Year: p.Year, YearTo: p.YearTo, Quarter: p.Quarter, Fiscal: p.Fiscal, Calendar: p.Calendar, Quarters: p.Quarters, On: p.On}
	if p.AnyYear {
		w.Year = 0
	}
	w.NewestYear = p.Newest && p.WholeYear || q.Form == "10-K" && w.Year == 0
	return w
}

// explainPeriod shows the real days of a quarter or year that was asked for by name.
// If the ordinary calendar has another one of that name, it says so and offers it. It
// returns the period, or nil if it isn't known.
func (r *Reply) explainPeriod(facts *figures.Facts, q ask.Question, w figures.Wanted) *ask.Period {
	if q.Period == nil || q.Period.On != "" {
		return nil
	}
	m, ok := facts.Meaning(w)
	if !ok {
		return nil
	}
	exact := q.Period.Is(m.From, m.To, m.Year, m.Own)
	r.Understood.Period = exact
	if m.Other == nil {
		return exact
	}
	year := m.Year // "calendar Q1 2026", but for years the company's own next one
	if m.Quarter == 0 {
		year = m.Other.Year
	}
	if s, ok := q.Instead(year, m.Quarter); ok {
		s.Label += ": " + human(m.Other.From) + " to " + human(m.Other.To)
		r.Suggestions = append(r.Suggestions, s)
	}
	name := fmt.Sprint(m.Year)
	if m.Quarter != 0 {
		name = fmt.Sprintf("Q%d %d", m.Quarter, m.Year)
	}
	r.say(fmt.Sprintf("%s here is the company's own, which ended %s, not the calendar's.", name, human(m.To)))
	return exact
}

func human(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("Jan 2, 2006")
}

// beforeYearEnd reports whether the next results are a fourth quarter's, which come
// with the whole year's.
func beforeYearEnd(facts *figures.Facts) bool {
	last, ok := facts.NewestQuarter()
	return ok && last.Number() == 3
}

// everyone has these, so if they are missing then Trace is what falls short.
var everyone = map[string]bool{"revenue": true, "net_income": true, "eps": true, "assets": true, "cash": true}

// facts are the company's figures, downloaded if they are missing or old. They are
// nil if there are none.
func (s *Service) facts(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q ask.Question) (*figures.Facts, error) {
	facts, checked, err := s.Library.Figures(ctx, q.Company.CIK)
	if err != nil || !filings.FiguresAreOld(list, checked) {
		return facts, err
	}
	failed := s.Library.WantFigures(savedOnly, q.Company.CIK).Wait(deadline)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case failed == nil:
		facts, _, err = s.Library.Figures(ctx, q.Company.CIK)
		return facts, err
	case onItsWay(failed):
		if facts == nil {
			r.fetching(failed)
			return nil, nil
		}
		r.stale = failed
	case errors.Is(failed, figures.ErrNoFigures) || errors.Is(failed, fetch.ErrNotFound):
		r.say("The SEC has no machine-readable figures for this company, so these are passages.")
		return nil, nil
	default:
		r.Status, r.Code = Partial, code(failed)
		r.say("The newest figures may be missing. " + filings.Reason(failed))
	}
	return facts, nil
}

// announcement is an 8-K with a quarter's results, and what could be read from it.
type announcement struct {
	filing  sec.Filing
	docs    []filings.Document
	quarter figures.Quarter
	found   map[string]read
	leave   func() // call it when done with the texts
}

type read struct {
	figures.Announced
	doc filings.Document
}

// mostAnnouncements is how many 8-Ks to open to find a quarter's results. Some
// companies file others under the same section, such as numbers of cars sold.
const mostAnnouncements = 3

func newerResults(list sec.List, facts *figures.Facts) (sec.Filing, bool) {
	last := facts.NewestFiled()
	for _, f := range list.Filings {
		if f.FilingDate > last && last != "" && strings.HasPrefix(f.Form, "8-K") && slices.Contains(f.Items, "2.02") {
			return f, true
		}
	}
	return sec.Filing{}, false
}

// newer finds results that were announced after the newest report with figures.
func (s *Service) newer(ctx, deadline context.Context, savedOnly bool, r *Reply, co sec.Company, list sec.List, facts *figures.Facts, wanted []string) (*announcement, error) {
	if _, ok := newerResults(list, facts); !ok {
		return nil, nil
	}
	return s.openAnnouncement(ctx, deadline, savedOnly, r, co, list, facts.NewestFiled(), "", wanted, facts, facts.NextQuarter)
}

// lastResults is the last day a quarter's results can be announced. The next quarter's
// news starts right after it ends: Tesla says how many cars it sold two days into July.
func lastResults(quarterEnd string) string { return daysBefore(quarterEnd, -90) }

// announcementOf finds the announcement of a quarter that is already reported.
func (s *Service) announcementOf(ctx, deadline context.Context, savedOnly bool, r *Reply, co sec.Company, list sec.List, facts *figures.Facts, quarter figures.Quarter, wanted []string) (*announcement, error) {
	return s.openAnnouncement(ctx, deadline, savedOnly, r, co, list, quarter.End(), lastResults(quarter.End()), wanted, facts,
		func(string, string) (figures.Quarter, bool) { return quarter, true })
}

// resultsBetween lists the newest 8-Ks with results filed after one day and up to another.
func resultsBetween(list sec.List, after, until string) (fit []sec.Filing) {
	for _, f := range list.Filings {
		if f.FilingDate > after && (until == "" || f.FilingDate <= until) && strings.HasPrefix(f.Form, "8-K") && slices.Contains(f.Items, "2.02") {
			fit = append(fit, f)
		}
	}
	return fit[:min(len(fit), mostAnnouncements)]
}

// openAnnouncement reads the 8-Ks with results filed after one day and up to
// another, until one has the figures of the quarter. It never goes back to an
// earlier quarter than the first that it recognized. If it can't read any figure,
// it returns the announcement without them, or nil if there is none.
func (s *Service) openAnnouncement(ctx, deadline context.Context, savedOnly bool, r *Reply, co sec.Company, list sec.List, after, until string, wanted []string, facts *figures.Facts, quarter func(text, filed string) (figures.Quarter, bool)) (a *announcement, err error) {
	fit := resultsBetween(list, after, until)
	if len(fit) == 0 {
		return nil, nil
	}
	before := r.Searched
	saved, err := s.gather(ctx, deadline, savedOnly, r, co, fit)
	if err != nil {
		return nil, err
	}
	read := before.Read + r.Searched.Read
	r.Searched.Read, r.Searched.Matching = before.Read, before.Matching+len(fit)
	if !slices.Contains(r.Searched.Forms, "8-K") {
		r.Searched.Forms = append(r.Searched.Forms, "8-K")
	}
	leave, err := s.place(ctx)
	if errors.Is(err, filings.ErrBusy) {
		if r.Status == Complete { // the figures are still worth having
			r.Status, r.Code, r.RetryAfter = Partial, "busy", retryBusy
			r.say("Many people are searching right now, so the results announcement wasn't read. Try again in a moment.")
		}
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	r.Searched.Read = read
	var first *announcement
	defer func() {
		if a == nil {
			leave()
		} else {
			a.leave = leave
		}
	}()
	for _, f := range fit {
		if !saved[f.Accession] {
			continue
		}
		docs, err := s.Library.Documents(ctx, f.Accession)
		if err != nil {
			return nil, err
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		a := readAnnouncement(ctx, f, docs, wanted, facts, quarter)
		if a == nil || first != nil && a.quarter.End() < first.quarter.End() {
			continue
		}
		if len(a.found) > 0 {
			return a, nil
		}
		if first == nil {
			first = a
		}
	}
	return first, nil
}

// maxAnnouncement is more than any press release needs, in bytes.
const maxAnnouncement = 2 << 20

// readAnnouncement returns nil if the filing isn't about the quarter.
func readAnnouncement(ctx context.Context, f sec.Filing, docs []filings.Document, wanted []string, facts *figures.Facts, quarter func(text, filed string) (figures.Quarter, bool)) *announcement {
	a := &announcement{filing: f, docs: docs, found: map[string]read{}}
	known := false
	for _, d := range docs {
		if !strings.HasPrefix(strings.ToUpper(d.Type), "EX-") || len(d.Text) > maxAnnouncement || ctx.Err() != nil {
			continue
		}
		if !known {
			if a.quarter, known = quarter(d.Text, f.FilingDate); !known {
				continue
			}
		}
		// Net income shows that it is the right document, even if nobody asked for it.
		for _, id := range append(slices.Clone(wanted), "net_income", "revenue") {
			if _, ok := a.found[id]; ok || !figures.Reads(id) {
				continue
			}
			if got, ok := facts.Announced(id, a.quarter, d.Text); ok {
				a.found[id] = read{got, d}
			}
		}
	}
	if !known {
		return nil
	}
	return a
}

func (a *announcement) place(s *Service, id, question string) *Place {
	got, ok := a.found[id]
	if !ok {
		return nil
	}
	return &Place{
		Filed: a.filing.FilingDate, SourceURL: a.filing.IndexURL(), DocumentID: got.doc.ID,
		TraceURL: s.link(got.doc.ID, got.Start, got.End, question),
		Text:     strings.Clone(got.doc.Text[got.Start:got.End]), StartByte: got.Start, EndByte: got.End,
	}
}

const fromAnnouncement = "Read from a table in the results announcement"

// addAnnounced adds a figure that only the announcement has.
func (r *Reply) addAnnounced(s *Service, id string, a *announcement, last figures.Answer, question string) {
	got, ok := a.found[id]
	if !ok && last.Untagged {
		r.Missing = append(r.Missing, Gap{Figure: id, Label: figures.Label(id), Untagged: true, Why: last.Why})
		return
	}
	if !ok {
		r.Missing = append(r.Missing, Gap{Figure: id, Label: figures.Label(id),
			Why: "The results were announced on " + a.filing.FilingDate + ", but Trace couldn't be sure of this number in them. The figures of the 10-Q or 10-K aren't in the SEC's data yet."})
		return
	}
	r.say("These results were announced on " + a.filing.FilingDate + ". The figures of the 10-Q or 10-K aren't in the SEC's data yet, so these are from the announcement.")
	f := got.Figure
	f.Sources = []figures.Source{{Accession: a.filing.Accession, Form: a.filing.Form, Filed: a.filing.FilingDate, SourceURL: a.filing.IndexURL()}}
	r.Results = append(r.Results, Result{Kind: "figure", Why: fromAnnouncement, Figure: &f, Announcement: a.place(s, id, question)})
}

// confirm adds the announcement as a second source, and as the only one for a
// figure that reports leave out: a fourth quarter's earnings per share.
func (r *Reply) confirm(s *Service, a *announcement, question string) {
	for i := range r.Results {
		f := r.Results[i].Figure
		if f == nil || f.Period.End != a.quarter.End() {
			continue
		}
		got, ok := a.found[f.Metric]
		switch {
		case !ok:
		case same(f.Value, got.Figure.Value):
			r.Results[i].Announcement = a.place(s, f.Metric, question)
			if f.Basis == "calculated" && f.Value != got.Figure.Value {
				r.say(f.Label + " was worked out from rounded totals, so its last digit can differ from the announcement.")
			}
		default:
			r.say(fmt.Sprintf("The results announcement gives another number for %s: %s. The one here is from the later report.", strings.ToLower(f.Label), got.Figure.Value))
		}
	}
	r.Missing = slices.DeleteFunc(r.Missing, func(g Gap) bool {
		got, ok := a.found[g.Figure]
		if !ok {
			return false
		}
		f := got.Figure
		f.Sources = []figures.Source{{Accession: a.filing.Accession, Form: a.filing.Form, Filed: a.filing.FilingDate, SourceURL: a.filing.IndexURL()}}
		r.Results = append(r.Results, Result{Kind: "figure", Why: fromAnnouncement, Figure: &f, Announcement: a.place(s, g.Figure, question)})
		return true
	})
}

// same allows for rounding: tables are in millions, and so are the totals that a
// fourth quarter is worked out from.
func same(a, b string) bool {
	x, ok := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	if !ok || !ok2 {
		return false
	}
	gap := new(big.Rat).Sub(x, y)
	most := new(big.Rat).Mul(new(big.Rat).Abs(x), big.NewRat(1, 1000))
	return gap.Abs(gap).Cmp(most) <= 0
}

// quoteAnnouncement adds what the company says about its results, and what it
// expects next, which most people ask right after.
func (s *Service) quoteAnnouncement(r *Reply, a *announcement, question string, limit int, outlook bool) {
	type part struct {
		topic string
		most  int
	}
	for _, want := range []part{{"earnings", min(limit, 3)}, {"guidance", 1}} {
		var hits []hit
		for _, d := range a.docs {
			if !strings.HasPrefix(strings.ToUpper(d.Type), "EX-") {
				continue
			}
			ps, _ := passages.Search(d.Text, passages.Query{Form: a.filing.Form, Kind: d.Type, Items: a.filing.Items, Topic: want.topic}, want.most)
			for _, p := range ps {
				hits = append(hits, hit{result: s.passage(a.filing, d, p, question), score: p.Score})
			}
		}
		slices.SortStableFunc(hits, byScore)
		added := 0
		for _, h := range hits {
			again := slices.ContainsFunc(r.Results, func(x Result) bool {
				return x.DocumentID == h.result.DocumentID && x.StartByte == h.result.StartByte
			})
			if added < want.most && !again {
				r.Results = append(r.Results, h.result)
				added++
			}
		}
		if want.topic == "guidance" && outlook && len(hits) == 0 {
			r.say("The announcement has no outlook that Trace could find. Many companies give it only on their call with investors, which isn't in these filings.")
		}
	}
}

// oneQuarter is the quarter that every figure found is about. With nothing found it
// is the newest, if that is what was asked for.
func oneQuarter(facts *figures.Facts, ends []string, w figures.Wanted, now time.Time) (figures.Quarter, bool) {
	if w.NewestYear || w.YearTo != 0 || w.Quarters || w.Year != 0 && w.Quarter == 0 {
		return figures.Quarter{}, false
	}
	if len(ends) == 0 {
		return facts.QuarterFor(w, now)
	}
	if len(ends) > 1 {
		return figures.Quarter{}, false
	}
	return facts.QuarterEnding(ends[0])
}
