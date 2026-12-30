package find

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
)

func shown(r Reply) map[string]Result {
	out := map[string]Result{}
	for _, x := range r.Results {
		if x.Kind == "figure" {
			out[x.Figure.Metric] = x
		}
	}
	return out
}

func TestEarningsInOneReply(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	r := search(t, s, "Demo Motors earnings last quarter")
	got := shown(r)
	for metric, want := range map[string]struct{ value, before, row string }{
		"revenue":    {"4100000000", "3500000000", "Total revenue $ 4,100 $ 3,500"},
		"net_income": {"410000000", "350000000", "Net income $ 410 $ 350"},
		"eps":        {"4.1", "3.5", "Diluted $ 4.10 $ 3.50"},
	} {
		x, ok := got[metric]
		if !ok {
			t.Errorf("%s is missing: %+v", metric, r)
			continue
		}
		if x.Figure.Value != want.value || x.Figure.Basis != "reported" || x.Figure.Before == nil || x.Figure.Before.Value != want.before {
			t.Errorf("%s: got %+v", metric, x.Figure)
		}
		if a := x.Announcement; a == nil || a.Text != want.row || a.Filed != "2026-10-25" {
			t.Errorf("%s: the announcement says %+v", metric, a)
			continue
		}
		_, text, _, err := s.Library.Original(t.Context(), x.Announcement.DocumentID)
		if err != nil || text[x.Announcement.StartByte:x.Announcement.EndByte] != want.row {
			t.Errorf("%s: the row isn't where it says: %v", metric, err)
		}
	}
	// It never says what its operating income is, which must be said.
	if len(r.Missing) != 1 || r.Missing[0].Figure != "operating_income" || !r.Missing[0].Untagged || r.Missing[0].Why == "" || r.Status != Complete {
		t.Errorf("status %s, missing %+v", r.Status, r.Missing)
	}
	var words string
	for _, x := range r.Results {
		words += x.Text
	}
	if !strings.Contains(words, "Revenue of $4,100 million\n\n• Net income of $410 million") || !strings.Contains(words, "expects to deliver") {
		t.Errorf("what the company said isn't there: %s", words)
	}
}

func TestSeveralFiguresInOneQuestion(t *testing.T) {
	t.Parallel()
	r := search(t, service(t, &sectest.SEC{}), "DEMO revenue, cash and EPS last quarter")
	if got := shown(r); len(got) != 3 || got["cash"].Figure == nil || len(r.Missing) != 0 || r.Status != Complete {
		t.Errorf("got %+v, missing %+v", got, r.Missing)
	}
	if strings.Join(r.Understood.Figures, " ") != "revenue cash eps" {
		t.Errorf("read as %v", r.Understood.Figures)
	}
}

// Trace has no figure for a topic such as leadership, but the revenue must not be lost.
func TestFiguresAndATopicInOneQuestion(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	for _, q := range []string{"DEMO revenue, cash and leadership changes", "Demo Motors leadership changes and revenue and cash"} {
		r := search(t, s, q)
		got := shown(r)
		if got["revenue"].Figure == nil || got["cash"].Figure == nil || r.Status != Complete {
			t.Errorf("%s: %s, figures %+v", q, r.Status, got)
		}
		about := slices.ContainsFunc(r.Results, func(x Result) bool { return x.Kind == "passage" && slices.Contains(x.Items, "5.02") })
		if !about || r.Understood.Topic != "leadership" || len(r.Understood.Figures) != 2 || !slices.Contains(r.Searched.Forms, "8-K") || !strings.Contains(r.Note, "passages are about: leadership changes") {
			t.Errorf("%s: read as %+v, searched %+v, %s", q, r.Understood, r.Searched, r.Note)
		}
	}
	// With nothing about the topic, it says so, and never "no".
	if r := search(t, s, "DEMO revenue and bankruptcy"); shown(r)["revenue"].Figure == nil || !strings.Contains(r.Note, "Nothing was found about: bankruptcy") {
		t.Errorf("%+v: %s", r.Results, r.Note)
	}
	if r := search(t, s, "DEMO earnings and leadership changes"); len(shown(r)) < 3 || r.Lead {
		t.Errorf("%+v: %s", r.Results, r.Note)
	}
}

