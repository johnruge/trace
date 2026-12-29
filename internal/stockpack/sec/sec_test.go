package sec_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
)

func TestCleanTicker(t *testing.T) {
	for in, want := range map[string]string{"tsla": "TSLA", " $TSLA ": "TSLA", "brk.b": "BRK-B", "F": "F"} {
		if got, ok := sec.CleanTicker(in); !ok || got != want {
			t.Errorf("%q: got %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "why did Tesla drop?", "../etc", "123", "TOOLONGNAME", "A B"} {
		if _, ok := sec.CleanTicker(in); ok {
			t.Errorf("%q was accepted", in)
		}
	}
}

func TestCompaniesAreLargestFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		all, err := sec.New("test@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{}).Companies(t.Context())
		if err != nil || len(all) != 2 || all[0] != (sec.Company{CIK: 1, Ticker: "DEMO", Name: "Demo Motors, Inc."}) {
			t.Fatalf("got %+v, %v", all, err)
		}
	})
}

func TestIdentifiesItselfToTheSEC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &sectest.SEC{Before: func(r *http.Request) int {
			if got := r.Header.Get("User-Agent"); got != "Trace test@example.com" {
				t.Errorf("User-Agent %q", got)
			}
			return 0
		}}
		if _, err := sec.New("test@example.com", fetch.MemoryLimit(sec.Every), fake).Companies(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestListKeepsOnlyWantedForms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &sectest.SEC{}
		got, err := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), fake).List(t.Context(), 1)
		if err != nil || len(got.Filings) != len(fake.Filings())-2 {
			t.Fatalf("got %d filings, %v", len(got.Filings), err)
		}
		for i, f := range got.Filings {
			if !strings.HasPrefix(f.Form, "8-K") && !strings.HasPrefix(f.Form, "10-") {
				t.Errorf("kept form %s", f.Form)
			}
			if i > 0 && f.FilingDate > got.Filings[i-1].FilingDate {
				t.Error("not newest first")
			}
		}
		if f := got.Filings[0]; f.FilingDate != "2026-12-25" || f.ReportDate != "2026-12-23" || strings.Join(f.Items, " ") != "7.01 9.01" {
			t.Errorf("newest: %+v", f)
		}
		if oldest := got.Filings[len(got.Filings)-1].FilingDate; got.ReachesBackTo != oldest {
			t.Errorf("reaches back to %s, want %s", got.ReachesBackTo, oldest)
		}
	})
}

// earnings is the newest 8-K with results, which has a press release.
func earnings(t *testing.T, c *sec.Client) sec.Filing {
	list, err := c.List(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list.Filings {
		if len(f.Items) > 0 && f.Items[0] == "2.02" {
			return f
		}
	}
	t.Fatal("no earnings filing")
	return sec.Filing{}
}

func TestEarningsFilingIncludesPressRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{})
		f := earnings(t, c)
		docs, _, err := c.Documents(t.Context(), f)
		if err != nil {
			t.Fatal(err)
		}
		if len(docs) != 2 || docs[1].Type != "EX-99.1" {
			t.Fatalf("got %d documents: %+v", len(docs), docs)
		}
		// The table links to another site; we must build the SEC address ourselves.
		if want := "https://www.sec.gov/Archives/edgar/data/1/" + strings.ReplaceAll(f.Accession, "-", "") + "/ex99-1.htm"; docs[1].URL != want {
			t.Errorf("url %s", docs[1].URL)
		}
		wantMain := "Item 2.02 Results of Operations and Financial Condition.\n\nDemo Motors issued a press release with its quarterly results, attached as Exhibit 99.1.\n"
		if !strings.HasPrefix(docs[0].Text, wantMain) || strings.Contains(docs[0].Text, "hidden tag") || strings.Contains(docs[0].Text, "never shown") {
			t.Errorf("main text:\n%q\nwant\n%q", docs[0].Text, wantMain)
		}
		// Each row of a table is one line, so that numbers stay beside their names.
		wantRelease := "Three Months Ended September 30,\n2026 2025\nTotal revenue $ 4,100 $ 3,500\nNet income $ 410 $ 350\nEarnings per share:\nDiluted $ 4.10 $ 3.50\n"
		if !strings.HasPrefix(docs[1].Text, "Demo Motors reports results for the quarter ended September 30, 2026\n\n") || !strings.Contains(docs[1].Text, wantRelease) {
			t.Errorf("release text:\n%q\nwant\n%q", docs[1].Text, wantRelease)
		}
	})
}

func TestAcceptedTimeComesFromTheFilingPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{})
		list, err := c.List(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		// 4:05 pm in New York is a different UTC hour in winter and in summer.
		for _, f := range list.Filings[:6] {
			_, at, err := c.Documents(t.Context(), f)
			if err != nil || at.In(sec.NewYork).Format(time.DateTime) != f.FilingDate+" 16:05:12" {
				t.Errorf("%s filed %s: got %v, %v", f.Form, f.FilingDate, at.UTC(), err)
			}
		}
	})
}

func TestRefusalIsReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{Before: func(*http.Request) int { return 403 }})
		if _, err := c.Companies(t.Context()); !errors.Is(err, fetch.ErrRefused) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestText(t *testing.T) {
	for name, tc := range map[string]struct{ in, kind, want string }{
		"old Windows encoding": {"<html><body>It\x92s 5\x96 6</body></html>", "text/html", "It’s 5– 6"},
		"plain text file":      {"A  < B\n\n\n\nNext", "text/plain", "A < B\n\nNext"},
		"zero bytes":           {"a\x00b", "text/plain; charset=utf-8", "ab"},
	} {
		if got, err := sec.Text([]byte(tc.in), tc.kind); err != nil || got != tc.want {
			t.Errorf("%s: got %q, %v; want %q", name, got, err, tc.want)
		}
	}
}
