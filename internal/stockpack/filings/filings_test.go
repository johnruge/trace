package filings

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
	"github.com/johnruge/trace/internal/store/storetest"
)

func service(t *testing.T, fake *sectest.SEC) *Service {
	return &Service{DB: storetest.New(t), SEC: sec.New("test@example.com", fetch.MemoryLimit(sec.Every), fake), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func count(t *testing.T, s *Service, table string) (n int) {
	t.Helper()
	q := map[string]string{"filings": "SELECT count(*) FROM filings", "documents": "SELECT count(*) FROM documents"}[table]
	if err := s.DB.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLookupSavesOnceEvenWhenRepeated(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)

	var wg sync.WaitGroup // two at the same time, then one after
	for range 2 {
		wg.Go(func() {
			if r, err := s.Lookup(t.Context(), "DEMO"); err != nil || len(r.Filings) != 10 || len(r.Failed) != 0 {
				t.Errorf("got %d filings, %d failed, %v", len(r.Filings), len(r.Failed), err)
			}
		})
	}
	wg.Wait()
	filings, docs, before := count(t, s, "filings"), count(t, s, "documents"), len(fake.Requests())
	r, err := s.Lookup(t.Context(), "DEMO")
	if err != nil || r.NewCount != 0 {
		t.Fatalf("repeat: %d new, %v", r.NewCount, err)
	}
	if count(t, s, "filings") != filings || filings != 10 || count(t, s, "documents") != docs {
		t.Error("repeat changed what was saved")
	}
	if extra := len(fake.Requests()) - before; extra != 1 {
		t.Errorf("repeat made %d requests, want only the filing list", extra)
	}

	d, err := s.Document(t.Context(), r.Filings[0].Documents[1].ID)
	if err != nil || d.Type != "EX-99.1" || !strings.Contains(d.Text, "lowers its full-year forecast") || len(d.SHA256) != 64 {
		t.Errorf("press release: %+v, %v", d, err)
	}
}

func TestAcceptedTimeIsSaved(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	// The previous version of the app saves filings without the time.
	_, err := s.DB.Exec(t.Context(), `INSERT INTO companies VALUES (1, 'Demo')`)
	if err == nil {
		_, err = s.DB.Exec(t.Context(), `INSERT INTO filings (accession, cik, form, filing_date, accepted_raw)
			VALUES ($1, 1, '8-K', '2026-12-28', '2026-12-28T16:05:12.000Z')`, sectest.EarningsAccession)
	}
	if err == nil {
		_, err = s.DB.Exec(t.Context(), `INSERT INTO documents (accession, name, doc_type, url, content, sha256, body_text)
			VALUES ($1, 'main.htm', '8-K', '', '', '', '')`, sectest.EarningsAccession)
	}
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.Lookup(t.Context(), "DEMO")
	if err != nil || len(r.Filings) != 10 {
		t.Fatalf("got %d filings, %v", len(r.Filings), err)
	}
	if at := r.Filings[0].AcceptedAt; at != nil {
		t.Errorf("made up a time for an old filing: %v", at)
	}
	for _, f := range r.Filings[1:] {
		if f.AcceptedAt == nil || f.AcceptedAt.In(time.FixedZone("EST", -5*3600)).Format(time.DateOnly) != f.FilingDate {
			t.Errorf("%s filed %s: accepted %v", f.Form, f.FilingDate, f.AcceptedAt)
		}
	}
}

func TestStoppingHalfwayLeavesOnlyWholeFilings(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	fake := &sectest.SEC{}
	releases := 0
	var mu sync.Mutex
	fake.Before = func(r *http.Request) int {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "ex99-1.htm") {
			if releases++; releases == 2 {
				stop()
			}
		}
		return 0
	}
	s := service(t, fake)
	if _, err := s.Lookup(ctx, "DEMO"); err == nil {
		t.Fatal("want an error after stopping")
	}
	if n := count(t, s, "filings"); n >= 10 {
		t.Fatalf("stopping had no effect: %d filings", n)
	}
	var broken int
	err := s.DB.QueryRow(t.Context(), `SELECT count(*) FROM filings f WHERE
		(SELECT count(*) FROM documents d WHERE d.accession = f.accession)
		<> CASE WHEN f.form LIKE '8-K%' THEN 2 ELSE 1 END`).Scan(&broken)
	if err != nil || broken != 0 {
		t.Fatalf("%d incomplete filings, %v", broken, err)
	}
	if r, err := s.Lookup(t.Context(), "DEMO"); err != nil || len(r.Filings) != 10 {
		t.Fatalf("continuing: %d filings, %v", len(r.Filings), err)
	}
}

func TestOneBadFilingDoesNotHideTheRest(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{Before: func(r *http.Request) int {
		if strings.Contains(r.URL.Path, "/000000000126000003/") {
			return 404
		}
		return 0
	}})
	r, err := s.Lookup(t.Context(), "DEMO")
	if err != nil || len(r.Filings) != 9 || len(r.Failed) != 1 || r.NewCount != 9 {
		t.Fatalf("got %d saved, %d failed, %d new, %v", len(r.Filings), len(r.Failed), r.NewCount, err)
	}
}