// Results are announced on October 25. The 10-Q comes on November 4.
func TestResultsBeforeTheReport(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	s := service(t, &sectest.SEC{Today: day})
	s.Now = func() time.Time { return day }
	for _, q := range []string{"Demo Motors earnings", "DEMO revenue last quarter"} {
		r := search(t, s, q)
		x := shown(r)["revenue"]
		if x.Figure == nil || x.Figure.Basis != "announced" || x.Figure.Period.End != "2026-09-30" || x.Announcement == nil || len(x.Figure.Sources) != 1 || x.Figure.Sources[0].Form != "8-K" {
			t.Errorf("%s: got %+v", q, x)
		}
		if !strings.Contains(r.Note, "announced on 2026-10-25") {
			t.Errorf("%s: the note doesn't say where it is from: %s", q, r.Note)
		}
	}
	// By its name, too, though no report has that quarter yet.
	r := search(t, s, "DEMO revenue Q3 2026")
	if x := shown(r)["revenue"]; x.Figure == nil || x.Figure.Period.End != "2026-09-30" || r.Status != Complete {
		t.Errorf("Q3 2026: %+v, %s %s", x.Figure, r.Status, r.Note)
	}
	if r := search(t, s, "DEMO revenue Q4 2026"); r.Status != Partial || r.Code != "newer_results" {
		t.Errorf("Q4 2026: %s %s %s", r.Status, r.Code, r.Note)
	}
	// Balances aren't read from announcements, so this is from the last report, and says so.
	r = search(t, s, "DEMO cash")
	if x := shown(r)["cash"]; x.Figure == nil || x.Figure.Period.End != "2026-06-30" || r.Code != "newer_results" || !strings.Contains(r.Note, "Newer results were announced on 2026-10-25") {
		t.Errorf("cash: %+v, %s %s", x.Figure, r.Code, r.Note)
	}
	// A third quarter's results say nothing about a whole year.
	if r := search(t, s, "DEMO revenue last year"); strings.Contains(r.Note, "Newer results") || r.Status != Complete {
		t.Errorf("last year: %s %s", r.Status, r.Note)
	}
}

// If the announcement can't be had, the older numbers must not pass for the newest.
func TestUnreadableAnnouncement(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	s := service(t, &sectest.SEC{Today: day, Before: func(r *http.Request) int {
		if strings.HasSuffix(r.URL.Path, "/ex99-1.htm") || strings.HasSuffix(r.URL.Path, "/main.htm") {
			return 404
		}
		return 0
	}})
	s.Now = func() time.Time { return day }
	r := search(t, s, "DEMO revenue last quarter")
	if x := shown(r)["revenue"]; x.Figure == nil || x.Figure.Period.End != "2026-06-30" || !strings.Contains(r.Note, "newer filing about results") {
		t.Errorf("got %+v, %s", x.Figure, r.Note)
	}
	last := r.Results[len(r.Results)-1]
	if last.Kind != "filing" || last.Filed != "2026-10-25" {
		t.Errorf("no link to the newer filing: %+v", last)
	}
}

// When no number can be read, the reply still has the company's words, and never the
// numbers of an older announcement as if they were the newest.
func TestAnnouncementWithoutATable(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	s := service(t, &sectest.SEC{Today: day, Plain: true})
	s.Now = func() time.Time { return day }
	r := search(t, s, "Demo Motors earnings")
	if r.Status != Partial || r.Code != "newer_results" || !strings.Contains(r.Note, "newer filing about results") {
		t.Errorf("%s %s: %s", r.Status, r.Code, r.Note)
	}
	said := false
	for _, x := range r.Results {
		said = said || x.Filed == "2026-10-25" && strings.Contains(x.Text, "Revenue of $4,250 million")
		if x.Figure != nil && x.Figure.Period.End != "2026-06-30" {
			t.Errorf("got %+v", x.Figure)
		}
	}
	if !said {
		t.Errorf("the newest results aren't quoted: %+v", r.Results)
	}
}

