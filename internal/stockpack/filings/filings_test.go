package filings

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
	"github.com/johnruge/trace/internal/store/storetest"
)

var (
	demo   = sec.Company{CIK: 1, Ticker: "DEMO", Name: "Demo Motors, Inc."}
	anyone = Visitor{Key: "someone"}
	plenty = Limits{Requests: 1000, Bytes: 1 << 30, DatabaseBytes: 1 << 40}
)

func library(t *testing.T, fake *sectest.SEC, limits Limits) *Library {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(t.Context(), storetest.New(t), sec.New("test@example.com", fetch.MemoryLimit(time.Millisecond), fake), log, limits)
}

func count(t *testing.T, l *Library, table string) (n int) {
	t.Helper()
	q := map[string]string{"filings": "SELECT count(*) FROM filings", "documents": "SELECT count(*) FROM documents",
		"requests": "SELECT coalesce(sum(requests), 0) FROM fetch_budget"}[table]
	if err := l.DB.QueryRow(context.Background(), q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// listed downloads the invented company's list and returns it.
func listed(t *testing.T, l *Library) sec.List {
	t.Helper()
	if err := l.WantList(anyone, 1).Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	list, checked, err := l.List(t.Context(), 1)
	if err != nil || len(list.Filings) < 10 || time.Since(checked) > time.Minute {
		t.Fatalf("%d filings, checked %v, %v", len(list.Filings), checked, err)
	}
	return list
}

func TestManyAskingForOneFilingDownloadItOnce(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	l := library(t, fake, plenty)
	f := listed(t, l).Filings[0]
	before := len(fake.Requests())

	impatient, leave := context.WithCancel(t.Context())
	first := l.WantFiling(anyone, demo, f)
	leave() // the first to ask closes the page; the rest still get it
	first.Wait(impatient)
	jobs := map[*Job]bool{first: true}
	for range 50 {
		jobs[l.WantFiling(anyone, demo, f)] = true
	}
	for j := range jobs {
		if err := j.Wait(t.Context()); err != nil {
			t.Error(err)
		}
	}
	if n := count(t, l, "filings"); n != 1 {
		t.Errorf("saved %d filings", n)
	}
	// The filing's page, its main document and one press release.
	if n := len(fake.Requests()) - before; n != 3*len(jobs) {
		t.Errorf("made %d requests", n)
	}
	docs, err := l.Documents(t.Context(), f.Accession)
	if err != nil || len(docs) != 2 || !strings.Contains(docs[0].Text, "door latch") {
		t.Fatalf("%v, %v", docs, err)
	}
	info, _, original, err := l.Original(t.Context(), docs[1].ID)
	if err != nil || info.Type != "EX-99.1" || info.Filed != f.FilingDate || len(info.SHA256) != 64 || !strings.Contains(string(original), "<table>") {
		t.Errorf("%+v, %v", info, err)
	}
}

func TestAFilingIsSavedWholeOrNotAtAll(t *testing.T) {
	t.Parallel()
	l := library(t, &sectest.SEC{Before: func(r *http.Request) int {
		if strings.HasSuffix(r.URL.Path, "ex99-1.htm") {
			return 404
		}
		return 0
	}}, plenty)
	f := listed(t, l).Filings[0]
	if err := l.WantFiling(anyone, demo, f).Wait(t.Context()); !errors.Is(err, fetch.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if count(t, l, "filings") != 0 || count(t, l, "documents") != 0 {
		t.Error("saved half a filing")
	}
	// It isn't tried again straight away.
	before := count(t, l, "requests")
	if err := l.WantFiling(anyone, demo, f).Wait(t.Context()); !errors.Is(err, fetch.ErrNotFound) || count(t, l, "requests") != before {
		t.Errorf("tried again: %v", err)
	}
}

func TestLimitsOnDownloads(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		limits  Limits
		visitor Visitor
		want    error
	}{
		"the site's requests": {Limits{Requests: 1, Bytes: 1 << 30, DatabaseBytes: 1 << 40}, Visitor{Key: "new"}, fetch.ErrBudget},
		"the site's bytes":    {Limits{Requests: 1000, Bytes: 1, DatabaseBytes: 1 << 40}, Visitor{Key: "new"}, fetch.ErrBudget},
		"a full disk":         {Limits{Requests: 1000, Bytes: 1 << 30, DatabaseBytes: 1}, anyone, ErrFull},
		"another website":     {plenty, Visitor{Key: "x", SavedOnly: true}, ErrOff},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := library(t, &sectest.SEC{}, tc.limits)
			f := listed(t, l).Filings[0]
			if err := l.WantFiling(tc.visitor, demo, f).Wait(t.Context()); !errors.Is(err, tc.want) || Reason(err) == "The download didn't work." {
				t.Errorf("got %v", err)
			}
			if n := count(t, l, "filings"); n != 0 {
				t.Errorf("saved %d filings", n)
			}
		})
	}
}

