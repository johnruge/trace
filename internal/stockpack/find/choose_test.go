package find

import (
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
)

func filing(form, filed, report string, items ...string) sec.Filing {
	return sec.Filing{Form: form, FilingDate: filed, ReportDate: report, Items: items}
}

// These follow real companies' dates, which the invented one's are too tidy to test.
func TestChoose(t *testing.T) {
	t.Parallel()
	retailer := []sec.Filing{ // its year ends around the end of January
		filing("8-K", "2025-05-21", "2025-05-21", "2.02"), filing("10-Q", "2025-05-30", "2025-05-03"),
		filing("10-K", "2025-03-12", "2025-02-01"), filing("8-K", "2025-03-04", "2025-03-04", "2.02"),
		filing("8-K", "2024-11-20", "2024-11-20", "2.02"), filing("10-Q", "2024-11-27", "2024-11-02"),
	}
	carmaker := []sec.Filing{
		filing("10-K", "2026-01-29", "2025-12-31"), filing("8-K", "2026-01-28", "2026-01-28", "2.02"),
		filing("10-Q", "2025-10-23", "2025-09-30"), filing("10-K/A", "2025-04-30", "2024-12-31"), filing("10-K", "2025-01-30", "2024-12-31"),
	}
	covers := func(from, to string, quarter int) *ask.Period {
		return &ask.Period{Basis: "covers", From: from, To: to, Year: 2025, Quarter: quarter}
	}
	for name, tc := range map[string]struct {
		list []sec.Filing
		q    ask.Question
		want string // filing dates
	}{
		"results filed in March are the fourth quarter's":  {retailer, ask.Question{Topic: "earnings", Period: covers("2024-10-01", "2024-12-31", 4)}, "2025-03-04"},
		"and not the next one's":                           {retailer, ask.Question{Topic: "earnings", Period: covers("2025-01-01", "2025-03-31", 1)}, "2025-05-21"},
		"a quarter isn't in the annual report":             {carmaker, ask.Question{Topic: "discussion", Period: covers("2025-07-01", "2025-09-30", 3)}, "2025-10-23"},
		"unless it is the last":                            {carmaker, ask.Question{Topic: "discussion", Period: covers("2025-10-01", "2025-12-31", 4)}, "2026-01-29"},
		"guidance comes before its year":                   {carmaker, ask.Question{Topic: "guidance", Period: covers("2026-01-01", "2026-12-31", 0)}, "2026-01-28"},
		"an amendment doesn't replace the report it is of": {carmaker[3:], ask.Question{Topic: "properties"}, "2025-04-30 2025-01-30"},
	} {
		var got []string
		for _, f := range choose(sec.List{Filings: tc.list}, tc.q, sectest.Day).filings {
			got = append(got, f.FilingDate)
		}
		if strings.Join(got, " ") != tc.want {
			t.Errorf("%s: got %v, want %s", name, got, tc.want)
		}
	}
}

// "Full year" says which results, not that one announcement is enough.
func TestFullYearReadsEveryAnnouncement(t *testing.T) {
	t.Parallel()
	ix := sec.NewIndex([]sec.Company{{CIK: 1, Ticker: "DEMO", Name: "Demo Motors, Inc."}})
	list := sec.List{Filings: []sec.Filing{
		filing("8-K", "2026-12-10", "2026-12-10", "7.01"), filing("8-K", "2026-10-25", "2026-10-25", "2.02"), filing("8-K", "2026-01-25", "2026-01-25", "2.02"),
	}}
	for _, about := range []string{"results", "guidance"} {
		plain := choose(list, ask.Read(ix, "DEMO "+about, ask.Given{}, sectest.Day), sectest.Day)
		full := choose(list, ask.Read(ix, "DEMO full year "+about, ask.Given{}, sectest.Day), sectest.Day)
		if len(full.filings) < 2 || len(full.filings) != len(plain.filings) {
			t.Errorf("%s: %d filings, but %d for the full year", about, len(plain.filings), len(full.filings))
		}
	}
}
