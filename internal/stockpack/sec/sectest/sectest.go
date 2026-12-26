// Package sectest is a stand-in for the SEC's website. It invents two
// companies, so tests and the demo server never touch the real one.
package sectest

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

const (
	EarningsAccession = "0000000001-26-000003"
	filings           = 14
)

// SEC answers requests in memory. Set the fields before use.
type SEC struct {
	// Before, if set, runs ahead of each request. A non-zero status is returned
	// instead of the normal page.
	Before func(*http.Request) (status int)

	mu   sync.Mutex
	urls []string
}

func (s *SEC) Requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.urls...)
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
	const folder = "/Archives/edgar/data/1/"
	switch p := r.URL.Path; {
	case p == "/files/company_tickers.json":
		return page(r, 200, "application/json",
			`{"0":{"cik_str":1,"ticker":"DEMO","title":"Demo Motors, Inc."},"1":{"cik_str":2,"ticker":"NEW-B","title":"New Listing Co"}}`), nil
	case p == "/submissions/CIK0000000001.json":
		return page(r, 200, "application/json", submissions()), nil
	case p == "/submissions/CIK0000000002.json":
		return page(r, 200, "application/json", `{"filings":{"recent":{"accessionNumber":[],"filingDate":[],"acceptanceDateTime":[],"form":[],"items":[],"primaryDocument":[]}}}`), nil
	case strings.HasPrefix(p, folder) && strings.HasSuffix(p, "-index.html"):
		return page(r, 200, "text/html", index(p)), nil
	case strings.HasPrefix(p, folder) && strings.HasSuffix(p, "/main.htm"):
		return page(r, 200, "text/html", mainDoc), nil
	case strings.HasPrefix(p, folder) && strings.HasSuffix(p, "/ex99-1.htm"):
		return page(r, 200, "text/html", pressRelease), nil
	}
	return page(r, 404, "text/html", "not found"), nil
}

func page(r *http.Request, status int, kind, body string) *http.Response {
	return &http.Response{StatusCode: status, Request: r, Header: http.Header{"Content-Type": {kind}},
		Body: io.NopCloser(strings.NewReader(body))}
}

func accession(i int) string {
	if i == 0 {
		return EarningsAccession
	}
	return fmt.Sprintf("0000000001-26-%06d", 100-i)
}

func day(i int) string { return fmt.Sprintf("2026-%02d-%02d", 12-i/3, 28-i%3) }

// submissions mixes in forms Trace ignores (4 and SC 13G).
func submissions() string {
	var acc, date, at, form, items, doc []string
	kinds := []string{"8-K", "4", "10-Q", "8-K", "SC 13G", "10-K", "8-K/A"}
	for i := range filings * 2 {
		k := kinds[i%len(kinds)]
		acc = append(acc, `"`+accession(i)+`"`)
		d := day(i)
		date = append(date, `"`+d+`"`)
		// Like the real list at times: New York time wrongly marked as UTC.
		at = append(at, `"`+d+`T16:05:12.000Z"`)
		form = append(form, `"`+k+`"`)
		it := ""
		if strings.HasPrefix(k, "8-K") {
			it = "2.02,9.01"
		}
		items = append(items, `"`+it+`"`)
		doc = append(doc, `"main.htm"`)
	}
	j := func(s []string) string { return "[" + strings.Join(s, ",") + "]" }
	return fmt.Sprintf(`{"filings":{"recent":{"accessionNumber":%s,"filingDate":%s,"acceptanceDateTime":%s,"form":%s,"items":%s,"primaryDocument":%s}}}`,
		j(acc), j(date), j(at), j(form), j(items), j(doc))
}

// index is the page of the filing whose number is in path.
func index(path string) string {
	date := day(0)
	for i := range filings * 2 {
		if strings.HasSuffix(path, "/"+accession(i)+"-index.html") {
			date = day(i)
		}
	}
	return fmt.Sprintf(indexPage, date, date)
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

const mainDoc = `<html><head><title>x</title></head><body><div style="display:none"><ix:header>hidden tag</ix:header></div>
<p>Item 2.02 Results of Operations</p><p>On December 28, Demo Motors
issued a press&nbsp;release.</p><script>alert("never shown")</script></body></html>`

const pressRelease = `<html><body><p>Demo Motors lowers its full-year forecast</p>
<table><tr><td><p>Revenue</p></td><td>$</td><td>4.1 billion</td></tr><tr><td>Deliveries</td><td></td><td>81,000</td></tr></table>
<p>&#8220;Demand was weaker than we planned for,&#8221; said the chief executive.</p></body></html>`
