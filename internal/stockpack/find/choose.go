package find

import (
	"slices"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/topics"
)

// source is one kind of filing where an answer could be.
type source struct {
	form  string
	items []string // for an 8-K: it must list one of these. Empty means any.
	// newest is how many to read when the question gives no dates.
	newest int
}

// Choice is the filings to read for a question.
type choice struct {
	filings  []sec.Filing // newest first
	matching int          // how many fit, before cutting to mostRead filings
	outside  bool         // none fit the dates, so this is the newest earlier one
	forms    []string
	from, to string
}

const mostFilings = 10

func sources(q ask.Question) []source {
	topic, hasTopic := topics.Find(q.Topic)
	news := source{form: "8-K", newest: 6}
	switch {
	case q.Item != "":
		news.items = []string{q.Item}
	case hasTopic:
		news.items = topic.Items
	}
	annual, quarterly := source{form: "10-K", newest: 1}, source{form: "10-Q", newest: 1}
	switch {
	case q.Form == "8-K" || q.Item != "":
		return []source{news}
	case q.Form == "10-K":
		return []source{annual}
	case q.Form == "10-Q":
		return []source{quarterly}
	case !hasTopic:
		return []source{news, annual, quarterly}
	}
	var out []source
	if len(topic.Items) > 0 {
		out = append(out, news)
	}
	if len(topic.Annual) > 0 {
		out = append(out, annual)
	}
	if len(topic.Quarterly) > 0 {
		out = append(out, quarterly)
	}
	return out
}

// choose picks filings from the SEC's list alone, before anything is downloaded:
// it already says each one's form, date and 8-K sections.
func choose(list sec.List, q ask.Question, now time.Time) choice {
	p := q.Period
	dated := p != nil && !p.Newest
	c := choice{forms: []string{}}
	var earlier []sec.Filing
	for _, s := range sources(q) {
		c.forms = append(c.forms, s.form)
		left := s.newest
		if p != nil && p.Newest {
			left = 1
		}
		for _, f := range list.Filings {
			if strings.TrimSuffix(f.Form, "/A") != s.form || !sharesItem(f.Items, s.items) {
				continue
			}
			switch {
			case dated && inPeriod(list, f, q):
				c.filings = append(c.filings, f)
			case dated && p.Recent && len(earlier) == 0 && f.FilingDate < p.From:
				earlier = append(earlier, f)
			case !dated && left > 0:
				// An amendment often has only a few pages, so it doesn't count.
				if !strings.HasSuffix(f.Form, "/A") {
					left--
				}
				c.filings = append(c.filings, f)
			}
		}
	}
	if p != nil && p.Newest && len(c.filings) > 1 {
		c.filings = newestReport(c.filings, p.WholeYear)
	}
	if len(c.filings) == 0 && len(earlier) > 0 {
		c.filings, c.outside = earlier, true
	}
	slices.SortStableFunc(c.filings, func(a, b sec.Filing) int { return strings.Compare(b.FilingDate, a.FilingDate) })
	c.matching = len(c.filings)
	c.filings = c.filings[:min(len(c.filings), mostFilings)]
	switch {
	case dated:
		c.from, c.to = p.From, p.To
	case len(c.filings) > 0:
		c.from, c.to = c.filings[len(c.filings)-1].FilingDate, now.In(sec.NewYork).Format(time.DateOnly)
	}
	return c
}

func sharesItem(has, wanted []string) bool {
	return len(wanted) == 0 || slices.ContainsFunc(has, func(i string) bool { return slices.Contains(wanted, i) })
}

// newestReport keeps the newest of the quarterly and annual reports, because
// either can be the last quarter's. News stays.
func newestReport(filings []sec.Filing, wholeYear bool) []sec.Filing {
	var newest string
	for _, f := range filings {
		if strings.HasPrefix(f.Form, "10-K") || strings.HasPrefix(f.Form, "10-Q") && !wholeYear {
			newest = max(newest, f.ReportDate)
		}
	}
	return slices.DeleteFunc(filings, func(f sec.Filing) bool {
		return strings.HasPrefix(f.Form, "10-") && (f.ReportDate != newest || wholeYear && !strings.HasPrefix(f.Form, "10-K"))
	})
}

func inPeriod(list sec.List, f sec.Filing, q ask.Question) bool {
	p := *q.Period
	within := func(day string) bool { return (p.From == "" || day >= p.From) && (p.To == "" || day <= p.To) }
	if p.Basis != "covers" {
		return within(f.FilingDate)
	}
	// A company's year rarely matches the calendar, so a report counts if the
	// middle of its time does. A yearly one also counts by its last day: a year
	// ending in January 2024 is called 2024 by some and 2023 by others.
	switch {
	case q.Topic == "guidance" && f.Form == "8-K": // it is given before the time it is about
		return f.FilingDate >= daysBefore(p.From, 75) && (p.To == "" || f.FilingDate <= p.To)
	case strings.HasPrefix(f.Form, "10-K") && p.Quarter > 0: // only the fourth quarter's
		return within(daysBefore(f.ReportDate, 45))
	case strings.HasPrefix(f.Form, "10-K"):
		return within(f.ReportDate) || within(daysBefore(f.ReportDate, 182))
	case strings.HasPrefix(f.Form, "10-Q"):
		return within(daysBefore(f.ReportDate, 45))
	case slices.Contains(f.Items, "2.02"):
		return within(daysBefore(quarterAnnounced(list, f), 45))
	}
	return within(f.FilingDate)
}

// quarterAnnounced returns the end of the quarter whose results an 8-K announces:
// the last to end before it came out.
func quarterAnnounced(list sec.List, news sec.Filing) string {
	end := ""
	for _, f := range list.Filings {
		if strings.HasPrefix(f.Form, "10-") && f.ReportDate < news.FilingDate {
			end = max(end, f.ReportDate)
		}
	}
	switch {
	case end == "":
		return daysBefore(news.FilingDate, 30)
	case end < daysBefore(news.FilingDate, 100): // the report on the newest quarter isn't out yet
		return daysBefore(end, -91)
	}
	return end
}

func daysBefore(day string, n int) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, -n).Format(time.DateOnly)
}
