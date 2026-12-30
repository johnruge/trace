package figures

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// company builds a small file in the SEC's shape.
type company struct {
	facts   map[string]map[string][]map[string]any // by tag, then unit
	reports int
}

type report struct {
	c                 *company
	form, filed, accn string
	fy                int
}

func (c *company) report(form, filed string, fy int) report {
	c.reports++
	return report{c, form, filed, fmt.Sprintf("0000000001-25-%06d", c.reports), fy}
}

func (r report) add(tag, unit, start, end, value string) report {
	row := map[string]any{"end": end, "val": json.Number(value), "accn": r.accn, "fy": r.fy, "form": r.form, "filed": r.filed}
	if start != "" {
		row["start"] = start
	}
	if r.c.facts == nil {
		r.c.facts = map[string]map[string][]map[string]any{}
	}
	if r.c.facts[tag] == nil {
		r.c.facts[tag] = map[string][]map[string]any{}
	}
	r.c.facts[tag][unit] = append(r.c.facts[tag][unit], row)
	return r
}

// flow adds an amount in millions of dollars, and a profit for the same time,
// because real reports always have one and its dates give the company's calendar.
func (r report) flow(tag, start, end string, millions int) report {
	r.add("NetIncomeLoss", "USD", start, end, "1000000")
	return r.add(tag, "USD", start, end, fmt.Sprint(millions)+"000000")
}

