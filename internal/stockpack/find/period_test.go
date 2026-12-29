package find

import (
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/figures"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

// octoberYear is a company like Apple, whose first quarter ends in December.
const octoberYear = `{"cik": 1, "filings": [
	{"accession": "0000000001-26-000003", "form": "10-Q", "filed": "2026-05-01", "year": 2026},
	{"accession": "0000000001-26-000002", "form": "10-Q", "filed": "2026-01-30", "year": 2026},
	{"accession": "0000000001-25-000001", "form": "10-K", "filed": "2025-10-31", "year": 2025}],
	"tags": {"NetIncomeLoss": {"USD": [
		{"s": "2025-09-28", "e": "2026-03-28", "v": "254940000000", "f": 0},
		{"s": "2025-12-28", "e": "2026-03-28", "v": "111184000000", "f": 0},
		{"s": "2025-09-28", "e": "2025-12-27", "v": "143756000000", "f": 1},
		{"s": "2024-09-29", "e": "2025-09-27", "v": "416161000000", "f": 2}]}}}`

func TestANamedQuarterIsTheCompanysOwn(t *testing.T) {
	t.Parallel()
	facts, err := figures.Read([]byte(octoberYear))
	if err != nil {
		t.Fatal(err)
	}
	co := &sec.Company{CIK: 1, Ticker: "AAPL", Name: "Apple Inc."}
	for name, tc := range map[string]struct {
		p                  ask.Period
		from, label, offer string
	}{
		"without a year": {ask.Period{Year: 2026, Quarter: 1, AnyYear: true}, "2025-09-28",
			"the company's own Q1 2026: Sep 28, 2025 to Dec 27, 2025", "$AAPL earnings calendar Q1 2026"},
		"with one": {ask.Period{Year: 2026, Quarter: 1}, "2025-09-28",
			"the company's own Q1 2026: Sep 28, 2025 to Dec 27, 2025", "$AAPL earnings calendar Q1 2026"},
		"calendar":            {ask.Period{Year: 2026, Quarter: 1, Calendar: true}, "2025-12-28", "covers calendar Q1 2026", ""},
		"its year is no news": {ask.Period{Year: 2025}, "2024-09-29", "the company's own 2025: Sep 29, 2024 to Sep 27, 2025", ""},
	} {
		tc.p.Basis = "covers"
		q := ask.Question{Company: co, Topic: "earnings", Period: &tc.p}
		var r Reply
		got := r.explainPeriod(facts, q, wanted(q))
		if got == nil || got.From != tc.from || got.Label != tc.label || got.AnyYear {
			t.Errorf("%s: got %+v", name, got)
		}
		offer := ""
		for _, s := range r.Suggestions {
			offer += s.Q
		}
		if offer != tc.offer || (offer != "") != strings.Contains(r.Note, "not the calendar's") {
			t.Errorf("%s: offers %q and says %q", name, offer, r.Note)
		}
	}
}

// Tesla's list: numbers of cars sold come under the same section as results.
func TestResultsArentTheNextQuarters(t *testing.T) {
	t.Parallel()
	list := sec.List{Filings: []sec.Filing{
		filing("8-K", "2026-07-22", "2026-07-22", "2.02"), filing("8-K", "2026-07-02", "2026-07-02", "2.02"),
		filing("8-K", "2026-04-22", "2026-04-22", "2.02"), filing("8-K", "2026-04-02", "2026-04-02", "2.02"),
	}}
	var got []string
	for _, f := range resultsBetween(list, "2026-03-31", lastResults("2026-03-31")) {
		got = append(got, f.FilingDate)
	}
	if strings.Join(got, " ") != "2026-04-22 2026-04-02" {
		t.Errorf("got %v", got)
	}
}
