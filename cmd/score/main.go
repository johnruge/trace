// Command score asks a running Trace the questions in key.json and counts how many
// answers are right. Six readers made the key from the filings themselves, without
// seeing what Trace says. Set TRACE_KEY to an account's key to go faster.
//
//	go run ./cmd/score http://localhost:8080
package main

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed key.json
var keyFile []byte

type company struct {
	Ticker   string
	Quarters []quarter
	Events   []event
}

type quarter struct {
	End, Filed string
	Revenue    string
	Operating  string `json:"operating_income"`
	NetIncome  string `json:"net_income"`
	EPS        string
}

type event struct{ Topic, Filed, Quote string }

type reply struct {
	Status     string
	RetryAfter int
	Results    []struct {
		Filed, Text, Whole string
		Figure             *struct{ Metric, Value string }
	}
}

// The filings in the key were made between these days.
const during = " from June 1, 2026 to December 27, 2026"

var ask = map[string]string{
	"leadership": "leadership changes", "board": "board of directors changes", "dividend": "dividend", "buyback": "buyback",
	"guidance": "guidance", "deal": "acquisitions", "borrowing": "new debt", "vote": "shareholder vote",
}

// score counts by subject: right, found only as a filing, wrong, and missing.
type score struct{ right, near, wrong, missing int }

func main() {
	base := "http://localhost:8080"
	if len(os.Args) > 1 {
		base = strings.TrimSuffix(os.Args[1], "/")
	}
	var companies []company
	if err := json.Unmarshal(keyFile, &companies); err != nil {
		fail(err)
	}
	var mu sync.Mutex
	scores := map[string]*score{}
	count := func(subject, detail string, add func(*score)) {
		mu.Lock()
		defer mu.Unlock()
		if scores[subject] == nil {
			scores[subject] = &score{}
		}
		add(scores[subject])
		if detail != "" {
			fmt.Println(detail)
		}
	}
	var wg sync.WaitGroup
	places := make(chan struct{}, 4)
	each := func(q string, check func(reply)) {
		wg.Go(func() {
			places <- struct{}{}
			defer func() { <-places }()
			r, err := find(base, q)
			if err != nil {
				fail(err)
			}
			check(r)
		})
	}
	for _, c := range companies {
		for _, q := range c.Quarters {
			end, err := time.Parse(time.DateOnly, q.End)
			if err != nil {
				fail(err)
			}
			each("$"+c.Ticker+" earnings quarter ended "+end.Format("January 2, 2006"), func(r reply) { checkFigures(c.Ticker, q, r, count) })
		}
		for topic, words := range ask {
			events := slices.DeleteFunc(slices.Clone(c.Events), func(e event) bool { return e.Topic != topic })
			if len(events) > 0 {
				each("$"+c.Ticker+" "+words+during, func(r reply) { checkEvents(c.Ticker, events, r, count) })
			}
		}
	}
	wg.Wait()
	fmt.Printf("\n%-18s %6s %12s %6s %8s\n", "", "right", "filing only", "wrong", "missing")
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for name := range scores {
			if !yield(name) {
				return
			}
		}
	}) {
		s := scores[name]
		fmt.Printf("%-18s %6d %12d %6d %8d\n", name, s.right, s.near, s.wrong, s.missing)
	}
}

func checkFigures(ticker string, q quarter, r reply, count func(string, string, func(*score))) {
	for metric, want := range map[string]string{"revenue": q.Revenue, "operating_income": q.Operating, "net_income": q.NetIncome, "eps": q.EPS} {
		if want == "" {
			continue
		}
		got := ""
		for _, x := range r.Results {
			if x.Figure != nil && x.Figure.Metric == metric && (got == "" || same(x.Figure.Value, want, metric)) {
				got = x.Figure.Value
			}
		}
		about := fmt.Sprintf("%s %s %s", ticker, q.End, metric)
		switch {
		case got == "":
			count("figure: "+metric, about+": missing, should be "+want, func(s *score) { s.missing++ })
		case same(got, want, metric):
			count("figure: "+metric, "", func(s *score) { s.right++ })
		default:
			count("figure: "+metric, about+": got "+got+", should be "+want, func(s *score) { s.wrong++ })
		}
	}
}

// same allows for tables that are rounded to millions.
func same(got, want, metric string) bool {
	a, _ := strconv.ParseFloat(got, 64)
	b, _ := strconv.ParseFloat(want, 64)
	if metric == "eps" {
		return math.Abs(a-b) < 0.006
	}
	return math.Abs(a-b) <= 2_000_000
}

func checkEvents(ticker string, events []event, r reply, count func(string, string, func(*score))) {
	for _, e := range events {
		quote := words(e.Quote)
		right, near := false, false
		for _, x := range r.Results {
			near = near || x.Filed == e.Filed
			right = right || x.Filed == e.Filed && strings.Contains(words(x.Text+" "+x.Whole), firstWords(quote, 8))
		}
		about := fmt.Sprintf("%s %s filed %s: ", ticker, e.Topic, e.Filed)
		switch {
		case right:
			count("news: "+e.Topic, "", func(s *score) { s.right++ })
		case near:
			count("news: "+e.Topic, about+"only the filing: "+e.Quote, func(s *score) { s.near++ })
		default:
			count("news: "+e.Topic, about+"missing: "+e.Quote, func(s *score) { s.missing++ })
		}
	}
}

var notWord = regexp.MustCompile(`[^a-z0-9]+`)

func words(s string) string { return notWord.ReplaceAllString(strings.ToLower(s), " ") }

func firstWords(s string, n int) string {
	all := strings.Fields(s)
	return strings.Join(all[:min(n, len(all))], " ")
}

func find(base, question string) (r reply, err error) {
	for range 40 {
		req, err := http.NewRequest("GET", base+"/api/find?"+url.Values{"q": {question}, "limit": {"10"}}.Encode(), nil)
		if err != nil {
			return r, err
		}
		if key := os.Getenv("TRACE_KEY"); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return r, err
		}
		r = reply{}
		wrong := json.NewDecoder(res.Body).Decode(&r)
		res.Body.Close()
		wait := r.RetryAfter
		switch {
		case res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusServiceUnavailable:
			wait, _ = strconv.Atoi(res.Header.Get("Retry-After"))
		case res.StatusCode != http.StatusOK:
			return r, fmt.Errorf("%s: %s", question, res.Status)
		case wrong != nil:
			return r, wrong
		case r.Status != "fetching":
			return r, nil
		}
		time.Sleep(time.Duration(cmp.Or(wait, 3)) * time.Second)
	}
	return r, fmt.Errorf("%s: no answer after many tries", question)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
