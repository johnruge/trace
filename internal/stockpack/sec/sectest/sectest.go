// Package sectest is a stand-in for the SEC's website. It invents two
// companies, so tests and the demo server never touch the real one.
package sectest

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// SEC answers requests in memory. Set the fields before use.
type SEC struct {
	// Before, if set, runs ahead of each request. A non-zero status is returned
	// instead of the normal page.
	Before func(*http.Request) (status int)
	// Today is when the invented company's newest filings are from. Tests leave it
	// empty for a fixed day.
	Today time.Time
	// Plain leaves the table out of results announcements.
	Plain bool

	mu   sync.Mutex
	urls []string
}

// Day is the fixed day: a Sunday, two days after the newest filing.
var Day = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func (s *SEC) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.urls)
}

func (s *SEC) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.urls = append(s.urls, r.URL.String())
	s.mu.Unlock()
	if s.Before != nil {
		if status := s.Before(r); status != 0 {
			return page(r, status, "text/html", "refused"), nil
		}
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	filings := s.Filings()
	switch p := r.URL.Path; p {
	case "/files/company_tickers.json":
		return page(r, 200, "application/json",
			`{"0":{"cik_str":1,"ticker":"DEMO","title":"Demo Motors, Inc."},"1":{"cik_str":2,"ticker":"NEW-B","title":"New Listing Co"}}`), nil
	case "/submissions/CIK0000000001.json":
		return page(r, 200, "application/json", list(filings)), nil
	case "/submissions/CIK0000000002.json":
		return page(r, 200, "application/json", list(nil)), nil
	case "/api/xbrl/companyfacts/CIK0000000001.json":
		return page(r, 200, "application/json", facts(filings)), nil
	default:
		for _, f := range filings {
			folder := "/Archives/edgar/data/1/" + strings.ReplaceAll(f.Accession, "-", "") + "/"
			name, ok := strings.CutPrefix(p, folder)
			switch {
			case !ok || f.main == "":
			case name == f.Accession+"-index.html":
				return page(r, 200, "text/html", index(f)), nil
			case name == "main.htm":
				return page(r, 200, "text/html", wrap(f.main)), nil
			case name == "ex99-1.htm" && f.release != "":
				return page(r, 200, "text/html", wrap(f.release)), nil
			}
		}
	}
	return page(r, 404, "text/html", "not found"), nil
}

func page(r *http.Request, status int, kind, body string) *http.Response {
	return &http.Response{StatusCode: status, Request: r, Header: http.Header{"Content-Type": {kind}},
		Body: io.NopCloser(strings.NewReader(body))}
}

type Filing struct {
	Accession, Form, Filed, Report, Items string

	main, release string // the documents' HTML
	quarter       int    // how many quarters ago, for 10-Q and 10-K
	end           time.Time
}

func (s *SEC) today() time.Time {
	if s.Today.IsZero() {
		return Day
	}
	return s.Today
}

