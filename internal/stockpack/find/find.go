package find

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/figures"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/passages"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/topics"
)

type Service struct {
	Library *filings.Library
	Origin  *url.URL // for links to this site
	Log     *slog.Logger
	Demo    bool
	Now     func() time.Time

	limits limits
	// reading holds a place for each large text being searched or shown at once.
	reading chan struct{}
	sending chan struct{} // pages being sent
}

const retrySoon, retryBusy = 3, 10 // seconds

// Find answers a question. What isn't saved yet is downloaded; if that takes
// longer than wait, it returns what there is so far and the downloads carry on.
func (s *Service) Find(ctx context.Context, savedOnly bool, in Asked, wait time.Duration) (Reply, error) {
	deadline, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	now := s.Now()
	r := Reply{Notice: Notice, Status: Complete, Demo: s.Demo, Results: []Result{}, Suggestions: []ask.Suggestion{},
		Searched: Searched{Forms: []string{}, Failed: []Missing{}}, Understood: Understood{Words: []string{}}}

	index, err := s.Library.Companies(deadline)
	if err != nil {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		if onItsWay(err) {
			r.fetching(err)
			return r, nil
		}
		s.Log.Warn("no company list", "err", err)
		r.Status, r.Code, r.Note = Unavailable, "sec_unavailable", "Trace can't reach the SEC's company list right now. Try again in a few minutes."
		return r, nil
	}
	q := ask.Read(index, in.Q, ask.Given{Company: in.Company, Form: in.Form, From: in.From, To: in.To}, now)
	r.understand(q)
	if q.Code != "" {
		r.Status = Refused
		return r, nil
	}

	list, err := s.list(ctx, deadline, savedOnly, &r, *q.Company)
	if err != nil || r.Status == Unavailable || r.Status == Fetching {
		return r, err
	}
	limit := in.Limit
	if limit < 1 {
		limit = 5
	}
	limit = min(limit, 10)
	inNews := q.Form == "8-K" || q.Item != ""
	switch {
	case q.Topic == "" && q.Figure == "" && q.Item == "" && len(q.Words) == 0:
		var wait bool
		if wait, err = s.ownDates(ctx, deadline, savedOnly, &r, list, &q); !wait && err == nil {
			err = s.newest(ctx, &r, list, q, limit)
		}
	case len(q.Figures) > 0 && (q.Topic == "" || q.Topic == "earnings") && len(q.Words) == 0 && !inNews:
		err = s.figures(ctx, deadline, savedOnly, &r, list, q, in.Q, limit)
		if err == nil && len(r.Results) == 0 && r.Status != Fetching {
			err = s.insteadOfFigures(ctx, deadline, savedOnly, &r, list, q, in.Q, limit)
		}
		if err == nil && q.Also != nil {
			err = s.also(ctx, deadline, savedOnly, &r, list, *q.Also, in.Q, min(limit, 3))
		}
	default:
		if q.Figure != "" {
			if len(q.Words) == 0 {
				q.Words = strings.Fields(strings.ToLower(figures.Label(q.Figure)))
			}
			if inNews {
				r.say("Trace's figures come from 10-Qs and 10-Ks only, so these are passages from 8-Ks instead.")
			} else {
				r.say("Trace's figures are for the whole company, so these are passages with your words instead.")
			}
		}
		err = s.passages(ctx, deadline, savedOnly, &r, list, q, in.Q, limit)
		// One word too many shouldn't cost another question.
		if err == nil && len(r.Results) == 0 && len(q.Words) > 0 && q.Topic != "" && q.Figure == "" && (r.Status == Complete || r.Status == Partial) {
			q.Words = nil
			if err = s.passages(ctx, deadline, savedOnly, &r, list, q, in.Q, limit); len(r.Results) > 0 {
				r.say("Nothing had all the words " + strings.Join(r.Understood.Words, ", ") + ". These are about the topic in general.")
			}
		}
	}
	if err != nil {
		return r, err
	}
	if r.stale != nil { // last, so that what is saved has been searched
		r.fetching(r.stale)
	}
	s.explainNothing(&r, list, q)
	return r, nil
}