func (c *company) raw(t *testing.T) []byte {
	t.Helper()
	gaap, dei := map[string]any{}, map[string]any{}
	for tag, units := range c.facts {
		group := gaap
		if tag == coverShares {
			group = dei
		}
		group[tag] = map[string]any{"label": tag, "description": "…", "units": units}
	}
	out, err := json.Marshal(map[string]any{"cik": 320193, "entityName": "Example", "facts": map[string]any{"us-gaap": gaap, "dei": dei}})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (c *company) load(t *testing.T) *Facts {
	t.Helper()
	trimmed, err := Trim(c.raw(t))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Read(trimmed)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const contract = contractRevenue

func tesla(withAnnual bool) *company {
	c := &company{}
	c.report("10-K", "2025-01-30", 2024).flow("Revenues", "2024-01-01", "2024-12-31", 97690)
	c.report("10-Q", "2025-04-23", 2025).flow("Revenues", "2025-01-01", "2025-03-31", 19335)
	c.report("10-Q", "2025-07-24", 2025).
		flow("Revenues", "2025-04-01", "2025-06-30", 22496).flow("Revenues", "2025-01-01", "2025-06-30", 41831)
	c.report("10-Q", "2025-10-23", 2025).
		flow("Revenues", "2025-01-01", "2025-09-30", 69926).flow("Revenues", "2025-07-01", "2025-09-30", 28095)
	if withAnnual {
		c.report("10-K", "2026-01-29", 2025).
			flow("Revenues", "2024-01-01", "2024-12-31", 97690).flow("Revenues", "2025-01-01", "2025-12-31", 94827)
	}
	return c
}

func apple() *company {
	c := &company{}
	c.report("10-K", "2018-11-05", 2018).flow("Revenues", "2017-10-01", "2018-09-29", 265595)
	c.report("10-K", "2024-11-01", 2024).flow(contract, "2023-10-01", "2024-09-28", 391035)
	c.report("10-Q", "2025-01-31", 2025).flow(contract, "2024-09-29", "2024-12-28", 124300)
	c.report("10-Q", "2025-05-02", 2025).
		flow(contract, "2024-12-29", "2025-03-29", 95359).flow(contract, "2024-09-29", "2025-03-29", 219659)
	c.report("10-Q", "2025-08-01", 2025).
		flow(contract, "2025-03-30", "2025-06-28", 94036).flow(contract, "2024-09-29", "2025-06-28", 313695)
	c.report("10-K", "2025-10-31", 2025).flow(contract, "2024-09-29", "2025-09-27", 416161).
		add("EarningsPerShareDiluted", "USD/shares", "2024-09-29", "2025-09-27", "7.46")
	return c
}

func nvidia(withAnnual bool) *company {
	c := &company{}
	c.report("10-K", "2022-03-18", 2022).flow(contract, "2021-02-01", "2022-01-30", 26914)
	c.report("10-K", "2023-02-24", 2023).flow("Revenues", "2022-01-31", "2023-01-29", 26974)
	c.report("10-K", "2024-02-21", 2024).flow("Revenues", "2023-01-30", "2024-01-28", 60922)
	c.report("10-Q", "2024-05-29", 2025).flow("Revenues", "2024-01-29", "2024-04-28", 26044)
	c.report("10-Q", "2024-08-28", 2025).
		flow("Revenues", "2024-04-29", "2024-07-28", 30040).flow("Revenues", "2024-01-29", "2024-07-28", 56084)
	c.report("10-Q", "2024-11-20", 2025).
		flow("Revenues", "2024-07-29", "2024-10-27", 35082).flow("Revenues", "2024-01-29", "2024-10-27", 91166).
		add("EarningsPerShareDiluted", "USD/shares", "2024-01-29", "2024-10-27", "2.04")
	c.report("10-K", "2025-02-26", 2025).flow("Revenues", "2024-01-29", "2025-01-26", 130497).
		add("EarningsPerShareDiluted", "USD/shares", "2024-01-29", "2025-01-26", "2.94")
	c.report("10-Q", "2025-05-28", 2026).flow("Revenues", "2025-01-27", "2025-04-27", 44062)
	c.report("10-Q", "2025-08-27", 2026).
		flow("Revenues", "2025-04-28", "2025-07-27", 46743).flow("Revenues", "2025-01-27", "2025-07-27", 90805)
	c.report("10-Q", "2025-11-19", 2026).
		flow("Revenues", "2025-07-28", "2025-10-26", 57006).flow("Revenues", "2025-01-27", "2025-10-26", 147811)
	if withAnnual {
		c.report("10-K", "2026-02-25", 2026).flow("Revenues", "2025-01-27", "2026-01-25", 215938)
	}
	return c
}

func at(date string) time.Time {
	t, _ := time.Parse(dayLayout, date)
	return t
}

// The numbers here are from the companies' own reports. Each figure is written as
// value in millions, start, end, fiscal name, calendar name, and basis.
func TestAnswer(t *testing.T) {
	sofar := []string{
		"28095 2025-07-01 2025-09-30 Q3 2025/Q3 2025 reported",
		"22496 2025-04-01 2025-06-30 Q2 2025/Q2 2025 reported",
		"19335 2025-01-01 2025-03-31 Q1 2025/Q1 2025 reported"}
	quarter3 := Wanted{Year: 2025, Quarter: 3}
	tests := []struct {
		name, now, metric string
		c                 *company
		w                 Wanted
		want              []string
		note              string // part of the note
	}{
		{"1 newest quarter", "2025-11-01", "revenue", tesla(false), Wanted{},
			[]string{"28095 2025-07-01 2025-09-30 Q3 2025/Q3 2025 reported"}, "whole company"},
		{"2 fourth quarter by subtraction", "2026-02-15", "revenue", tesla(true), Wanted{},
			[]string{"24901 2025-10-01 2025-12-31 Q4 2025/Q4 2025 calculated"}, ""},
		{"3 newest year before the next report", "2026-01-15", "revenue", tesla(false), Wanted{NewestYear: true},
			[]string{"97690 2024-01-01 2024-12-31 2024/ reported"}, "Fiscal 2025 isn't reported yet"},
		{"3b that year asked for by number", "2026-01-15", "revenue", tesla(false), Wanted{Year: 2025},
			sofar, "2025 isn't reported in full yet"},
		{"3c by quarter", "2026-01-15", "revenue", tesla(false), Wanted{Year: 2025, YearTo: 2026, Quarters: true}, sofar, ""},
		{"4 and 7 newest, not the tag last used in 2018", "2025-11-15", "revenue", apple(), Wanted{},
			[]string{"102466 2025-06-29 2025-09-27 Q4 2025/Q3 2025 calculated"}, ""},
		{"5 a quarter is the company's own", "2025-11-15", "revenue", apple(), quarter3,
			[]string{"94036 2025-03-30 2025-06-28 Q3 2025/Q2 2025 reported"}, ""},
		{"5a without a year, the newest one", "2025-11-15", "revenue", apple(), Wanted{Quarter: 1},
			[]string{"124300 2024-09-29 2024-12-28 Q1 2025/Q4 2024 reported"}, ""},
		{"5b fiscal typed", "2025-11-15", "revenue", apple(), Wanted{Year: 2025, Quarter: 3, Fiscal: true},
			[]string{"94036 2025-03-30 2025-06-28 Q3 2025/Q2 2025 reported"}, ""},
		{"5c calendar typed", "2025-11-15", "revenue", apple(), Wanted{Year: 2025, Quarter: 3, Calendar: true},
			[]string{"102466 2025-06-29 2025-09-27 Q4 2025/Q3 2025 calculated"}, ""},
		{"6 a year that means one thing", "2025-11-15", "revenue", apple(), Wanted{Year: 2024},
			[]string{"391035 2023-10-01 2024-09-28 2024/ reported"}, ""},
		{"8 no fourth-quarter EPS", "2025-11-15", "eps", apple(), Wanted{}, nil, "was 7.46 USD/shares"},
		{"9 fiscal year a year ahead", "2025-12-01", "revenue", nvidia(false), quarter3,
			[]string{"35082 2024-07-29 2024-10-27 Q3 2025/Q3 2024 reported"}, ""},
		{"9b without a year, the newest one", "2025-12-01", "revenue", nvidia(false), Wanted{Quarter: 3},
			[]string{"57006 2025-07-28 2025-10-26 Q3 2026/Q3 2025 reported"}, ""},
		{"10 a year is the company's own", "2026-03-01", "revenue", nvidia(true), Wanted{Year: 2024},
			[]string{"60922 2023-01-30 2024-01-28 2024/2023 reported"}, ""},
		{"10b calendar typed", "2026-03-01", "revenue", nvidia(true), Wanted{Year: 2024, Calendar: true},
			[]string{"130497 2024-01-29 2025-01-26 2025/2024 reported"}, ""},
		{"11 fourth quarter by subtraction", "2026-03-01", "revenue", nvidia(true), Wanted{},
			[]string{"68127 2025-10-27 2026-01-25 Q4 2026/Q4 2025 calculated"}, ""},
		{"12 EPS is never subtracted", "2026-03-01", "eps", nvidia(true), Wanted{Year: 2025, Quarter: 4, Fiscal: true},
			nil, "was 2.94 USD/shares"},
		{"13 older tag", "2026-03-01", "revenue", nvidia(true), Wanted{Year: 2022, Fiscal: true},
			[]string{"26914 2021-02-01 2022-01-30 2022/2021 reported"}, ""},
		{"range, newest first", "2026-03-01", "revenue", nvidia(true), Wanted{Year: 2023, YearTo: 2030}, []string{
			"215938 2025-01-27 2026-01-25 2026/2025 reported",
			"130497 2024-01-29 2025-01-26 2025/2024 reported",
			"60922 2023-01-30 2024-01-28 2024/2023 reported",
			"26974 2022-01-31 2023-01-29 2023/2022 reported"}, "2027 isn't reported yet"},
		{"range too long", "2026-03-01", "revenue", nvidia(true), Wanted{Year: math.MinInt, YearTo: 2022},
			[]string{"26914 2021-02-01 2022-01-30 2022/2021 reported"}, "newest 10 years"},
		{"before the data", "2026-03-01", "revenue", nvidia(true), Wanted{Year: 1999}, nil, "no period"},
		{"no such tag", "2026-03-01", "inventory", nvidia(true), Wanted{}, nil, "may still show it"},
		{"stale", "2026-06-01", "revenue", tesla(false), Wanted{},
			[]string{"28095 2025-07-01 2025-09-30 Q3 2025/Q3 2025 reported"}, "no newer quarterly"},
		{"unknown figure", "2026-03-01", "ebitda", nvidia(true), Wanted{}, nil, "doesn't know"},
		{"no fifth quarter", "2026-03-01", "revenue", nvidia(true), Wanted{Quarter: 5}, nil, "four quarters"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := tt.c.load(t).Answer(tt.metric, tt.w, at(tt.now))
			var got []string
			for _, f := range a.Figures {
				got = append(got, fmt.Sprintf("%s %s %s %s/%s %s", strings.TrimSuffix(f.Value, "000000"),
					f.Period.Start, f.Period.End, f.Period.Fiscal, f.Period.Calendar, f.Basis))
			}
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("got\n%s\nwant\n%s\nnote: %s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"), a.Note)
			}
			if !strings.Contains(a.Note, tt.note) {
				t.Errorf("note %q lacks %q", a.Note, tt.note)
			}
		})
	}
}

