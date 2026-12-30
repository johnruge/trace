package figures

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// maker is an invented company whose numbers are easy to tell apart. It has
// reported this many quarters since the start of 2025. Money is in millions.
func maker(t *testing.T, quarters int) *Facts {
	t.Helper()
	return makerFile(quarters).load(t)
}

func makerFile(quarters int) *company {
	ends := []string{"03-31", "06-30", "09-30", "12-31"}
	starts := []string{"01-01", "04-01", "07-01", "10-01"}
	revenue := []int{1013, 1127, 1241, 1355, 1469, 1583, 1697, 1811}
	income := []int{101, 113, 127, 139, 149, 163, 181, 205}
	c := &company{}
	for n := range quarters {
		year, q := 2025+n/4, n%4
		form := "10-Q"
		if q == 3 {
			form = "10-K"
		}
		start, end := fmt.Sprint(year, "-"+starts[q]), fmt.Sprint(year, "-"+ends[q])
		filed := []string{"-05-05", "-08-05", "-11-05", "-02-05"}[q]
		r := c.report(form, fmt.Sprint(year+q/3)+filed, year)
		add := func(start string, revenue, income int) {
			r.add("Revenues", "USD", start, end, fmt.Sprint(revenue)+"000000")
			r.add("NetIncomeLoss", "USD", start, end, fmt.Sprint(income)+"000000")
			r.add("EarningsPerShareDiluted", "USD/shares", start, end, fmt.Sprintf("%.2f", float64(income)/100))
		}
		if q < 3 { // a 10-K has only the whole year
			add(start, revenue[n], income[n])
		}
		if q > 0 {
			sum := func(all []int) (total int) {
				for _, v := range all[n-q : n+1] {
					total += v
				}
				return total
			}
			add(fmt.Sprint(year, "-01-01"), sum(revenue), sum(income))
		}
	}
	return c
}