// insteadOfFigures looks for passages that name what was asked for.
func (s *Service) insteadOfFigures(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q ask.Question, question string, limit int) error {
	if q.Topic != "" {
		return s.passages(ctx, deadline, savedOnly, r, list, q, question, limit)
	}
	var all []Result
	for _, id := range q.Figures {
		r.Results, q.Words = []Result{}, strings.Fields(strings.ToLower(figures.Label(id)))
		if err := s.passages(ctx, deadline, savedOnly, r, list, q, question, limit); err != nil {
			return err
		}
		all = append(all, r.Results...)
		if r.Status == Fetching || r.Status == Unavailable {
			break
		}
	}
	r.Results = []Result{}
	for _, x := range all {
		if len(r.Results) < limit && !slices.ContainsFunc(r.Results, func(y Result) bool {
			return x.DocumentID == y.DocumentID && x.StartByte == y.StartByte && x.SourceURL == y.SourceURL
		}) {
			r.Results = append(r.Results, x)
		}
	}
	return nil
}

// also adds passages about a topic that was asked about beside the figures. What it
// searched is added to what is there, so an empty part can't be taken for "no".
func (s *Service) also(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q ask.Question, question string, limit int) error {
	more := Reply{Status: Complete, Searched: Searched{Forms: []string{}, Failed: []Missing{}}}
	if err := s.passages(ctx, deadline, savedOnly, &more, list, q, question, limit); err != nil {
		return err
	}
	topic, _ := topics.Find(q.Topic)
	about := "The passages are about: " + strings.ToLower(topic.Label) + "."
	switch {
	case len(more.Results) > 0 && more.Lead:
		about += " They are places to start reading, not a full answer."
	case len(more.Results) == 0 && more.Status != Fetching:
		about = "Nothing was found about: " + strings.ToLower(topic.Label) + ". It doesn't mean it didn't happen."
	}
	r.say(about)
	r.say(strings.TrimSpace(strings.Replace(more.Note, isLead, "", 1)))
	r.Results = append(r.Results, more.Results...)
	r.Suggestions = append(r.Suggestions, more.Suggestions...)
	for _, form := range more.Searched.Forms {
		if !slices.Contains(r.Searched.Forms, form) {
			r.Searched.Forms = append(r.Searched.Forms, form)
		}
	}
	r.Searched.Matching += more.Searched.Matching
	r.Searched.Read += more.Searched.Read
	r.Searched.Failed = append(r.Searched.Failed, more.Searched.Failed...)
	if r.Searched.From == "" {
		r.Searched.From, r.Searched.To = more.Searched.From, more.Searched.To
	}
	switch {
	case more.Status == Fetching, r.Status == Complete && more.Status != Complete:
		r.Status, r.Code, r.RetryAfter = more.Status, more.Code, max(r.RetryAfter, more.RetryAfter)
		if r.Status == Unavailable { // the figures are still worth having
			r.Status = Partial
		}
	}
	return nil
}

// isLead is said about topics that Trace isn't measured on.
const isLead = "These are places to start reading, not a full answer."

func (r *Reply) understand(q ask.Question) {
	u := Understood{Company: q.Company, Topic: q.Topic, Figure: q.Figure, Form: q.Form, Item: q.Item, Words: q.Words, Period: q.Period}
	if q.Also != nil {
		u.Topic, u.Words = q.Also.Topic, q.Also.Words
	}
	if u.Words == nil {
		u.Words = []string{}
	}
	if t, ok := topics.Find(u.Topic); ok {
		u.TopicLabel = t.Label
	} else if q.Item != "" {
		u.TopicLabel = topics.Items[q.Item]
	}
	if len(q.Figures) > 1 {
		u.Figures = q.Figures
	}
	if q.Figure != "" {
		var labels []string
		for _, id := range q.Figures {
			labels = append(labels, figures.Label(id))
		}
		u.FigureLabel = strings.Join(labels, ", ")
	}
	if q.Suggestions != nil {
		r.Suggestions = q.Suggestions
	}
	r.Understood, r.Code = u, q.Code
	r.say(q.Message)
	for _, n := range q.Notes {
		r.say(n)
	}
}