func TestOneVisitorCantUseEveryonesDownloads(t *testing.T) {
	t.Parallel()
	l := library(t, &sectest.SEC{}, plenty)
	do := func(context.Context) error { return nil }
	for i := range perHour {
		if err := l.want(anyone, string(rune('a'+i)), do).Wait(t.Context()); err != nil {
			t.Fatalf("download %d: %v", i+1, err)
		}
	}
	if err := l.want(anyone, "more", do).Wait(t.Context()); !errors.Is(err, ErrVisitor) {
		t.Errorf("got %v", err)
	}
	for _, v := range []Visitor{{Key: "someone else"}, {Key: "someone", Member: true}} {
		if err := l.want(v, "more", do).Wait(t.Context()); err != nil {
			t.Errorf("%+v: %v", v, err)
		}
	}
}

func TestOneVisitorsShare(t *testing.T) {
	t.Parallel()
	limits := plenty
	limits.Requests = 100 // so a guest may cause 10, and a member 25
	l := library(t, &sectest.SEC{}, limits)
	for i, v := range []Visitor{{Key: "guest"}, {Key: "account 1", Address: "home", Member: true}} {
		var err error
		for n := 0; err == nil && n < 60; n++ {
			err = l.want(v, fmt.Sprint(i, n), func(ctx context.Context) error {
				_, err := l.SEC.List(ctx, 1)
				return err
			}).Wait(t.Context())
		}
		if !errors.Is(err, ErrVisitor) {
			t.Errorf("%s: %v", v.Key, err)
		}
	}
	if n := count(t, l, "requests"); n != 10+25 {
		t.Errorf("used %d of the site's requests", n)
	}
	nothing := func(context.Context) error { return nil }
	if err := l.want(Visitor{Key: "account 2", Address: "home", Member: true}, "x", nothing).Wait(t.Context()); !errors.Is(err, ErrVisitor) {
		t.Errorf("a second account got more: %v", err)
	}

	// Nobody can fill the line alone.
	hold := make(chan struct{})
	var last *Job
	for n := range linePlace + 1 {
		last = l.want(Visitor{Key: "many"}, fmt.Sprint("held", n), func(context.Context) error { <-hold; return nil })
	}
	if err := last.Wait(t.Context()); !errors.Is(err, ErrBusy) {
		t.Errorf("one more than allowed: %v", err)
	}
	other := l.want(Visitor{Key: "other"}, "other", nothing)
	close(hold)
	if err := other.Wait(t.Context()); err != nil {
		t.Errorf("someone else: %v", err)
	}
}

// Otherwise someone who asks again at once can be told that the line is full.
func TestAFinishedDownloadHasLeftTheLine(t *testing.T) {
	t.Parallel()
	l := library(t, &sectest.SEC{}, plenty)
	w := &l.work
	for n := range 100 {
		v := Visitor{Key: fmt.Sprint("visitor ", n)}
		if err := l.want(v, "quick", func(context.Context) error { return nil }).Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		w.mu.Lock()
		mine, all := l.useOf(v.Key).waiting, w.visitors.Load()
		w.mu.Unlock()
		if mine != 0 || all != 0 {
			t.Fatalf("download %d is done, but %d of the visitor's and %d of everyone's are in line", n, mine, all)
		}
	}
}

func TestAFilingThatIsTooLargeIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	l := library(t, fake, plenty)
	greedy := func(ctx context.Context) error {
		for {
			if _, err := l.SEC.List(ctx, 1); err != nil {
				return err
			}
		}
	}
	for range 2 {
		if err := l.want(anyone, "huge", greedy).Wait(t.Context()); !TooLarge(err) {
			t.Fatalf("got %v", err)
		}
	}
	if n := len(fake.Requests()); n != jobRequests {
		t.Errorf("made %d requests", n)
	}
}

func TestARefusalCostsVisitorsNothing(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{Before: func(*http.Request) int { return 403 }}
	l := library(t, fake, plenty)
	for range perHour + 5 {
		if err := l.WantList(anyone, 1).Wait(t.Context()); !errors.Is(err, fetch.ErrRefused) {
			t.Fatalf("got %v", err)
		}
	}
	if n := count(t, l, "requests"); n != 1 || len(fake.Requests()) != 1 {
		t.Errorf("counted %d, sent %d", n, len(fake.Requests()))
	}
}