func TestReplies(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	service(t, &sectest.SEC{}).Routes(mux)
	for _, tc := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"POST", "/api/filings/lookup", `{"query":"why did Tesla drop?"}`, 422, "not_a_ticker"},
		{"POST", "/api/filings/lookup", `{"query":"NOPE"}`, 404, "unknown_ticker"},
		{"POST", "/api/filings/lookup", `not json`, 400, "bad_request"},
		{"POST", "/api/filings/lookup", `{"query":"NEW.B"}`, 200, ""},
		{"GET", "/api/documents/999", "", 404, "not_found"},
		{"GET", "/api/documents/1%20OR%201=1", "", 404, "not_found"},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) {
			t.Errorf("%s %s: got %d %s", tc.path, tc.body, w.Code, w.Body)
		}
	}
}

func TestAppCannotChangeSavedEvidence(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	for _, q := range []string{"UPDATE documents SET body_text = 'x'", "DELETE FROM documents", "DELETE FROM filings", "DROP TABLE documents"} {
		if _, err := s.DB.Exec(t.Context(), q); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
}

func TestSavedFilingsWhenTheSECIsUnreachable(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)
	before, err := s.Lookup(t.Context(), "DEMO")
	if err != nil || before.NotChecked != "" {
		t.Fatalf("%q, %v", before.NotChecked, err)
	}
	restarted := func(status int) *Service {
		down := &sectest.SEC{Before: func(*http.Request) int { return status }}
		return &Service{DB: s.DB, SEC: sec.New("test@example.com", fetch.MemoryLimit(sec.Every), down), Log: s.Log}
	}
	for status, want := range map[int]string{403: "The SEC is refusing requests for now.", 500: "The SEC couldn't be reached."} {
		down := restarted(status)
		r, err := down.Lookup(t.Context(), "DEMO")
		if err != nil || r.NotChecked != want || !reflect.DeepEqual(r.Filings, before.Filings) || r.Company != before.Company {
			t.Errorf("%d: %d filings of %v, %q, %v", status, len(r.Filings), r.Company, r.NotChecked, err)
		}
		if l, err := down.listFilings(t.Context(), "DEMO"); err != nil || !strings.Contains(l.Shown, "Demo Motors") {
			t.Errorf("%d: the agent's list: %q, %v", status, l.Shown, err)
		}
		// Nothing is saved for this one, so there is nothing to show instead.
		if _, err := down.Lookup(t.Context(), "NEW-B"); err == nil {
			t.Errorf("%d: no error for a company that was never saved", status)
		}
	}

	// Only the company's list of filings fails.
	fake.Before = func(r *http.Request) int {
		if strings.HasPrefix(r.URL.Path, "/submissions/") {
			return 500
		}
		return 0
	}
	if r, err := s.Lookup(t.Context(), "DEMO"); err != nil || r.NotChecked == "" || len(r.Filings) != 10 {
		t.Errorf("list only: %d filings, %q, %v", len(r.Filings), r.NotChecked, err)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if _, err := s.Lookup(stopped, "DEMO"); err == nil {
		t.Error("a stopped lookup gave an answer")
	}
}

func TestATickerMovesToAnotherCompany(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	if _, err := s.DB.Exec(t.Context(), `INSERT INTO companies VALUES (1, 'Old'), (2, 'New')`); err != nil {
		t.Fatal(err)
	}
	for _, co := range []sec.Company{{CIK: 1, Ticker: "A"}, {CIK: 1, Ticker: "B"}, {CIK: 1, Ticker: "A"}, {CIK: 2, Ticker: "A"}} {
		if err := s.remember(t.Context(), co); err != nil {
			t.Fatal(err)
		}
	}
	var got string
	if err := s.DB.QueryRow(t.Context(), `SELECT string_agg(cik || array_to_string(tickers, '+'), ' ' ORDER BY cik) FROM companies`).Scan(&got); err != nil || got != "1B 2A" {
		t.Errorf("got %q, %v", got, err)
	}
}