// say adds a sentence to the note, once.
func (r *Reply) say(sentence string) {
	if sentence == "" || strings.Contains(r.Note, sentence) {
		return
	}
	r.Note = strings.TrimSpace(r.Note + " " + sentence)
}

// list returns the company's filings, asking the SEC if the saved list is old.
func (s *Service) list(ctx, deadline context.Context, savedOnly bool, r *Reply, co sec.Company) (sec.List, error) {
	list, checked, err := s.Library.List(ctx, co.CIK)
	if err != nil {
		return list, err
	}
	if s.Now().Sub(checked) > filings.Fresh {
		failed := s.Library.WantList(savedOnly, co.CIK).Wait(deadline)
		if ctx.Err() != nil {
			return list, ctx.Err()
		}
		if failed == nil {
			if list, checked, err = s.Library.List(ctx, co.CIK); err != nil {
				return list, err
			}
		} else if checked.IsZero() && onItsWay(failed) {
			r.fetching(failed)
			return list, nil
		} else if checked.IsZero() {
			r.Status, r.Code = Unavailable, code(failed)
			r.say("Trace has nothing saved for this company yet. " + filings.Reason(failed))
			return list, nil
		} else if onItsWay(failed) {
			r.stale = failed
		} else {
			r.Status, r.Code = Partial, code(failed)
			r.say("Newer filings may exist: Trace couldn't check. " + filings.Reason(failed))
		}
	}
	r.Searched.CheckedAt = checked.UTC().Format(time.RFC3339)
	r.Searched.ListReachesBackTo = list.ReachesBackTo
	return list, nil
}

// onItsWay reports whether asking again soon will help: the download is running,
// or there was no place in the line for it yet.
func onItsWay(err error) bool {
	return errors.Is(err, filings.ErrWaiting) || errors.Is(err, filings.ErrBusy)
}

// fetching tells the reader to ask again. why is an error that is onItsWay.
func (r *Reply) fetching(why error) {
	r.Status, r.Code, r.RetryAfter = Fetching, "", retrySoon
	if errors.Is(why, filings.ErrBusy) {
		r.RetryAfter = retryBusy
	}
	r.say("Trace is getting filings from the SEC. Ask again in a few seconds.")
}

// code is for programs; the note says the same to people.
func code(err error) string {
	switch {
	case filings.TooLarge(err):
		return "too_large"
	case errors.Is(err, fetch.ErrBudget):
		return "budget_used"
	case errors.Is(err, filings.ErrBusy):
		return "busy"
	case errors.Is(err, filings.ErrOff), errors.Is(err, filings.ErrFull):
		return "saved_only"
	}
	return "sec_unavailable"
}

// newest lists filings when that is all the question asks for.
func (s *Service) newest(ctx context.Context, r *Reply, list sec.List, q ask.Question, limit int) error {
	var fit []sec.Filing
	for _, f := range list.Filings {
		if (q.Form == "" || strings.TrimSuffix(f.Form, "/A") == q.Form) && (q.Period == nil || q.Period.Newest || inPeriod(list, f, q)) {
			fit = append(fit, f)
		}
	}
	r.Searched.Forms = []string{"8-K", "10-Q", "10-K"}
	if q.Form != "" {
		r.Searched.Forms = []string{q.Form}
	}
	if q.Period != nil {
		r.Searched.From, r.Searched.To = q.Period.From, q.Period.To
	}
	// The list itself is what was searched here.
	r.Searched.Matching, r.Searched.Read = len(fit), len(fit)
	fit = fit[:min(len(fit), limit)]
	return s.addFilings(ctx, r, fit, "", false)
}

