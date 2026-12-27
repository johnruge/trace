// Package sec reads company filings from the U.S. Securities and Exchange
// Commission.
package sec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the server image has no time zone files

	"golang.org/x/net/html"

	"github.com/johnruge/trace/internal/core/fetch"
)

var ErrUnknownTicker = errors.New("no company uses that ticker")

const (
	tickersURL = "https://www.sec.gov/files/company_tickers.json"
	tickersTTL = 24 * time.Hour

	// Every is the gap to leave between requests. 200 ms could fit 6 into one second.
	Every = 220 * time.Millisecond
)

type Client struct {
	get *fetch.Client

	mu       sync.Mutex
	tickers  map[string]Company
	loadedAt time.Time
}

// New builds a client that follows the SEC's fair-access rules: it says who is
// asking, and stays under 5 requests in any second. The SEC's own limit is 10
// per person, counted across all their machines, so everything that contacts the
// SEC must share one limit. transport is nil outside tests.
func New(contact string, limit fetch.Limit, transport http.RoundTripper) *Client {
	return &Client{get: fetch.New(fetch.Options{
		Hosts:     []string{"www.sec.gov", "data.sec.gov"},
		UserAgent: "Trace " + contact,
		Limit:     limit,
		MaxBytes:  30 << 20,
		Timeout:   45 * time.Second,
		Cooldown:  10 * time.Minute,
		Transport: transport,
	})}
}

type Company struct {
	CIK    int64  `json:"cik"` // the SEC's permanent company number
	Ticker string `json:"ticker"`
	Name   string `json:"name"`
}

type Filing struct {
	Accession   string // the SEC's unique filing number
	CIK         int64
	Form        string
	FilingDate  string   // YYYY-MM-DD
	AcceptedRaw string   // can be hours off; use the time Documents returns
	Items       []string // 8-K section numbers, such as 5.02
	PrimaryDoc  string
}

type Document struct {
	Name    string
	Type    string // such as 8-K or EX-99.1
	URL     string
	Content []byte
	Text    string
}

var tickerShape = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,5}(-[A-Z0-9]{1,3})?$`)

// CleanTicker turns input like " $brk.b " into "BRK-B", the SEC's spelling.
func CleanTicker(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(s), "$"))
	s = strings.ReplaceAll(s, ".", "-")
	return s, tickerShape.MatchString(s)
}

func (c *Client) Company(ctx context.Context, ticker string) (Company, error) {
	c.mu.Lock()
	tickers, fresh := c.tickers, time.Since(c.loadedAt) < tickersTTL
	c.mu.Unlock()
	if !fresh {
		var err error
		if tickers, err = c.loadTickers(ctx); err != nil {
			return Company{}, err
		}
		c.mu.Lock()
		c.tickers, c.loadedAt = tickers, time.Now()
		c.mu.Unlock()
	}
	co, ok := tickers[ticker]
	if !ok {
		return Company{}, ErrUnknownTicker
	}
	return co, nil
}

func (c *Client) loadTickers(ctx context.Context) (map[string]Company, error) {
	body, _, err := c.get.Get(ctx, tickersURL)
	if err != nil {
		return nil, fmt.Errorf("company list: %w", err)
	}
	var rows map[string]struct {
		CIK    int64  `json:"cik_str"`
		Ticker string `json:"ticker"`
		Title  string `json:"title"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("read company list: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("the company list was empty")
	}
	m := make(map[string]Company, len(rows))
	for _, r := range rows {
		m[r.Ticker] = Company{CIK: r.CIK, Ticker: r.Ticker, Name: r.Title}
	}
	return m, nil
}