func TestAnnouncedNumbers(t *testing.T) {
	t.Parallel()
	// The third quarter of 2026 has been announced, but its 10-Q isn't out.
	f := maker(t, 6)
	q, ok := f.NextQuarter("Results for the quarter ended September 30, 2026", "2026-10-20")
	if !ok || q.End() != "2026-09-30" {
		t.Fatalf("got the quarter ended %s, %v", q.End(), ok)
	}
	for _, tc := range []struct{ name, metric, text, want string }{
		{"two columns", "revenue", "Total revenue $ 1,697 $ 1,241", "1697000000"},
		{"the older year first", "revenue", "Total revenue $ 1,241 $ 1,697", "1697000000"},
		{"the year to date too", "revenue", "Net sales 1,697 1,241 4,749 3,381", "1697000000"},
		{"each time with its two years apart", "revenue", "Net sales 1,241 1,697 3,381 4,749", "1697000000"},
		{"a percentage", "revenue", "Revenue $1,697 $1,241 37 %", "1697000000"},
		{"five quarters, newest first", "revenue", "Revenue 1,697 1,583 1,469 1,355 1,241", "1697000000"},
		{"five quarters, oldest first", "revenue", "Revenue 1,241 1,355 1,469 1,583 1,697", "1697000000"},
		{"the quarter before in between", "revenue", "Revenue 1,697 1,583 1,241", "1697000000"},
		{"thousands", "revenue", "Revenue 1,697,250 1,241,000", "1697250000"},
		{"invisible spaces", "revenue", "Revenue \u200b 1,697 \u200b 1,241 \u200b 37 \u200b%", "1697000000"},
		{"the name between the columns", "net_income", "$ 181 Net earnings $ 127", "181000000"},
		{"a loss", "net_income", "Net income (loss) (181) 127", "-181000000"},
		{"under a heading", "eps", "Earnings per share:\nBasic 1.83 1.29\nDiluted 1.81 1.27", "1.81"},
		{"beside the number of shares", "eps", "Earnings per share:\nDiluted 1.81 1.27\nWeighted average shares outstanding:\nDiluted 1.90 1.27", "1.81"},

		{"a change without its percent sign", "revenue", "Revenue $1,697 $1,241 36.7", "1697000000"},
		{"a name with other letters in it", "net_income", "Net income attributable to PepsiCo 181 127 493 341", "181000000"},

		// Last year's number, an adjustment, and the adjusted total.
		{"how an adjusted number was made", "eps", "Diluted Earnings per Share $ 1.27 $ 0.36 $ 1.63", ""},
		{"without a part that is being sold", "eps", "Diluted earnings per share from continuing operations 1.81 1.27\nDiscontinued operations 0.05 0.00", ""},
		{"by division, with last year's number by chance", "eps", "Earnings per share, diluted 1.96 1.27 0.18 3.41", ""},
		{"no year before", "revenue", "Revenue 1,697 1,583", ""},
		{"another number was a year before", "revenue", "Revenue 1,697 1,240", ""},
		{"the company's own way of counting", "net_income", "Adjusted net income 199 127", ""},
		{"a part that happens to match", "revenue", "Van revenue 900 1,241\nTotal revenue 1,697 1,241", ""},
		{"a sentence", "revenue", "Revenue was 1,697 compared with 1,241 last year", ""},
		{"last year's total beside last year's quarter", "revenue", "Revenue 4,736 1,241", ""},
		{"a year in the name", "revenue", "Revenue, third quarter 2025 1,241", ""},
		{"three years, the oldest first", "revenue", "Revenue 1,050 1,241 1,697", ""},
		{"three years, the newest first", "revenue", "Revenue 1,697 1,241 1,050", ""},
		{"last year's number before and after a change", "revenue", "Revenue 1,260 1,241\nRevenue 1,697 37 1,241 88 14 3", ""},
		{"the same under its heading", "revenue", "As previously reported\nRevenue 1,241 1,260", ""},
		{"confirmed by a row that isn't clear alone", "revenue", "Revenue 1,697 1,241\nRevenue 1,697 12 1,709 1,241 15 1,256", "1697000000"},
		{"a comparable number", "revenue", "Comparable sales 1,700 1,241", ""},
		{"a change in dollars", "eps", "Diluted earnings per share 1.81 1.27 0.54", "1.81"},
		{"a third number that is no change", "eps", "Diluted earnings per share 1.81 1.27 1.75", ""},
		{"another kind of minus sign", "net_income", "Net income (loss) \u2212181 127", "-181000000"},
		{"more columns than any table has", "revenue", "Revenue 1,697 1,241" + strings.Repeat(" 5", 12), ""},
		{"this year so far, in a table of older quarters", "eps", "Diluted earnings per share 1.49 1.63 1.27 3.12", ""},
		{"a dash and a footnote after the name", "revenue", "Total revenue - (b) 1,697 1,583 1,469 1,355 1,241", "1697000000"},
		{"a dash that may be a minus sign", "net_income", "Net income - 181 127", ""},
		{"too many columns to be sure", "revenue", "Revenue 1,697 1,241 88 14 3", ""},
		{"only the number of shares", "eps", "Weighted-average shares used in per share calculations:\nDiluted 1.81 1.27", ""},
		{"nothing", "revenue", "", ""},
	} {
		got, ok := f.Announced(tc.metric, q, tc.text)
		if ok != (tc.want != "") || got.Figure.Value != tc.want {
			t.Errorf("%s: got %q, %v, want %q", tc.name, got.Figure.Value, ok, tc.want)
		}
		if ok && (got.Figure.Basis != "announced" || got.Figure.Period.End != "2026-09-30" || got.Figure.Before == nil || !strings.Contains(tc.text[got.Start:got.End], " ")) {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
	got, _ := f.Announced("revenue", q, "Total revenue 1,697 1,241")
	if b := got.Figure.Before; b == nil || b.Value != "1241000000" || b.End != "2025-09-30" || b.Change != "+36.7%" {
		t.Errorf("the year before: %+v", b)
	}
}

// No report gives a fourth quarter's earnings per share, only the year's.
func TestAnnouncedFourthQuarter(t *testing.T) {
	t.Parallel()
	f := maker(t, 7)
	q, ok := f.NextQuarter("Fourth quarter and year ended December 31, 2026", "2027-01-20")
	if !ok || q.End() != "2026-12-31" {
		t.Fatalf("got the quarter ended %s, %v", q.End(), ok)
	}
	const per = "Earnings per share:\n"
	for text, want := range map[string]string{
		per + "Diluted 2.05 1.39 6.98 4.80": "2.05",
		per + "Diluted 1.39 2.05 4.80 6.98": "2.05",
		per + "Diluted 2.05 1.39 7.90 4.80": "", // doesn't add up
		per + "Diluted 2.05 1.39 6.98 4.70": "", // not last year's total
		per + "Diluted 2.05 1.39":           "",
		// The line about shares mentions "per share" too.
		per + "Diluted 2.05 1.39 6.98 4.80\nShares used in per share calculations:\nDiluted 4.90 4.90 6.98 4.80": "2.05",
	} {
		if got, ok := f.Announced("eps", q, text); ok != (want != "") || got.Figure.Value != want {
			t.Errorf("%q: got %q, want %q", text, got.Figure.Value, want)
		}
	}
}

// A fourth quarter is worked out from totals that are rounded, so it can be one off from
// what the company says. Then the year before must be there too, and as close.
func TestFourthQuarterThatIsOneOff(t *testing.T) {
	t.Parallel()
	f := maker(t, 8) // the fourth quarters are 1,355 and 1,811
	q, ok := f.QuarterEnding("2026-12-31")
	if !ok {
		t.Fatal("no quarter")
	}
	for text, want := range map[string]string{
		"Revenue 1,812 1,354":                         "1812000000",
		"Revenue 1,354 1,812":                         "1812000000",
		"Revenue 1,812 1,354 33.8 %":                  "1812000000",
		"Revenue 1,812 1,354 33.8 100.0 100.0":        "1812000000", // and its share of revenue
		"Revenue 1,813 1,354":                         "",           // two off
		"Revenue 1,900 1,354":                         "",
		"Revenue 1,354 1,583":                         "",
		"As previously reported\nRevenue 1,812 1,354": "",
	} {
		if got, ok := f.Announced("revenue", q, text); ok != (want != "") || got.Figure.Value != want {
			t.Errorf("%q: got %q, want %q", text, got.Figure.Value, want)
		}
	}
	// Its columns then show which earnings per share is the quarter's.
	const text = "Revenue 1,812 1,354\nEarnings per share:\nDiluted 2.06 1.38\n\nRevenue 6,561 4,736\nEarnings per share:\nDiluted 6.98 4.80"
	if got, _ := f.Announced("eps", q, text); got.Figure.Value != "2.06" || got.Figure.Before == nil || got.Figure.Before.Value != "1.38" {
		t.Errorf("earnings per share: got %+v", got.Figure)
	}
}

func TestNextQuarterIsNamedInTheText(t *testing.T) {
	t.Parallel()
	f := maker(t, 6)
	for text, want := range map[string]bool{
		"Quarter ended September 30, 2026":                      true,
		"October 14, 2026. Quarter ended September 30, 2026":    true,
		"Quarter ended June 30, 2026":                           false, // already reported
		"Quarter ended September 30, 2025":                      false,
		"We will report the quarter ending December 31, 2026":   false,
		"Third quarter results":                                 false,
		"In the year ended December 31, 2025, we sold 900 vans": false,
	} {
		if q, ok := f.NextQuarter(text, "2026-10-20"); ok != want {
			t.Errorf("%q: got %s, %v", text, q.End(), ok)
		}
	}
	// A date after the announcement is a promise, not a result.
	if q, ok := f.NextQuarter("The quarter ends on September 30, 2026", "2026-09-10"); ok {
		t.Errorf("got %s from before it ended", q.End())
	}
}

// Profit with and without what belongs to minority owners are different numbers. If
// only the wrong one is there, it isn't taken instead.
func TestMinorityOwners(t *testing.T) {
	t.Parallel()
	c := makerFile(6)
	c.report("10-Q", "2025-11-05", 2025).add("ProfitLoss", "USD", "2025-07-01", "2025-09-30", "133000000")
	f := c.load(t)
	q, ok := f.NextQuarter("quarter ended September 30, 2026", "2026-10-20")
	if !ok {
		t.Fatal("no quarter")
	}
	if got, ok := f.Announced("net_income", q, "Net income 188 133"); ok {
		t.Errorf("got %s, which includes the minority owners' part", got.Figure.Value)
	}
	if got, _ := f.Announced("net_income", q, "Net income 188 133\nNet income attributable to Demo 181 127"); got.Figure.Value != "181000000" {
		t.Errorf("got %q", got.Figure.Value)
	}
}

// The SEC's data can be several quarters behind the announcements.
func TestQuarterFurtherAhead(t *testing.T) {
	t.Parallel()
	f := maker(t, 4) // up to December 2025
	q, ok := f.NextQuarter("Results for the quarter ended September 30, 2026. Cash was lower than on June 30, 2026.", "2026-10-20")
	if !ok || q.End() != "2026-09-30" {
		t.Fatalf("got %s, %v", q.End(), ok)
	}
	got, ok := f.Announced("revenue", q, "Revenue 1,697 1,241")
	if !ok || got.Figure.Value != "1697000000" || got.Figure.Period.Start != "2026-07-01" || got.Figure.Period.Fiscal != "Q3 2026" {
		t.Errorf("got %+v", got.Figure)
	}
	// Nothing shows which of these is the new quarter.
	for _, text := range []string{"Revenue 1,697 1,583 1,241", "Revenue 1,241 1,355 1,469"} {
		if got, ok := f.Announced("revenue", q, text); ok {
			t.Errorf("%s: got %s", text, got.Figure.Value)
		}
	}
}

func TestYearBefore(t *testing.T) {
	t.Parallel()
	f := maker(t, 6)
	for _, tc := range []struct{ metric, value, before, change string }{
		{"revenue", "1583000000", "1127000000", "+40.5%"},
		{"net_income", "163000000", "113000000", "+44.2%"},
		{"eps", "1.63", "1.13", "+44.2%"},
	} {
		a := f.Answer(tc.metric, Wanted{}, time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC))
		if len(a.Figures) != 1 || a.Figures[0].Value != tc.value || a.Figures[0].Before == nil {
			t.Fatalf("%s: got %+v", tc.metric, a)
		}
		if b := a.Figures[0].Before; b.Value != tc.before || b.Change != tc.change || b.End != "2025-06-30" {
			t.Errorf("%s: a year before got %+v", tc.metric, b)
		}
	}
	// The first year has none.
	if a := f.Answer("revenue", Wanted{Year: 2025, Quarter: 2}, time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC)); len(a.Figures) != 1 || a.Figures[0].Before != nil {
		t.Errorf("2025: got %+v", a)
	}
}