// Filings are the invented company's, newest first. It mixes in forms Trace
// ignores (4 and SC 13G).
func (s *SEC) Filings() []Filing {
	today := s.today()
	ago := func(days int) string { return today.AddDate(0, 0, -days).Format(time.DateOnly) }
	out := []Filing{
		{Form: "4", Filed: ago(3), Report: ago(3)},
		{Form: "8-K", Filed: ago(2), Report: ago(4), Items: "7.01,9.01", main: recall, release: release},
		{Form: "8-K", Filed: ago(40), Report: ago(42), Items: "5.02,9.01", main: cfoLeaves, release: release},
		{Form: "8-K", Filed: ago(75), Report: ago(77), Items: "5.02", main: award},
		{Form: "SC 13G", Filed: ago(80), Report: ago(80)},
		{Form: "8-K", Filed: ago(130), Report: ago(131), Items: "1.05", main: breach},
		{Form: "8-K/A", Filed: ago(290), Report: ago(300), Items: "5.02", main: oldCEO},
	}
	// Reports for the last eight quarters that would be out by today.
	month := time.Month((int(today.Month())-1)/3*3 + 1)
	end := time.Date(today.Year(), month, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
	for n := 0; n < 8; end = time.Date(end.Year(), end.Month()-2, 0, 0, 0, 0, 0, time.UTC) {
		wait := 35
		form, main := "10-Q", quarterly
		if end.Month() == time.December {
			wait, form, main = 50, "10-K", annual
		}
		filed, announced := end.AddDate(0, 0, wait), end.AddDate(0, 0, 25)
		number := n
		if filed.After(today) {
			number = -1 // newer than the newest report
		}
		if !announced.After(today) {
			out = append(out, Filing{Form: "8-K", Filed: announced.Format(time.DateOnly), Report: announced.Format(time.DateOnly), Items: "2.02,9.01", main: results, release: announce(end, number)})
		}
		if filed.After(today) {
			continue
		}
		day := end.Format(time.DateOnly)
		out = append(out,
			Filing{Form: form, Filed: filed.Format(time.DateOnly), Report: day, main: strings.ReplaceAll(main, "PERIOD", end.Format("January 2, 2006")), quarter: n, end: end})
		n++
	}
	slices.SortStableFunc(out, func(a, b Filing) int { return strings.Compare(b.Filed, a.Filed) })
	for i := range out {
		if s.Plain && out[i].main == results {
			out[i].release, _, _ = strings.Cut(out[i].release, "<table>")
		}
		out[i].Accession = fmt.Sprintf("0000000001-26-%06d", 100-i)
	}
	return out
}

func list(filings []Filing) string {
	columns := map[string][]string{"accessionNumber": {}, "filingDate": {}, "reportDate": {}, "acceptanceDateTime": {}, "form": {}, "items": {}, "primaryDocument": {}}
	for _, f := range filings {
		for name, v := range map[string]string{"accessionNumber": f.Accession, "filingDate": f.Filed, "reportDate": f.Report,
			// Like the real list at times: New York time wrongly marked as UTC.
			"acceptanceDateTime": f.Filed + "T16:05:12.000Z", "form": f.Form, "items": f.Items, "primaryDocument": "main.htm"} {
			columns[name] = append(columns[name], v)
		}
	}
	return encode(map[string]any{"filings": map[string]any{"recent": columns}})
}

// Revenue is the invented company's revenue in dollars, for a quarter this many
// quarters before its newest report.
func Revenue(quartersAgo int) int64 { return 4_100_000_000 - int64(quartersAgo)*150_000_000 }

// NetIncome is its net income for the same quarter, and Shares how many shares it
// has.
func NetIncome(quartersAgo int) int64 { return Revenue(quartersAgo) / 10 }

const Shares = 100_000_000

// announce is a results announcement: the news, then a table in millions with the
// year before beside each number.
func announce(end time.Time, quartersAgo int) string {
	now, before := quartersAgo, quartersAgo+4
	return strings.NewReplacer( // the longer of two names comes first
		"PERIOD", end.Format("January 2, 2006"), "DAY", end.Format("January 2"),
		"YEAR", fmt.Sprint(end.Year()), "REVENUE_BEFORE", millions(Revenue(before)), "REVENUE", millions(Revenue(now)),
		"INCOME_BEFORE", millions(NetIncome(before)), "INCOME", millions(NetIncome(now)),
		"EPS_BEFORE", perShare(before), "EPS", perShare(now), "BEFORE", fmt.Sprint(end.Year()-1),
	).Replace(announcement)
}

func millions(n int64) string {
	n /= 1_000_000
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

func perShare(quartersAgo int) string {
	return fmt.Sprintf("%.2f", float64(NetIncome(quartersAgo))/Shares)
}

// facts has each quarter alone in a 10-Q, and only the whole year in a 10-K, as
// real companies report.
func facts(filings []Filing) string {
	revenue, income, perShares, cash := []map[string]any{}, []map[string]any{}, []map[string]any{}, []map[string]any{}
	for _, f := range filings {
		if f.end.IsZero() {
			continue
		}
		fy, fp := f.end.Year(), fmt.Sprintf("Q%d", int(f.end.Month())/3)
		start, value := time.Date(fy, f.end.Month()-2, 1, 0, 0, 0, 0, time.UTC), Revenue(f.quarter)
		row := func(start time.Time, value any) map[string]any {
			return map[string]any{"start": start.Format(time.DateOnly), "end": f.Report, "val": value, "accn": f.Accession, "fy": fy, "fp": fp, "form": f.Form, "filed": f.Filed}
		}
		add := func(start time.Time, value int64) {
			revenue = append(revenue, row(start, value))
			income = append(income, row(start, value/10))
			perShares = append(perShares, row(start, json.Number(fmt.Sprintf("%.2f", float64(value/10)/Shares))))
		}
		january := time.Date(fy, 1, 1, 0, 0, 0, 0, time.UTC)
		var year int64
		for i := range int(f.end.Month()) / 3 {
			year += Revenue(f.quarter + i)
		}
		if f.Form == "10-K" {
			fp = "FY"
		} else {
			add(start, value)
		}
		if f.Form == "10-K" || start != january {
			add(january, year)
		}
		cash = append(cash, map[string]any{"end": f.Report, "val": 9_000_000_000 + value, "accn": f.Accession, "fy": fy, "fp": fp, "form": f.Form, "filed": f.Filed})
	}
	unit := func(label string, rows []map[string]any) map[string]any {
		return map[string]any{"label": label, "units": map[string]any{"USD": rows}}
	}
	eps := map[string]any{"label": "Earnings Per Share, Diluted", "units": map[string]any{"USD/shares": perShares}}
	return encode(map[string]any{"cik": 1, "entityName": "Demo Motors, Inc.", "facts": map[string]any{"us-gaap": map[string]any{
		"Revenues":                              unit("Revenues", revenue),
		"NetIncomeLoss":                         unit("Net Income (Loss)", income),
		"EarningsPerShareDiluted":               eps,
		"CashAndCashEquivalentsAtCarryingValue": unit("Cash and Cash Equivalents", cash),
	}}})
}

func encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func index(f Filing) string {
	p := fmt.Sprintf(indexPage, f.Filed, f.Filed)
	if f.release == "" {
		p = strings.Replace(p, "EX-99.1", "EX-10.1", 1)
	}
	return p
}

const indexPage = `<html><body><div class="formGrouping">
<div class="infoHead">Filing Date</div><div class="info">%s</div>
<div class="infoHead">Accepted</div><div class="info">%s 16:05:12</div>
</div><table class="tableFile" summary="Document Format Files">
<tr><th>Seq</th><th>Description</th><th>Document</th><th>Type</th><th>Size</th></tr>
<tr><td>1</td><td>8-K</td><td><a href="/ix?doc=/Archives/edgar/data/1/x/main.htm">main.htm</a> iXBRL</td><td>8-K</td><td>100</td></tr>
<tr><td>2</td><td>PRESS RELEASE</td><td><a href="https://evil.example/x/ex99-1.htm">ex99-1.htm</a></td><td>EX-99.1</td><td>100</td></tr>
<tr><td>3</td><td>LOGO</td><td><a href="/Archives/edgar/data/1/x/logo.jpg">logo.jpg</a></td><td>GRAPHIC</td><td>100</td></tr>
<tr><td>4</td><td>SLIDES</td><td><a href="/Archives/edgar/data/1/x/slides.pdf">slides.pdf</a></td><td>EX-99.2</td><td>100</td></tr>
</table></body></html>`
