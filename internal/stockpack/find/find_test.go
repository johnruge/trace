package find

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/johnruge/trace/internal/core/accounts"
	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
	"github.com/johnruge/trace/internal/store/storetest"
)

var (
	plenty = filings.Limits{Requests: 1000, Bytes: 1 << 30, DatabaseBytes: 1 << 40}
	anyone = filings.Visitor{Key: "someone"}
)

func service(t *testing.T, fake *sectest.SEC) *Service {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	client := sec.New("test@example.com", fetch.MemoryLimit(time.Millisecond), fake)
	origin, _ := url.Parse("https://trace.example")
	return New(filings.New(t.Context(), storetest.New(t), client, log, plenty), origin, log, true, func() time.Time { return sectest.Day })
}

func search(t *testing.T, s *Service, q string) Reply {
	t.Helper()
	r, err := s.Find(t.Context(), anyone, Asked{Q: q}, 10*time.Second)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return r
}

func TestQuestionsLeadToTheRightPlace(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	for _, tc := range []struct{ q, kind, form, contains string }{
		{"has Demo Motors changed leadership recently?", "passage", "8-K", "decision to resign"},
		{"DEMO 10-K supply chain risks", "passage", "10-K", "battery cells come from two suppliers"},
		{"what did Demo Motors say about tariffs", "passage", "", "ariffs"},
		{"Demo Motors lawsuit", "passage", "10-K", "former dealer filed a complaint"},
		{"was DEMO hacked?", "passage", "8-K", "unauthorized party"},
		{"$DEMO", "filing", "8-K", ""},
		{"DEMO revenue last quarter", "figure", "", ""},
	} {
		r := search(t, s, tc.q)
		if r.Status != Complete || len(r.Results) == 0 {
			t.Errorf("%s: %s, %d results, %s", tc.q, r.Status, len(r.Results), r.Note)
			continue
		}
		first := r.Results[0]
		if first.Kind != tc.kind || tc.form != "" && first.Form != tc.form || !strings.Contains(first.Text, tc.contains) {
			t.Errorf("%s: got %+v", tc.q, first)
		}
		if first.Kind == "passage" {
			_, text, _, err := s.Library.Original(t.Context(), first.DocumentID)
			if err != nil || text[first.StartByte:first.EndByte] != first.Text || !strings.HasPrefix(first.SourceURL, "https://www.sec.gov/") {
				t.Errorf("%s: the passage isn't where it says: %v", tc.q, err)
			}
		}
	}
}

func TestAPayAwardIsNotALeadershipChange(t *testing.T) {
	t.Parallel()
	r := search(t, service(t, &sectest.SEC{}), "Demo Motors leadership changes in 2026")
	for i, x := range r.Results {
		if x.Kind == "passage" && strings.Contains(x.Text, "1,000 shares") {
			t.Errorf("result %d is about pay: %s", i+1, x.Why)
		}
	}
	if r.Searched.Matching != 3 || r.Searched.Read != 3 {
		t.Errorf("searched %+v", r.Searched)
	}
}

func TestFigures(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	f := search(t, s, "DEMO revenue last quarter").Results[0].Figure
	if f.Value != "4100000000" || f.Period.End != "2026-09-30" || f.Basis != "reported" || len(f.Sources) != 1 {
		t.Errorf("newest quarter: %+v", f)
	}
	// Only the whole year is reported, so the last quarter is worked out from it.
	r := search(t, s, "DEMO revenue Q4 2025")
	if len(r.Results) == 0 || r.Results[0].Figure.Value != "3650000000" || r.Results[0].Figure.Basis != "calculated" || len(r.Results[0].Figure.Sources) != 2 {
		t.Errorf("fourth quarter: %+v, %s", r.Results, r.Note)
	}
	// Agents often fill in dates themselves.
	r, err := s.Find(t.Context(), anyone, Asked{Q: "Demo Motors quarterly revenue", Form: "10-Q", From: "2025-07-01", To: "2026-12-27"}, 10*time.Second)
	if err != nil || len(r.Results) < 5 || r.Results[0].Figure.Period.End != "2026-09-30" || r.Results[1].Figure.Period.End != "2026-06-30" {
		t.Errorf("by quarter: %+v, %s, %v", r.Results, r.Note, err)
	}
	if r := search(t, s, "DEMO revenue filed in 2025"); !strings.Contains(r.Note, "filed") {
		t.Errorf("filed in 2025: no warning that it is the period covered: %q", r.Note)
	}
	// A word that isn't part of the total must not get the total.
	for _, x := range search(t, s, "DEMO battery revenue").Results {
		if x.Kind == "figure" {
			t.Errorf("got the whole company's revenue: %+v", x.Figure)
		}
	}
}

