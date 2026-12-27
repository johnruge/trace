package sec_test

import (
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
	"net/http"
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

func TestCompanyListIsDownloadedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fake := &sectest.SEC{}
		c := sec.New("test@example.com", fetch.MemoryLimit(sec.Every), fake)
		co, err := c.Company(t.Context(), "DEMO")
		if err != nil || co.CIK != 1 || co.Name != "Demo Motors, Inc." {
			t.Fatalf("got %+v, %v", co, err)
		}
		if _, err := c.Company(t.Context(), "NOPE"); !errors.Is(err, sec.ErrUnknownTicker) {
			t.Fatalf("got %v", err)
		}
		if n := len(fake.Requests()); n != 1 {
			t.Fatalf("made %d requests, want 1", n)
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
		if _, err := sec.New("test@example.com", fetch.MemoryLimit(sec.Every), fake).Company(t.Context(), "DEMO"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestRecentKeepsOnlyWantedForms(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		got, err := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{}).Recent(t.Context(), 1, 10)
		if err != nil || len(got) != 10 {
			t.Fatalf("got %d filings, %v", len(got), err)
		}
		for i, f := range got {
			if !strings.HasPrefix(f.Form, "8-K") && !strings.HasPrefix(f.Form, "10-") {
				t.Errorf("kept form %s", f.Form)
			}
			if i > 0 && f.FilingDate > got[i-1].FilingDate {
				t.Error("not newest first")
			}
		}
		if got[0].Accession != sectest.EarningsAccession || len(got[0].Items) != 2 {
			t.Errorf("newest: %+v", got[0])
		}
	})
}

func TestEarningsFilingIncludesPressRelease(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		docs, _, err := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{}).Documents(t.Context(),
			sec.Filing{Accession: sectest.EarningsAccession, CIK: 1, Form: "8-K", PrimaryDoc: "main.htm"})
		if err != nil {
			t.Fatal(err)
		}
		if len(docs) != 2 || docs[1].Type != "EX-99.1" {
			t.Fatalf("got %d documents: %+v", len(docs), docs)
		}
		// The table links to another site; we must build the SEC address ourselves.
		if want := "https://www.sec.gov/Archives/edgar/data/1/000000000126000003/ex99-1.htm"; docs[1].URL != want {
			t.Errorf("url %s", docs[1].URL)
		}
		wantMain := "Item 2.02 Results of Operations\n\nOn December 28, Demo Motors issued a press release."
		if docs[0].Text != wantMain {
			t.Errorf("main text:\n%q\nwant\n%q", docs[0].Text, wantMain)
		}
		wantRelease := "Demo Motors lowers its full-year forecast\n\nRevenue $ 4.1 billion\nDeliveries 81,000\n\n“Demand was weaker than we planned for,” said the chief executive."
		if docs[1].Text != wantRelease {
			t.Errorf("release text:\n%q\nwant\n%q", docs[1].Text, wantRelease)
		}
	})
}

func TestAcceptedTimeComesFromTheFilingPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{})
		recent, err := c.Recent(t.Context(), 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		// 4:05 pm in New York is a different UTC hour in winter and in summer.
		for _, i := range []int{0, 9} {
			f := recent[i]
			want := f.FilingDate + map[int]string{0: "T21:05:12Z", 9: "T20:05:12Z"}[i]
			_, at, err := c.Documents(t.Context(), f)
			if err != nil || at.UTC().Format(time.RFC3339) != want {
				t.Errorf("%s: got %v, %v; want %s", f.Form, at.UTC(), err, want)
			}
		}
	})
}

func TestRefusalIsReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := sec.New("t@example.com", fetch.MemoryLimit(sec.Every), &sectest.SEC{Before: func(*http.Request) int { return 403 }})
		if _, err := c.Company(t.Context(), "DEMO"); !errors.Is(err, fetch.ErrRefused) {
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