var (
	wantedForms    = []string{"8-K", "8-K/A", "10-Q", "10-Q/A", "10-K", "10-K/A"}
	accessionShape = regexp.MustCompile(`^\d{10}-\d{2}-\d{6}$`)
	fileShape      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// Recent lists the newest 8-K, 10-Q and 10-K filings, newest first.
func (c *Client) Recent(ctx context.Context, cik int64, limit int) ([]Filing, error) {
	body, _, err := c.get.Get(ctx, fmt.Sprintf("https://data.sec.gov/submissions/CIK%010d.json", cik))
	if err != nil {
		return nil, fmt.Errorf("filing list: %w", err)
	}
	var in struct {
		Filings struct {
			Recent struct {
				Accession []string `json:"accessionNumber"`
				Date      []string `json:"filingDate"`
				Accepted  []string `json:"acceptanceDateTime"`
				Form      []string `json:"form"`
				Items     []string `json:"items"`
				Primary   []string `json:"primaryDocument"`
			} `json:"recent"`
		} `json:"filings"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		return nil, fmt.Errorf("read filing list: %w", err)
	}
	// The SEC sends one array per column; a row is the same index in each.
	r := in.Filings.Recent
	n := len(r.Accession)
	for _, col := range [][]string{r.Date, r.Accepted, r.Form, r.Items, r.Primary} {
		if len(col) != n {
			return nil, errors.New("read filing list: columns have different lengths")
		}
	}
	var out []Filing
	for i := range n {
		if !slices.Contains(wantedForms, r.Form[i]) {
			continue
		}
		// These become part of an address, so check them even though the SEC sent them.
		if !accessionShape.MatchString(r.Accession[i]) || !fileShape.MatchString(r.Primary[i]) {
			continue
		}
		items := []string{}
		if r.Items[i] != "" {
			items = strings.Split(r.Items[i], ",")
		}
		out = append(out, Filing{
			Accession: r.Accession[i], CIK: cik, Form: r.Form[i], FilingDate: r.Date[i],
			AcceptedRaw: r.Accepted[i], Items: items, PrimaryDoc: r.Primary[i],
		})
	}
	slices.SortStableFunc(out, func(a, b Filing) int { return strings.Compare(b.FilingDate, a.FilingDate) })
	return out[:min(limit, len(out))], nil
}

// Documents downloads the main document and, for an 8-K, its press releases.
// Companies often put the actual news in exhibit 99.1, not the 8-K itself.
// It also returns when the SEC accepted the filing.
func (c *Client) Documents(ctx context.Context, f Filing) ([]Document, time.Time, error) {
	page, _, err := c.get.Get(ctx, f.IndexURL())
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("filing page: %w", err)
	}
	rows, accepted, err := parseIndex(page)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("read filing page: %w", err)
	}
	type file struct{ name, kind string }
	files := []file{{f.PrimaryDoc, f.Form}}
	if strings.HasPrefix(f.Form, "8-K") {
		for _, row := range rows {
			if strings.HasPrefix(row.kind, "EX-99") && readable(row.name) {
				files = append(files, file{row.name, row.kind})
			}
		}
	}
	docs := make([]Document, 0, len(files))
	for _, x := range files {
		u := f.folder() + x.name
		body, contentType, err := c.get.Get(ctx, u)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("download %s: %w", x.name, err)
		}
		text, err := Text(body, contentType)
		if err != nil {
			return nil, time.Time{}, fmt.Errorf("read %s: %w", x.name, err)
		}
		docs = append(docs, Document{Name: x.name, Type: x.kind, URL: u, Content: body, Text: text})
	}
	return docs, accepted, nil
}

func (f Filing) folder() string {
	return fmt.Sprintf("https://www.sec.gov/Archives/edgar/data/%d/%s/", f.CIK, strings.ReplaceAll(f.Accession, "-", ""))
}

// IndexURL is the filing's own page on sec.gov.
func (f Filing) IndexURL() string { return f.folder() + f.Accession + "-index.html" }

func readable(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	return fileShape.MatchString(name) && (ext == ".htm" || ext == ".html" || ext == ".txt")
}

type indexRow struct{ name, kind string }

// NewYork is the time zone of the stock market, and of the times on the SEC's
// filing pages, which show it without saying so.
var NewYork = func() *time.Location {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err) // can't happen: the zone is built into the program
	}
	return loc
}()

// parseIndex reads the filing page's "Accepted" time and its table: number,
// description, document, type, size. Only the file name is kept from each link,
// never its address.
func parseIndex(page []byte) ([]indexRow, time.Time, error) {
	root, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil, time.Time{}, err
	}
	var rows []indexRow
	var accepted, label string
	tables := 0
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "table" && strings.Contains(attr(n, "class"), "tableFile") {
			tables++
		}
		// Each fact is a pair of boxes: a label, then its value.
		switch attr(n, "class") {
		case "infoHead":
			label = strings.TrimSpace(plain(n))
		case "info":
			if label == "Accepted" {
				accepted = strings.TrimSpace(plain(n))
			}
			label = ""
		}
		if n.Data != "tr" {
			continue
		}
		var cells []*html.Node
		for c := range n.ChildNodes() {
			if c.Type == html.ElementNode && c.Data == "td" {
				cells = append(cells, c)
			}
		}
		if len(cells) < 4 {
			continue
		}
		for a := range cells[2].Descendants() {
			if a.Type == html.ElementNode && a.Data == "a" {
				rows = append(rows, indexRow{path.Base(attr(a, "href")), strings.TrimSpace(plain(cells[3]))})
				break
			}
		}
	}
	if tables == 0 {
		// Better to fail than to quietly save an 8-K without its press release.
		return nil, time.Time{}, errors.New("the filing page has an unexpected layout")
	}
	at, err := time.ParseInLocation(time.DateTime, accepted, NewYork)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("accepted time: %w", err)
	}
	return rows, at, nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