func TestFiguresAreNotNews(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	r, err := s.Find(t.Context(), anyone, Asked{Q: "Demo Motors revenue", Form: "8-K"}, 10*time.Second)
	if err != nil || !strings.Contains(r.Note, "10-Qs and 10-Ks only") {
		t.Errorf("no warning: %q, %v", r.Note, err)
	}
	for _, x := range r.Results {
		if x.Form != "8-K" {
			t.Errorf("asked for 8-Ks, got %+v", x)
		}
	}
}

// Four full texts at a time, whoever is slow to read them.
func TestSlowReadersDontStopSearches(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	id := search(t, s, "Demo Motors leadership").Results[0].DocumentID
	for range 3 * atOnce {
		if _, err := s.original(t.Context(), id, 0, 0); err != nil { // and its page is never sent
			t.Fatal(err)
		}
	}
	if r := search(t, s, "Demo Motors lawsuit"); r.Status != Complete {
		t.Errorf("got %s, %s", r.Status, r.Note)
	}
	for i := range pagesEach + 1 {
		if ok := s.sending.start("someone"); ok != (i < pagesEach) {
			t.Errorf("page %d: %v", i+1, ok)
		}
	}
	if !s.sending.start("someone else") {
		t.Error("one visitor stopped another")
	}
}

func TestNothingFoundIsNotNo(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	for _, q := range []string{"DEMO bankruptcy", "DEMO dividend", "DEMO buyback", "DEMO stock split", "Demo Motors zeppelin", "$NEW-B auditor"} {
		r := search(t, s, q)
		if len(r.Results) != 0 || !strings.Contains(r.Note, "doesn't mean") && !strings.Contains(r.Note, "lists no recent") {
			t.Errorf("%s: %d results, %q", q, len(r.Results), r.Note)
		}
	}
	if r := search(t, s, "should I buy DEMO"); r.Status != Refused || r.Code != "advice" || r.Note == "" {
		t.Errorf("advice: %+v", r)
	}
}

func TestASlowDownloadCarriesOn(t *testing.T) {
	t.Parallel()
	open := make(chan struct{})
	s := service(t, &sectest.SEC{Before: func(r *http.Request) int {
		if strings.HasSuffix(r.URL.Path, "main.htm") {
			<-open
		}
		return 0
	}})
	in := Asked{Q: "Demo Motors leadership"}
	r, err := s.Find(t.Context(), anyone, in, 200*time.Millisecond)
	if err != nil || r.Status != Fetching || r.RetryAfter == 0 {
		t.Fatalf("got %s, %v", r.Status, err)
	}
	// The list alone already says which filings are about this.
	if len(r.Results) == 0 || r.Results[0].Kind != "filing" || r.Results[0].DocumentID != 0 {
		t.Errorf("while waiting: %+v", r.Results)
	}
	close(open)
	if r = search(t, s, in.Q); r.Status != Complete || r.Results[0].Kind != "passage" {
		t.Errorf("asked again: %s, %+v", r.Status, r.Results)
	}
}

func TestAnotherWebsiteCantCauseDownloads(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)
	if _, err := s.Library.Companies(t.Context()); err != nil {
		t.Fatal(err)
	}
	before := len(fake.Requests())
	r, err := s.Find(t.Context(), filings.Visitor{Key: "x", SavedOnly: true}, Asked{Q: "DEMO risks"}, time.Second)
	if err != nil || r.Status != Unavailable || len(fake.Requests()) != before {
		t.Errorf("%s, %d requests, %v", r.Status, len(fake.Requests())-before, err)
	}
}

func TestSavedFilingsStillWorkWithoutTheSEC(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)
	search(t, s, "Demo Motors leadership")
	fake.Before = func(*http.Request) int { return 403 }
	// By the fixed clock the saved list is from now, so make it old.
	s.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	r := search(t, s, "Demo Motors leadership")
	if r.Status != Partial || r.Code != "sec_unavailable" || len(r.Results) == 0 || !strings.Contains(r.Note, "Newer filings may exist") {
		t.Errorf("%s %s, %d results, %q", r.Status, r.Code, len(r.Results), r.Note)
	}
}