func TestAnOldCompanyListIsReplacedOnce(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	l := library(t, fake, plenty)
	old, err := l.Companies(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.DB.Exec(t.Context(), `UPDATE sec_lists SET checked_at = checked_at - interval '2 days'`); err != nil {
		t.Fatal(err)
	}
	l.names.checked = l.names.checked.Add(-48 * time.Hour)
	for range 100 {
		if _, err := l.Companies(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for l.work.visitors.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
	l.names.looked = time.Time{} // a minute later
	if ix, err := l.Companies(t.Context()); err != nil || ix == old {
		t.Errorf("still the old list, %v", err)
	}
	if n := len(fake.Requests()); n != 2 {
		t.Errorf("made %d requests", n)
	}
}

func TestPartsOfATextCutNoCharacter(t *testing.T) {
	t.Parallel()
	l := library(t, &sectest.SEC{}, plenty)
	const text = "aé€😀b"
	_, err := l.DB.Exec(t.Context(), `INSERT INTO companies (cik, name) VALUES (1, 'x')`)
	if err == nil {
		_, err = l.DB.Exec(t.Context(), `INSERT INTO filings (accession, cik, form, filing_date, accepted_raw, items) VALUES ('a', 1, '8-K', '2026-01-01', '', '{}')`)
	}
	var id int64
	if err == nil {
		err = l.DB.QueryRow(t.Context(), `INSERT INTO documents (accession, name, doc_type, url, content, sha256, body_text)
			VALUES ('a', 'a', '8-K', 'u', '', '', $1) RETURNING id`, text).Scan(&id)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, part, at, _, err := l.Text(t.Context(), id, 3_000_000_000, 500); err != nil || part != "" || at != len(text) {
		t.Errorf("from far past the end: %q at %d, %v", part, at, err)
	}
	for start := -1; start <= len(text)+2; start++ {
		for most := 4; most <= len(text)+2; most++ {
			_, part, at, total, err := l.Text(t.Context(), id, start, most)
			if err != nil || total != len(text) || at > max(start, 0) || len(part) > most || !utf8.ValidString(part) || text[at:at+len(part)] != part ||
				part == "" && at < total {
				t.Fatalf("from %d, %d bytes: %q at %d of %d, %v", start, most, part, at, total, err)
			}
		}
	}
}

func TestRetriesCountTowardsTheAllowance(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{Before: func(*http.Request) int { return 500 }}
	l := library(t, fake, plenty)
	if err := l.WantList(anyone, 1).Wait(t.Context()); err == nil {
		t.Fatal("no error")
	}
	if sent, counted := len(fake.Requests()), count(t, l, "requests"); sent < 2 || sent != counted {
		t.Errorf("sent %d, counted %d", sent, counted)
	}
}

func TestAPanicFailsOnlyItsJob(t *testing.T) {
	t.Parallel()
	l := library(t, &sectest.SEC{}, plenty)
	if err := l.want(anyone, "bad", func(context.Context) error { panic("strange file") }).Wait(t.Context()); err == nil {
		t.Error("no error")
	}
	listed(t, l)
}

func TestKeepReady(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{Today: time.Now()}
	l := library(t, fake, plenty)
	if err := l.round(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	list, _, err := l.List(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := likely(list, time.Now())
	if left, err := l.missing(t.Context(), want); err != nil || len(left) != 0 || len(want) < 6 {
		t.Errorf("%d of %d missing, %v", len(left), len(want), err)
	}
	if facts, _, err := l.Figures(t.Context(), 1); err != nil || facts == nil {
		t.Errorf("figures: %v, %v", facts, err)
	}
	if n := count(t, l, "requests"); n > 1 { // only the company list
		t.Errorf("used %d of the visitors' requests", n)
	}
	before := len(fake.Requests())
	if err := l.round(t.Context(), 1); err != nil || len(fake.Requests()) != before {
		t.Errorf("a second round made %d requests, %v", len(fake.Requests())-before, err)
	}
}

func TestTheCompanyListSurvivesARestartWithoutTheSEC(t *testing.T) {
	t.Parallel()
	first := library(t, &sectest.SEC{}, plenty)
	if _, err := first.Companies(t.Context()); err != nil {
		t.Fatal(err)
	}
	down := &sectest.SEC{Before: func(*http.Request) int { return 403 }}
	second := New(t.Context(), first.DB, sec.New("test@example.com", fetch.MemoryLimit(time.Millisecond), down), first.Log, plenty)
	if _, err := second.DB.Exec(t.Context(), `UPDATE sec_lists SET checked_at = checked_at - interval '3 days'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if ix, err := second.Companies(t.Context()); err != nil || ix == nil {
			t.Fatalf("got %v, %v", ix, err)
		}
	}
}

func TestAppCannotChangeSavedEvidence(t *testing.T) {
	t.Parallel()
	l := library(t, &sectest.SEC{}, plenty)
	for _, q := range []string{"UPDATE documents SET body_text = 'x'", "DELETE FROM documents", "DELETE FROM filings", "DROP TABLE documents"} {
		if _, err := l.DB.Exec(t.Context(), q); err == nil {
			t.Errorf("allowed: %s", q)
		}
	}
}