// addFilings adds results that point at whole filings.
func (s *Service) addFilings(ctx context.Context, r *Reply, fit []sec.Filing, why string, outside bool) error {
	if len(fit) == 0 {
		return nil
	}
	ids := make([]string, len(fit))
	for i, f := range fit {
		ids[i] = f.Accession
	}
	saved, err := s.Library.MainDocuments(ctx, ids)
	if err != nil {
		return err
	}
	for _, f := range fit {
		res := about(f)
		res.Kind, res.Why, res.OutsidePeriod, res.SourceURL = "filing", why, outside, f.IndexURL()
		if id := saved[f.Accession]; id != 0 {
			res.DocumentID, res.TraceURL = id, s.link(id, 0, 0, "")
		}
		r.Results = append(r.Results, res)
	}
	return nil
}

func about(f sec.Filing) Result {
	return Result{Form: f.Form, Amended: strings.HasSuffix(f.Form, "/A"), Items: f.Items, Filed: f.FilingDate, ReportDate: f.ReportDate}
}

// link is this site's page for a document, at a passage if there is one.
func (s *Service) link(id int64, start, end int, question string) string {
	u := *s.Origin
	u.Path = fmt.Sprintf("/documents/%d", id)
	if end > 0 {
		v := url.Values{"start": {fmt.Sprint(start)}, "end": {fmt.Sprint(end)}}
		if question != "" {
			v.Set("q", question)
		}
		u.RawQuery = v.Encode()
	}
	return u.String()
}

type hit struct {
	result Result
	score  float64
	report bool   // from a 10-K or 10-Q
	job    bool   // about the job that was asked about
	strong bool   // more than a mention
	note   string // what to know about its document
}

func byScore(a, b hit) int { return cmp.Compare(b.score, a.score) }

func (s *Service) passage(f sec.Filing, d filings.Document, p passages.Passage, question string) Result {
	res := about(f)
	res.Kind, res.Why, res.SourceURL = "passage", p.Why, f.IndexURL()
	res.DocumentID, res.DocumentType, res.TraceURL = d.ID, d.Type, s.link(d.ID, p.Start, p.End, question)
	// A copy, or the reply would keep the whole document in memory.
	res.Text, res.Section, res.FromTable, res.StartByte, res.EndByte = strings.Clone(d.Text[p.Start:p.End]), p.Section, p.FromTable, p.Start, p.End
	if p.WholeEnd > 0 {
		res.Whole = strings.TrimSpace(strings.Clone(d.Text[p.WholeStart:p.WholeEnd]))
	}
	return res
}