func TestChoosingFilings(t *testing.T) {
	list := sec.List{ReachesBackTo: "2023-01-01", Filings: []sec.Filing{
		{Accession: "news", Form: "8-K", FilingDate: "2026-11-20", ReportDate: "2026-11-18", Items: []string{"5.02"}},
		{Accession: "q3", Form: "10-Q", FilingDate: "2026-11-05", ReportDate: "2026-09-30"},
		{Accession: "results", Form: "8-K", FilingDate: "2026-10-25", ReportDate: "2026-10-25", Items: []string{"2.02", "9.01"}},
		{Accession: "amended", Form: "10-K/A", FilingDate: "2026-05-01", ReportDate: "2026-01-31"},
		{Accession: "year", Form: "10-K", FilingDate: "2026-03-20", ReportDate: "2026-01-31"},
		{Accession: "old", Form: "8-K", FilingDate: "2025-02-01", ReportDate: "2025-01-30", Items: []string{"5.02"}},
	}}
	for name, tc := range map[string]struct {
		q    ask.Question
		want string
	}{
		"a topic, no date":           {ask.Question{Topic: "leadership"}, "news old"},
		"recently":                   {ask.Question{Topic: "leadership", Period: &ask.Period{From: "2026-10-01", To: "2026-12-27", Basis: "filed", Recent: true}}, "news"},
		"recently, but nothing then": {ask.Question{Topic: "leadership", Period: &ask.Period{From: "2026-12-01", To: "2026-12-27", Basis: "filed", Recent: true}}, "news"},
		"a year with none":           {ask.Question{Topic: "leadership", Period: &ask.Period{From: "2024-01-01", To: "2024-12-31", Basis: "filed"}}, ""},
		"the year a report covers":   {ask.Question{Form: "10-K", Period: &ask.Period{From: "2025-01-01", To: "2025-12-31", Basis: "covers"}}, "amended year"},
		"results for a quarter":      {ask.Question{Topic: "earnings", Period: &ask.Period{From: "2026-07-01", To: "2026-09-30", Basis: "covers"}}, "results"},
		"the newest quarter":         {ask.Question{Words: []string{"tariffs"}, Period: &ask.Period{Newest: true, Basis: "covers"}}, "news q3"},
		"an 8-K section":             {ask.Question{Item: "2.02"}, "results"},
	} {
		c := choose(list, tc.q, sectest.Day)
		var got []string
		for _, f := range c.filings {
			got = append(got, f.Accession)
		}
		if strings.Join(got, " ") != tc.want || c.outside != (name == "recently, but nothing then") {
			t.Errorf("%s: got %v, outside %v; want %s", name, got, c.outside, tc.want)
		}
	}
}

func TestOverHTTP(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	people := &accounts.Accounts{DB: s.Library.DB}
	h, err := httpapi.New(httpapi.Config{Accounts: people, Origin: s.Origin, Log: s.Log, Packs: []func(*httpapi.Routes){s.Routes(people)}})
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w
	}
	var r Reply
	if w := get("/api/find?q=DEMO+leadership+recently"); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &r) != nil || len(r.Results) == 0 {
		t.Fatalf("find: %d %s", w.Code, w.Body)
	}
	link, _ := url.Parse(r.Results[0].TraceURL)
	if link.Host != "trace.example" || link.Query().Get("q") != "DEMO leadership recently" {
		t.Errorf("link: %s", link)
	}

	w := get("/api" + link.Path + "/original?" + link.RawQuery)
	policy := w.Header().Get("Content-Security-Policy")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `<mark id="passage">`) || strings.Contains(w.Body.String(), "<script") ||
		!strings.Contains(policy, "default-src 'none'") || !strings.Contains(policy, "sandbox") {
		t.Errorf("original: %d, policy %q\n%s", w.Code, policy, w.Body)
	}

	var p Part
	if w := get("/api" + link.Path + "?start=10&max=500"); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &p) != nil {
		t.Fatalf("document: %d %s", w.Code, w.Body)
	}
	if p.Ticker != "DEMO" || p.ReportDate == "" || p.StartByte != 10 || p.EndByte != 510 || len(p.Text) != 500 || *p.NextStart != 510 {
		t.Errorf("part: %+v", p)
	}
	for path, want := range map[string]int{"/api/documents/999": 404, "/api/documents/x": 404, "/api/documents/1?start=-1": 400, "/api/find?q=DEMO&limit=x": 400, "/api/find": 200} {
		if w := get(path); w.Code != want {
			t.Errorf("%s: got %d, want %d: %s", path, w.Code, want, w.Body)
		}
	}
	limited := false
	for range 40 {
		limited = limited || get("/api/find?q=x").Code == http.StatusTooManyRequests
	}
	if !limited {
		t.Error("searching has no limit")
	}
}