func TestFourthQuarterEarningsPerShare(t *testing.T) {
	t.Parallel()
	r := search(t, service(t, &sectest.SEC{}), "DEMO revenue and EPS Q4 2025")
	got := shown(r)
	if got["revenue"].Figure == nil || got["revenue"].Figure.Basis != "calculated" {
		t.Errorf("revenue: %+v", got["revenue"].Figure)
	}
	// Its announcement has no total for the year, so nothing proves the number.
	if x := got["eps"]; x.Figure != nil {
		t.Errorf("eps: %+v", x.Figure)
	}
	if r.Status != Partial || r.Code != "figures_missing" || len(r.Missing) != 1 || r.Missing[0].Figure != "eps" {
		t.Errorf("status %s %s, missing %+v", r.Status, r.Code, r.Missing)
	}
}

func TestLeads(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	for q, want := range map[string]bool{
		"Demo Motors lawsuit": true, "DEMO 10-K supply chain risks": true, "what did Demo Motors say about tariffs": true,
		"Demo Motors leadership changes in 2026": false, "DEMO earnings": false, "DEMO revenue": false, "$DEMO": false, "DEMO 5.02": false,
	} {
		if r := search(t, s, q); r.Lead != want || len(r.Results) == 0 {
			t.Errorf("%s: lead is %v, %d results", q, r.Lead, len(r.Results))
		}
	}
}

func TestShortNewsIsGivenWhole(t *testing.T) {
	t.Parallel()
	r := search(t, service(t, &sectest.SEC{}), "has Demo Motors changed leadership recently?")
	if len(r.Results) == 0 || !strings.Contains(r.Results[0].Whole, "decision to resign") || !strings.Contains(r.Results[0].Whole, "base salary of $700,000") {
		t.Errorf("got %+v", r.Results)
	}
}

// A word too many must not cost another question.
func TestWordsThatNothingHas(t *testing.T) {
	t.Parallel()
	r := search(t, service(t, &sectest.SEC{}), "Demo Motors leadership changes zebra")
	if len(r.Results) == 0 || !strings.Contains(r.Note, "Nothing had all the words") {
		t.Errorf("%d results: %s", len(r.Results), r.Note)
	}
}

// Downloads that are still running are never called finished.
func TestStillFetchingTheAnnouncement(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 10, 28, 12, 0, 0, 0, time.UTC)
	hold := make(chan struct{})
	s := service(t, &sectest.SEC{Today: day, Before: func(r *http.Request) int {
		if strings.HasSuffix(r.URL.Path, "/ex99-1.htm") {
			<-hold
		}
		return 0
	}})
	s.Now = func() time.Time { return day }
	t.Cleanup(func() { close(hold) })
	r, err := s.Find(t.Context(), false, Asked{Q: "DEMO revenue last quarter"}, 2*time.Second)
	if err != nil || r.Status != Fetching || r.RetryAfter == 0 {
		t.Errorf("%s %s %v: %s", r.Status, r.Code, err, r.Note)
	}
}

// Only what was asked for and isn't there is worth a sentence.
func TestOutlookThatIsMissing(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	if r := search(t, s, "DEMO earnings and outlook last quarter"); strings.Contains(r.Note, "no outlook") || len(shown(r)) < 3 {
		t.Errorf("it has one: %s", r.Note)
	}
	a := &announcement{docs: []filings.Document{{Type: "EX-99.1", Text: "Demo Motors reports results\n\nRevenue of $4,100 million, up from $3,500 million."}}}
	for _, asked := range []bool{true, false} {
		var r Reply
		if s.quoteAnnouncement(&r, a, "", 5, asked); strings.Contains(r.Note, "no outlook") != asked {
			t.Errorf("asked %v: %s", asked, r.Note)
		}
	}
}