func (s *Service) passages(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q ask.Question, question string, limit int) error {
	if wait, err := s.ownDates(ctx, deadline, savedOnly, r, list, &q); wait || err != nil {
		return err
	}
	c := choose(list, q, s.Now())
	r.Searched.Forms, r.Searched.From, r.Searched.To, r.Searched.Matching = c.forms, c.from, c.to, c.matching
	saved, err := s.gather(ctx, deadline, savedOnly, r, *q.Company, c.filings)
	if err != nil {
		return err
	}
	if c.matching > len(c.filings) {
		if r.Status == Complete {
			r.Status = Partial
		}
		r.say(fmt.Sprintf("%d filings fit; Trace read the newest %d. Narrow the dates to see others.", c.matching, len(c.filings)))
	}
	if c.outside {
		r.say("No filing like this was filed in that time. This is the newest one before it.")
	}
	topic, _ := topics.Find(q.Topic)
	byDate := topic.Event && !topic.InReports && len(q.Words) == 0
	job := ""
	if topic.ID == "leadership" {
		job = passages.JobIn(question)
	}

	leave, err := s.place(ctx)
	if errors.Is(err, filings.ErrBusy) {
		r.Status, r.Code, r.RetryAfter = Unavailable, "busy", retryBusy
		r.say("Many people are searching right now. Try again in a moment.")
		return nil
	} else if err != nil {
		return err
	}
	defer leave()
	var hits []hit
	var unread []sec.Filing
	var bare []sec.Filing // about the topic by its 8-K section, but with no passage to show
	for _, f := range c.filings {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		listed := q.Item != "" || !topic.Shared && len(q.Words) == 0 && len(topic.Items) > 0 && slices.Contains(f.Items, topic.Items[0])
		if !saved[f.Accession] {
			if listed && strings.HasPrefix(f.Form, "8-K") {
				unread = append(unread, f)
			}
			continue
		}
		docs, err := s.Library.Documents(ctx, f.Accession) // one filing at a time, since they can be large
		if err != nil {
			return err
		}
		var found []hit
		for _, d := range docs {
			ps, note := passages.Search(d.Text, passages.Query{Form: f.Form, Kind: d.Type, Items: f.Items, Topic: q.Topic, Item: q.Item, Words: q.Words, Job: job}, limit)
			for _, p := range ps {
				res := s.passage(f, d, p, question)
				res.OutsidePeriod = c.outside
				found = append(found, hit{res, p.Score, strings.HasPrefix(f.Form, "10-"), p.HasJob, p.Strong, note})
			}
		}
		slices.SortStableFunc(found, byScore)
		if byDate && !strings.HasPrefix(f.Form, "10-") && len(c.filings) > 2 {
			found = found[:min(len(found), 1)] // one place for each event
		}
		hits = append(hits, found...)
		if len(found) == 0 && strings.HasPrefix(f.Form, "8-K") && listed {
			bare = append(bare, f)
		}
	}
	slices.SortStableFunc(hits, func(a, b hit) int {
		switch {
		case byDate && a.report != b.report: // news of an event says more than a report about the whole year
			if a.report {
				return 1
			}
			return -1
		case a.job != b.job: // "a new CEO?" isn't about other officers
			if b.job {
				return 1
			}
			return -1
		case byDate && !a.report && a.strong != b.strong: // a dividend that was declared, before a word in a table
			if b.strong {
				return 1
			}
			return -1
		case byDate && !a.report:
			return 0 // the filings are already newest first
		}
		return cmp.Compare(b.score, a.score)
	})
	for _, h := range hits[:min(len(hits), limit)] {
		r.Results = append(r.Results, h.result)
		r.say(h.note)
	}
	if len(r.Results)+len(bare)+len(unread) > 0 {
		r.say(topic.Note)
		if r.Lead = !topic.Measured && q.Item == ""; r.Lead {
			r.say(isLead)
		}
	}
	if err := s.addFilings(ctx, r, unread[:min(len(unread), limit-len(r.Results))], "Listed under this topic, but not read yet", c.outside); err != nil {
		return err
	}
	return s.addFilings(ctx, r, bare[:min(len(bare), limit-len(r.Results))], "Listed under this topic, but no matching passage found", c.outside)
}