func TestMeaning(t *testing.T) {
	for name, tt := range map[string]struct {
		c    *company
		w    Wanted
		want string // from, to, year, quarter, own; the other one's from and to
	}{
		"Apple's first quarter":      {apple(), Wanted{Quarter: 1}, "2024-09-29 2024-12-28 2025 1 true; 2024-12-29 2025-03-29"},
		"the calendar's":             {apple(), Wanted{Year: 2025, Quarter: 1, Calendar: true}, "2024-12-29 2025-03-29 2025 1 false"},
		"fiscal needs no other":      {apple(), Wanted{Year: 2025, Quarter: 1, Fiscal: true}, "2024-09-29 2024-12-28 2025 1 true"},
		"Nvidia's year":              {nvidia(true), Wanted{Year: 2025}, "2024-01-29 2025-01-26 2025 0 true; 2025-01-27 2026-01-25"},
		"an ordinary year":           {tesla(true), Wanted{Year: 2025, Quarter: 3}, "2025-07-01 2025-09-30 2025 3 false"},
		"not reported":               {apple(), Wanted{Year: 2031, Quarter: 1}, ""},
		"the newest isn't by a name": {apple(), Wanted{}, ""},
	} {
		got := ""
		if m, ok := tt.c.load(t).Meaning(tt.w); ok {
			got = fmt.Sprint(m.From, " ", m.To, " ", m.Year, " ", m.Quarter, " ", m.Own)
			if m.Other != nil {
				got += "; " + m.Other.From + " " + m.Other.To
			}
		}
		if got != tt.want {
			t.Errorf("%s: got %q, want %q", name, got, tt.want)
		}
	}
}

