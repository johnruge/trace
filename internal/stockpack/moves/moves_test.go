package moves

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/johnruge/trace/internal/stockpack/filings"
)

// Invented prices around weekends, holidays and short days.
var prices = []Day{
	{"2026-07-01", 100}, {"2026-07-02", 100}, // the 3rd is a holiday this year
	{"2026-07-06", 100}, {"2026-07-07", 80},
	{"2026-11-25", 100}, {"2026-11-27", 100}, {"2026-11-30", 110},
	{"2026-12-23", 100}, {"2026-12-24", 100}, {"2026-12-28", 100},
	{"2028-07-03", 100}, {"2028-07-05", 100},
}

func accepted(t *testing.T, utc string) filings.FilingInfo {
	t.Helper()
	at, err := time.Parse(time.RFC3339, utc)
	if err != nil {
		t.Fatal(err)
	}
	return filings.FilingInfo{AcceptedAt: &at}
}

func TestFilingIsMatchedToTheDayItCouldMove(t *testing.T) {
	const before, during = "before open", "during trading"
	// Times are UTC: New York is 4 hours behind in summer and 5 in winter.
	for _, c := range []struct{ name, utc, day, when string }{
		{"before the open", "2026-07-07T13:29:59Z", "2026-07-07", before},
		{"at the open", "2026-07-07T13:30:00Z", "2026-07-07", during},
		{"just before the close", "2026-07-06T19:59:59Z", "2026-07-06", during},
		{"at the close", "2026-07-06T20:00:00Z", "2026-07-07", before},
		{"evening, already the next day in UTC", "2026-07-07T01:00:00Z", "2026-07-07", before},
		{"evening before a long weekend", "2026-07-02T21:00:00Z", "2026-07-06", before},
		{"winter, just before the close", "2026-11-30T20:59:59Z", "2026-11-30", during},
		{"day after Thanksgiving, before 1 pm", "2026-11-27T17:59:59Z", "2026-11-27", during},
		{"day after Thanksgiving, at 1 pm", "2026-11-27T18:00:00Z", "2026-11-30", before},
		{"Christmas Eve, at 1 pm", "2026-12-24T18:00:00Z", "2026-12-28", before},
		{"July 3, at 1 pm", "2028-07-03T17:00:00Z", "2028-07-05", before},
	} {
		f := accepted(t, c.utc)
		for _, d := range prices[1:] {
			m, err := Explain(prices, d.Date, []filings.FilingInfo{f})
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if len(m.InTime) == 1 {
				got = map[bool]string{true: before, false: during}[m.InTime[0].BeforeOpen]
			}
			want := ""
			if d.Date == c.day {
				want = c.when
			}
			if got != want {
				t.Errorf("%s: on %s got %q, want %q", c.name, d.Date, got, want)
			}
		}
	}
}

func TestMoveIsMeasuredCloseToClose(t *testing.T) {
	for date, want := range map[string]float64{"2026-07-07": -20, "2026-11-30": 10, "2026-07-06": 0} {
		m, err := Explain(prices, date, nil)
		if err != nil || math.Abs(m.Percent-want) > 1e-9 {
			t.Errorf("%s: got %v, %v; want %v", date, m.Percent, err, want)
		}
	}
}

func TestFilingWithoutATimeIsNeverCalledInTime(t *testing.T) {
	var all []filings.FilingInfo
	for _, d := range []string{"2026-07-01", "2026-07-02", "2026-07-06", "2026-07-07"} {
		all = append(all, filings.FilingInfo{FilingDate: d})
	}
	m, err := Explain(prices, "2026-07-06", all)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.InTime) != 0 || len(m.Unknown) != 2 ||
		m.Unknown[0].FilingDate != "2026-07-02" || m.Unknown[1].FilingDate != "2026-07-06" {
		t.Errorf("got %+v", m)
	}
}

func TestBadPricesAreRefused(t *testing.T) {
	if _, err := Explain(prices, "2026-07-04", nil); !errors.Is(err, ErrNoPrice) {
		t.Errorf("market closed: got %v", err)
	}
	if _, err := Explain(prices, "2026-07-01", nil); !errors.Is(err, ErrNoPrevious) {
		t.Errorf("first day: got %v", err)
	}
	for name, days := range map[string][]Day{
		"newest first": {{"2026-07-07", 1}, {"2026-07-06", 1}},
		"repeated day": {{"2026-07-07", 1}, {"2026-07-07", 1}},
		"zero":         {{"2026-07-06", 0}, {"2026-07-07", 1}},
		"not a number": {{"2026-07-06", 1}, {"2026-07-07", math.NaN()}},
		"infinite":     {{"2026-07-06", 1}, {"2026-07-07", math.Inf(1)}},
		"not a date":   {{"2026-07-06", 1}, {"July 7", 1}},
	} {
		if m, err := Explain(days, days[1].Date, nil); err == nil {
			t.Errorf("%s: got %+v", name, m)
		}
	}
}