// ownDates gives a named quarter or year in the question its real days: "Q1" and
// "2025" are the company's own, unless "calendar" was said. wait is true if they
// are still being fetched, and the reply says so.
func (s *Service) ownDates(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q *ask.Question) (wait bool, err error) {
	p := q.Period
	if p == nil || p.Basis != "covers" || p.Year == 0 || p.Calendar {
		return false, nil
	}
	exact, err := s.fiscalDates(ctx, deadline, savedOnly, r, list, *q)
	if onItsWay(err) { // other dates could lead to the wrong year
		r.fetching(err)
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if exact != nil {
		q.Period, r.Understood.Period = exact, exact
	} else if p.Fiscal {
		r.say("Trace couldn't find when this fiscal period was, so ordinary dates were used.")
	}
	return false, nil
}

// fiscalDates finds the real days of a company's own year or quarter: Nvidia's
// fiscal 2025 began in January 2024. It returns nil if they can't be found, and an
// error that is onItsWay if they may be soon.
func (s *Service) fiscalDates(ctx, deadline context.Context, savedOnly bool, r *Reply, list sec.List, q ask.Question) (*ask.Period, error) {
	facts, checked, err := s.Library.Figures(ctx, q.Company.CIK)
	if err != nil {
		return nil, err
	}
	var failed error
	if filings.FiguresAreOld(list, checked) {
		failed = s.Library.WantFigures(savedOnly, q.Company.CIK).Wait(deadline)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if failed == nil {
			if facts, _, err = s.Library.Figures(ctx, q.Company.CIK); err != nil {
				return nil, err
			}
		}
	}
	if facts != nil { // old ones will do: a period that is over keeps its dates
		if exact := r.explainPeriod(facts, q, wanted(q)); exact != nil {
			return exact, nil
		}
		p := *q.Period
		var ok bool
		if p.From, p.To, ok = facts.Dates(p.Year, p.YearTo, p.Quarter); ok {
			return &p, nil
		}
	}
	if onItsWay(failed) {
		return nil, failed
	}
	return nil, nil
}

// gather downloads those of the filings that aren't saved, and returns which are now.
func (s *Service) gather(ctx, deadline context.Context, savedOnly bool, r *Reply, co sec.Company, fs []sec.Filing) (map[string]bool, error) {
	saved, err := s.Library.Saved(ctx, fs)
	if err != nil {
		return nil, err
	}
	jobs := map[string]*filings.Job{}
	for _, f := range fs {
		if !saved[f.Accession] {
			jobs[f.Accession] = s.Library.WantFiling(savedOnly, co, f)
		}
	}
	var waiting error
	for _, f := range fs {
		j := jobs[f.Accession]
		if j == nil {
			continue
		}
		err := j.Wait(deadline)
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case err == nil:
			saved[f.Accession] = true
		case onItsWay(err):
			if waiting == nil || errors.Is(err, filings.ErrWaiting) {
				waiting = err
			}
		default:
			r.Searched.Failed = append(r.Searched.Failed, Missing{f.Form, f.FilingDate, f.IndexURL(), filings.Reason(err)})
			r.Status, r.Code = Partial, code(err)
		}
	}
	r.Searched.Read = len(saved)
	if len(r.Searched.Failed) > 0 {
		r.say(fmt.Sprintf("%d of the filings couldn't be read, so something may be missing.", len(r.Searched.Failed)))
	}
	if waiting != nil {
		r.fetching(waiting)
	}
	return saved, nil
}

// explainNothing makes sure an empty answer isn't taken for "no".
func (s *Service) explainNothing(r *Reply, list sec.List, q ask.Question) {
	if p := q.Period; p != nil && p.From != "" && list.ReachesBackTo != "" && p.From < list.ReachesBackTo {
		if r.Status == Complete {
			r.Status = Partial
		}
		r.say("The SEC's list that Trace uses for this company goes back to " + list.ReachesBackTo + ", so older filings weren't searched.")
	}
	if len(r.Results) > 0 || r.Status == Fetching {
		return
	}
	switch {
	case len(list.Filings) == 0:
		r.say("The SEC lists no recent 8-K, 10-Q or 10-K for this company. Foreign companies often file other forms, which Trace doesn't read.")
	case r.Searched.Matching == 0:
		r.say("No filing fits that. It doesn't mean it didn't happen.")
	default:
		r.say("Nothing matched in the filings that were read. It doesn't mean it didn't happen. Try other words.")
	}
	r.Suggestions = append(r.Suggestions, ask.Suggestion{Label: "Newest filings", Q: "$" + q.Company.Ticker})
}