func TestCalculatedCitesBothReports(t *testing.T) {
	a := tesla(true).load(t).Answer("revenue", Wanted{}, at("2026-02-15"))
	f := a.Figures[0]
	if len(f.Sources) != 2 || f.Sources[0].Form != "10-K" || f.Sources[1].Form != "10-Q" {
		t.Fatalf("sources %+v", f.Sources)
	}
	want := "https://www.sec.gov/Archives/edgar/data/320193/000000000125000005/0000000001-25-000005-index.html"
	if f.Sources[0].SourceURL != want {
		t.Errorf("got %s", f.Sources[0].SourceURL)
	}
	if !strings.HasPrefix(f.Formula, "94827000000 (2025-01-01 to 2025-12-31) minus 69926000000") {
		t.Errorf("formula %q", f.Formula)
	}
	if a.Newest != "2025-12-31" || a.NewestFiled != "2026-01-29" {
		t.Errorf("newest %s, filed %s", a.Newest, a.NewestFiled)
	}
}

func TestFiscalYearNames(t *testing.T) {
	retailer, long := &company{}, &company{}
	retailer.report("10-K", "2025-03-20", 2024).flow("Revenues", "2024-02-04", "2025-02-01", 100) // case 14
	long.report("10-K", "2021-02-20", 2020).flow("Revenues", "2019-12-30", "2021-01-03", 100)     // case 15
	for name, tt := range map[string]struct {
		c    *company
		want string
	}{"named for the year it began": {retailer, "2024"}, "53 weeks": {long, "2020"}} {
		a := tt.c.load(t).Answer("revenue", Wanted{NewestYear: true}, at("2025-04-01"))
		if len(a.Figures) != 1 || a.Figures[0].Period.Fiscal != tt.want {
			t.Errorf("%s: %+v", name, a)
		}
	}
}