// Going from a loss to a profit is not a percentage.
func TestChange(t *testing.T) {
	t.Parallel()
	for _, tc := range [][3]string{{"100", "150", "+50.0%"}, {"100", "75", "-25.0%"}, {"100", "100", "0.0%"}, {"-100", "50", ""}, {"100", "-50", ""}, {"0", "50", ""}} {
		if got := change(tc[0], tc[1]); got != tc[2] {
			t.Errorf("%s to %s: got %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

// The announcement's own date can also be about a year after a quarter.
func TestTheQuarterIsNotTheDateOfTheAnnouncement(t *testing.T) {
	t.Parallel()
	f := maker(t, 6)
	for _, text := range []string{
		"October 2, 2026. Results for the quarter ended September 30, 2026",
		"October 2, 2026. Balance sheet, September 30, 2026",
	} {
		if q, ok := f.NextQuarter(text, "2026-10-20"); !ok || q.End() != "2026-09-30" {
			t.Errorf("%q: got %s, %v", text, q.End(), ok)
		}
	}
}

// A company that never says what its operating income is may still give a division's.
func TestOperatingIncomeOfADivision(t *testing.T) {
	t.Parallel()
	f := maker(t, 6)
	q, _ := f.NextQuarter("quarter ended September 30, 2026", "2026-10-20")
	if got, ok := f.Announced("operating_income", q, "Total revenue 1,697 1,241\nOperating income 300 250"); ok {
		t.Errorf("got %s", got.Figure.Value)
	}
}

// After a stock split, only the same report's numbers compare.
func TestYearBeforeAStockSplit(t *testing.T) {
	t.Parallel()
	c := makerFile(5)
	c.report("10-Q", "2026-05-05", 2026).add("EarningsPerShareDiluted", "USD/shares", "2026-01-01", "2026-03-31", "1.49")
	c.report("10-Q", "2026-08-05", 2026).add("EarningsPerShareDiluted", "USD/shares", "2026-01-01", "2026-03-31", "0.15")
	f := c.load(t)
	a := f.Answer("eps", Wanted{Year: 2026, Quarter: 1}, time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC))
	if len(a.Figures) != 1 || !a.Figures[0].Revised || a.Figures[0].Before != nil {
		t.Errorf("got %+v", a.Figures)
	}
}

// This year's first quarter can be the same as last year's fourth. Then a table of
// this year's quarters and their total looks like five quarters.
func TestQuartersAndTheirTotal(t *testing.T) {
	t.Parallel()
	c := makerFile(7)
	c.report("10-K", "2026-02-05", 2025).add("EarningsPerShareDiluted", "USD/shares", "2025-10-01", "2025-12-31", "1.49")
	f := c.load(t)
	q, ok := f.NextQuarter("quarter ended December 31, 2026", "2027-01-20")
	if !ok {
		t.Fatal("no quarter")
	}
	if got, ok := f.Announced("eps", q, "Diluted earnings per share 1.49 1.63 1.81 4.95"); ok {
		t.Errorf("got %s", got.Figure.Value)
	}
}