// Saved results are shown while newer ones are on their way, but never as final.
func TestOldResultsAreNotFinal(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)
	questions := []string{"Demo Motors leadership", "DEMO revenue"}
	for _, q := range questions {
		search(t, s, q)
	}
	open := make(chan struct{})
	fake.Before = func(*http.Request) int { <-open; return 0 }
	defer close(open)
	s.Now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	for _, q := range questions {
		r, err := s.Find(t.Context(), anyone, Asked{Q: q}, 200*time.Millisecond)
		if err != nil || r.Status != Fetching || r.RetryAfter == 0 || len(r.Results) == 0 {
			t.Errorf("%s: %s, %d results, %v", q, r.Status, len(r.Results), err)
		}
	}
}

// Ordinary dates can lead to the wrong year, so they must not be used too early.
func TestAFiscalYearWaitsForItsDates(t *testing.T) {
	t.Parallel()
	open := make(chan struct{})
	s := service(t, &sectest.SEC{Before: func(r *http.Request) int {
		if strings.Contains(r.URL.Path, "companyfacts") {
			<-open
		}
		return 0
	}})
	questions := []string{"DEMO risks fiscal 2025", "DEMO 10-K 2025"} // the second only lists reports
	for _, q := range questions {
		r, err := s.Find(t.Context(), anyone, Asked{Q: q}, 300*time.Millisecond)
		if err != nil || r.Status != Fetching || len(r.Results) != 0 || strings.Contains(r.Note, "ordinary dates") {
			t.Errorf("%s, while waiting: %s, %d results, %q, %v", q, r.Status, len(r.Results), r.Note, err)
		}
	}
	close(open)
	for _, q := range questions {
		if r := search(t, s, q); r.Status == Fetching || len(r.Results) == 0 || strings.Contains(r.Note, "ordinary dates") {
			t.Errorf("%s, asked again: %s, %d results, %q", q, r.Status, len(r.Results), r.Note)
		}
	}
}

func TestAFullLineIsNotAFinalAnswer(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)
	if _, err := s.Library.Companies(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.Library.WantList(anyone, 1).Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	open := make(chan struct{})
	defer close(open)
	fake.Before = func(*http.Request) int { <-open; return 0 }
	for i := range 12 {
		s.Library.WantFiling(anyone, sec.Company{CIK: 9, Name: "Other"}, sec.Filing{CIK: 9, Accession: fmt.Sprintf("0000000009-26-%06d", i), FilingDate: "2026-01-01"})
	}
	r, err := s.Find(t.Context(), anyone, Asked{Q: "Demo Motors leadership"}, 200*time.Millisecond)
	if err != nil || r.Status != Fetching || r.RetryAfter != retryBusy || len(r.Searched.Failed) != 0 {
		t.Errorf("%s, retry after %d, %v", r.Status, r.RetryAfter, err)
	}
}

func TestAFirstStartDoesntHoldUpSearches(t *testing.T) {
	t.Parallel()
	open := make(chan struct{})
	defer close(open)
	s := service(t, &sectest.SEC{Before: func(*http.Request) int { <-open; return 0 }})
	go s.Library.Companies(t.Context())
	time.Sleep(100 * time.Millisecond)
	type answer struct {
		r   Reply
		err error
	}
	got := make(chan answer, 1)
	go func() {
		r, err := s.Find(t.Context(), anyone, Asked{Q: "DEMO risks"}, 200*time.Millisecond)
		got <- answer{r, err}
	}()
	select {
	case a := <-got:
		if a.err != nil || a.r.Status != Fetching {
			t.Errorf("%s, %v", a.r.Status, a.err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the search waited for the company list")
	}
}