// Case 16: three quarters of 12 weeks and one of 16.
func TestUnevenQuarters(t *testing.T) {
	c := &company{}
	c.report("10-Q", "2024-12-20", 2025).flow("Revenues", "2024-09-01", "2024-11-23", 10)
	c.report("10-Q", "2025-03-20", 2025).flow("Revenues", "2024-09-01", "2025-02-15", 21)
	c.report("10-Q", "2025-06-20", 2025).flow("Revenues", "2024-09-01", "2025-05-10", 33)
	c.report("10-K", "2025-10-20", 2025).flow("Revenues", "2024-09-01", "2025-08-30", 50)
	f := c.load(t)
	for q, want := range []string{"10000000", "11000000", "12000000", "17000000"} {
		a := f.Answer("revenue", Wanted{Year: 2025, Quarter: q + 1, Fiscal: true}, at("2025-11-01"))
		if len(a.Figures) != 1 || a.Figures[0].Value != want {
			t.Errorf("Q%d: %+v", q+1, a)
		}
	}
}

// Case 17: a proxy statement repeated a loss with the wrong sign and scale.
func TestOtherFormsAreIgnored(t *testing.T) {
	c := &company{}
	c.report("10-K", "2025-02-28", 2024).add("NetIncomeLoss", "USD", "2024-01-01", "2024-12-31", "-134202000")
	c.report("DEF 14A", "2025-04-20", 2024).add("NetIncomeLoss", "USD", "2024-01-01", "2024-12-31", "134202000000")
	a := c.load(t).Answer("net_income", Wanted{Year: 2024}, at("2025-05-01"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "-134202000" || a.Figures[0].Revised {
		t.Errorf("%+v", a)
	}
}

// Case 19 is also covered by Tesla's third quarter, where the longer fact comes first.
func TestNineMonthsIsNotAQuarter(t *testing.T) {
	c := &company{}
	c.report("10-K", "2025-02-01", 2024).flow("Revenues", "2024-01-01", "2024-12-31", 40)
	c.report("10-Q", "2025-11-01", 2025).flow("Revenues", "2025-07-01", "2025-09-30", 11).
		flow("Revenues", "2025-01-01", "2025-09-30", 30)
	a := c.load(t).Answer("revenue", Wanted{Year: 2025, Quarter: 3}, at("2025-11-02"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "11000000" {
		t.Errorf("%+v", a)
	}
}

func TestRevised(t *testing.T) {
	c := &company{}
	c.report("10-K", "2024-02-21", 2023).add("EarningsPerShareDiluted", "USD/shares", "2023-01-01", "2023-12-31", "11.93")
	c.report("10-Q", "2024-11-01", 2024).flow("Revenues", "2024-01-01", "2024-09-30", 70)
	c.report("10-K", "2025-02-21", 2024).flow("Revenues", "2024-01-01", "2024-12-31", 100).
		add("EarningsPerShareDiluted", "USD/shares", "2023-01-01", "2023-12-31", "1.190")
	c.report("10-K", "2026-02-21", 2025).flow("Revenues", "2024-01-01", "2024-12-31", 90).
		flow("Revenues", "2025-01-01", "2025-12-31", 95)
	f := c.load(t)

	a := f.Answer("eps", Wanted{Year: 2023}, at("2026-03-01"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "1.19" || a.Figures[0].OriginalValue != "11.93" || !strings.Contains(a.Note, "split") {
		t.Errorf("%+v", a)
	}
	// Only the full year was changed, so the quarter must not mix old and new.
	a = f.Answer("revenue", Wanted{Year: 2024, Quarter: 4}, at("2026-03-01"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "30000000" || !strings.Contains(a.Figures[0].Formula, "later changed to 90000000") {
		t.Errorf("%+v", a)
	}
}

func TestBalancesSharesAndCurrency(t *testing.T) {
	c := &company{}
	c.report("10-K", "2025-02-01", 2024).
		add("NetIncomeLoss", "CNY", "2024-01-01", "2024-12-31", "5").
		add("CashAndCashEquivalentsAtCarryingValue", "CNY", "", "2024-12-31", "1234.50").
		add("CashAndCashEquivalentsAtCarryingValue", "CNY", "", "2023-12-31", "99").
		add(coverShares, "shares", "", "2025-01-20", "700")
	f := c.load(t)
	a := f.Answer("cash", Wanted{}, at("2025-03-01"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "1234.5" || a.Figures[0].Period.Start != "" ||
		a.Figures[0].Period.Fiscal != "Q4 2024" || !strings.Contains(a.Note, "CNY") || !strings.Contains(a.Note, "marketable") {
		t.Errorf("%+v", a)
	}
	a = f.Answer("shares", Wanted{}, at("2025-03-01"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "700" || a.Figures[0].Period != (Span{End: "2025-01-20"}) {
		t.Errorf("%+v", a)
	}
}

func TestTwoRevenues(t *testing.T) {
	for contractMillions, want := range map[int]struct {
		figures int
		note    string
	}{120: {2, "isn't clear"}, 80: {1, "contracts alone was 80000000"}, 100: {1, ""}} {
		c := &company{}
		c.report("10-K", "2025-02-01", 2024).flow("Revenues", "2024-01-01", "2024-12-31", 100).
			flow(contract, "2024-01-01", "2024-12-31", contractMillions)
		a := c.load(t).Answer("revenue", Wanted{Year: 2024}, at("2025-03-01"))
		if len(a.Figures) != want.figures || a.Figures[0].Tag != "Revenues" || !strings.Contains(a.Note, want.note) {
			t.Errorf("%d: %+v", contractMillions, a)
		}
	}
}

// A company that moved its year end must not get wrong quarter numbers.
func TestChangedFiscalYear(t *testing.T) {
	c := &company{}
	c.report("10-K", "2024-08-20", 2024).flow("Revenues", "2023-07-01", "2024-06-30", 100)
	c.report("10-Q", "2025-05-01", 2025).flow("Revenues", "2025-01-01", "2025-03-31", 30)
	a := c.load(t).Answer("revenue", Wanted{}, at("2025-05-02"))
	if len(a.Figures) != 1 || a.Figures[0].Period.Fiscal != "" || a.Figures[0].Period.Calendar != "Q1 2025" {
		t.Errorf("%+v", a)
	}
}

// One fact with a mistyped date must not replace the year the others agree on.
func TestMistypedYearEnd(t *testing.T) {
	c := &company{}
	c.report("10-K", "2025-02-20", 2024).flow("Revenues", "2024-01-01", "2024-12-31", 100).
		add("NetCashProvidedByUsedInOperatingActivities", "USD", "2024-01-01", "2024-12-31", "7").
		add("EarningsPerShareBasic", "USD/shares", "2024-01-01", "2025-01-01", "2")
	a := c.load(t).Answer("revenue", Wanted{Year: 2024}, at("2025-03-01"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "100000000" {
		t.Errorf("%+v", a)
	}
}

func TestRoundingIsNotARevision(t *testing.T) {
	for later, revised := range map[string]bool{
		"97690000000": false, "97691000000": true, "98000000000": true, "97690123000": false,
	} {
		c := &company{}
		c.report("10-K", "2024-02-20", 2023).add("NetIncomeLoss", "USD", "2023-01-01", "2023-12-31", "97690123000")
		c.report("10-K", "2025-02-20", 2024).add("NetIncomeLoss", "USD", "2023-01-01", "2023-12-31", later)
		a := c.load(t).Answer("net_income", Wanted{Year: 2023}, at("2025-03-01"))
		if len(a.Figures) != 1 || a.Figures[0].Revised != revised || !revised && a.Figures[0].Value != "97690123000" {
			t.Errorf("%s: %+v", later, a)
		}
	}
	if rounds("500000", "480000") || rounds("0", "3") || !rounds("-5000000", "-5000400") {
		t.Error("rounds is wrong for small, zero or negative numbers")
	}
}

func TestAmendedShareCountIsNotARevision(t *testing.T) {
	c := &company{}
	c.report("10-K", "2025-02-01", 2024).add("NetIncomeLoss", "USD", "2024-01-01", "2024-12-31", "5").
		add(coverShares, "shares", "", "2025-01-20", "700")
	c.report("10-K/A", "2025-06-01", 2024).add("NetIncomeLoss", "USD", "2024-01-01", "2024-12-31", "6").
		add(coverShares, "shares", "", "2025-05-20", "710")
	a := c.load(t).Answer("shares", Wanted{}, at("2025-06-02"))
	if len(a.Figures) != 1 || a.Figures[0].Value != "710" || a.Figures[0].Revised {
		t.Errorf("%+v", a)
	}
}

func TestRangeNotes(t *testing.T) {
	c := &company{}
	for year := 2020; year <= 2024; year++ {
		unit := "USD"
		if year < 2023 {
			unit = "CNY"
		}
		start, end := fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year)
		c.report("10-K", fmt.Sprintf("%d-02-20", year+1), year).add("NetIncomeLoss", unit, start, end, "5").
			add("EarningsPerShareDiluted", unit+"/shares", start, end, "2").
			add("Revenues", unit, start, end, "100").add(contract, unit, start, end, "120")
	}
	f := c.load(t)
	years := Wanted{Year: 2020, YearTo: 2024}
	if a := f.Answer("net_income", years, at("2025-03-01")); len(a.Figures) != 5 || !strings.Contains(a.Note, "different currencies (USD, CNY)") {
		t.Errorf("%+v", a)
	}
	if a := f.Answer("revenue", years, at("2025-03-01")); len(a.Figures) != 5 || !strings.Contains(a.Note, "100 or 120 USD") {
		t.Errorf("%+v", a)
	}
	years.Quarter = 4
	if a := f.Answer("eps", years, at("2025-03-01")); strings.Count(a.Note, "Fourth-quarter") != 1 || !strings.Contains(a.Note, "31 Dec 2020") {
		t.Errorf("%+v", a)
	}
	if a := f.Answer("net_income", Wanted{Year: 2023, Quarter: 4}, at("2025-03-01")); !strings.Contains(a.Note, "on its own") {
		t.Errorf("%+v", a)
	}
}

func TestTrimRefusesBadInput(t *testing.T) {
	good := string(tesla(true).raw(t))
	for name, in := range map[string]string{
		"empty": "", "cut short": good[:len(good)/2], "a list": "[]", "extra": good + "{}",
		"wrong shape": `{"cik":1,"facts":{"us-gaap":{"Revenues":{"units":[1]}}}}`,
		"not JSON":    "<html>", "facts is a number": `{"cik":1,"facts":3}`,
	} {
		if out, err := Trim([]byte(in)); err == nil || errors.Is(err, ErrNoFigures) {
			t.Errorf("%s: got %q, %v", name, out, err)
		}
	}
	for name, in := range map[string]string{
		"no facts": `{"cik":1,"facts":{}}`, "null": `{"cik":1,"facts":null}`,
		"foreign": `{"cik":1,"facts":{"ifrs-full":{"Revenue":{"units":{}}}}}`,
	} {
		if _, err := Trim([]byte(in)); !errors.Is(err, ErrNoFigures) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, in := range []string{"", "{", `{"filings":[{}]}`, `{"tags":{"Assets":{"USD":[{"e":"2024-01-01","v":"1","f":7}]}}}`,
		`{"filings":[{"accession":"0000000001-25-000001","filed":"2025-01-01"}],"tags":{"Assets":{"USD":[{"e":"2024-01-01","v":"1e999999999","f":0}]}}}`} {
		if _, err := Read([]byte(in)); err == nil {
			t.Errorf("Read accepted %q", in)
		}
	}
}

// Real files are mostly tags and copies that Trace doesn't need.
func TestTrimIsSmall(t *testing.T) {
	c := &company{}
	for year := 2009; year <= 2025; year++ {
		for q, end := range []string{"03-31", "06-30", "09-30", "12-31"} {
			form, filed := "10-Q", fmt.Sprintf("%d-%02d-28", year, q*3+4)
			if q == 3 {
				form, filed = "10-K", fmt.Sprintf("%d-02-28", year+1)
			}
			r := c.report(form, filed, year)
			for tag, k := range wantedTags {
				for _, y := range []int{year, year - 1} {
					value := fmt.Sprint(int64(y)*1_000_000_007 + int64(q))
					start, unit := fmt.Sprintf("%d-01-01", y), "USD"
					switch k {
					case balance:
						start = ""
					case count:
						start, unit = "", "shares"
					case perShare:
						unit = "USD/shares"
					}
					r.add(tag, unit, start, fmt.Sprintf("%d-%s", y, end), value)
					if start != "" && q > 0 {
						r.add(tag, unit, fmt.Sprintf("%d-%02d-01", y, q*3+1), fmt.Sprintf("%d-%s", y, end), value)
					}
				}
			}
			for i := range 300 {
				r.add(fmt.Sprint("Unwanted", i), "USD", "", fmt.Sprintf("%d-%s", year, end), "1")
			}
		}
	}
	raw := c.raw(t)
	began := time.Now()
	out, err := Trim(raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d KB became %d KB in %v", len(raw)/1000, len(out)/1000, time.Since(began))
	if len(out) > 300_000 {
		t.Errorf("trimmed file is %d bytes", len(out))
	}
}

func FuzzTrimReadAnswer(f *testing.F) {
	f.Add([]byte(`{"cik":"0000000001","facts":{"us-gaap":{"NetIncomeLoss":{"units":{"USD":[{"start":"2024-01-01","end":"2024-12-31","val":1.5E3,"accn":"0000000001-25-000001","fy":null,"form":"10-K","filed":"2025-02-01"}]}}}}}`), 2024, 0, 4)
	f.Fuzz(func(t *testing.T, in []byte, year, yearTo, quarter int) {
		trimmed, err := Trim(in)
		if err != nil {
			return
		}
		facts, err := Read(trimmed)
		if err != nil {
			t.Fatalf("Read refused what Trim made: %v", err)
		}
		for _, m := range Metrics {
			facts.Answer(m, Wanted{Year: year, YearTo: yearTo, Quarter: quarter}, at("2026-01-01"))
			facts.Answer(m, Wanted{Year: year, Quarter: quarter, NewestYear: true, Calendar: true}, at("2026-01-01"))
		}
	})
}
