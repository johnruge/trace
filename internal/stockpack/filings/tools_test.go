package filings

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/core/claims"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
)

// use runs a tool by name, as the agent loop does.
func use(t *testing.T, s *Service, name, input string) agent.Result {
	t.Helper()
	for _, tool := range s.Tools() {
		if tool.Name == name {
			r, err := tool.Use(t.Context(), input)
			if err != nil {
				t.Fatalf("%s %q: %v", name, input, err)
			}
			return r
		}
	}
	t.Fatalf("no tool %s", name)
	return agent.Result{}
}

// save adds a filing with one document straight to the database.
func save(t *testing.T, s *Service, accession, date, text string) (id int64) {
	t.Helper()
	_, err := s.DB.Exec(t.Context(), `INSERT INTO companies (cik, name) VALUES (1, 'Demo Motors, Inc.') ON CONFLICT DO NOTHING`)
	if err == nil {
		_, err = s.DB.Exec(t.Context(), `INSERT INTO filings (accession, cik, form, filing_date, accepted_raw)
			VALUES ($1, 1, '10-K', $2::text::date, '')`, accession, date)
	}
	if err == nil {
		err = s.DB.QueryRow(t.Context(), `INSERT INTO documents (accession, name, doc_type, url, content, sha256, body_text)
			VALUES ($1, 'main.htm', '10-K', '', '', '', $2) RETURNING id`, accession, text).Scan(&id)
	}
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestListFilings(t *testing.T) {
	t.Parallel()
	fake := &sectest.SEC{}
	s := service(t, fake)
	if r := use(t, s, "list_filings", "DEMO"); !strings.Contains(r.Shown, "No filings are saved for Demo Motors") {
		t.Errorf("nothing saved: %q", r.Shown)
	}
	if n := count(t, s, "filings"); n != 0 {
		t.Errorf("listing saved %d filings", n)
	}
	looked, err := s.Lookup(t.Context(), "DEMO")
	if err != nil {
		t.Fatal(err)
	}
	before := len(fake.Requests())
	r := use(t, s, "list_filings", " $demo ")
	newest := looked.Filings[0]
	want := fmt.Sprintf("Saved filings of Demo Motors, Inc. (DEMO), newest first:\n\n"+
		"8-K filed %s, items 2.02, 9.01\n- document %d: 8-K, main.htm\n- document %d: EX-99.1, ex99-1.htm\n\n10-Q filed ",
		newest.FilingDate, newest.Documents[0].ID, newest.Documents[1].ID)
	if !strings.HasPrefix(r.Shown, want) {
		t.Errorf("got %q, want it to start %q", r.Shown, want)
	}
	if n := strings.Count(r.Shown, " filed "); n != 10 || strings.Contains(r.Shown, "Older") {
		t.Errorf("listed %d filings: %q", n, r.Shown)
	}
	if len(r.Sources) != 0 {
		t.Error("a list is not something to quote")
	}
	if len(fake.Requests()) != before {
		t.Error("listing contacted the SEC again")
	}
}

func TestListFilingsStopsAtTheLimit(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	for i := range maxListed + 1 { // saved oldest first
		save(t, s, fmt.Sprintf("a-%02d", i), fmt.Sprintf("2026-01-%02d", i+1), "x")
		if i == maxListed-1 {
			if r := use(t, s, "list_filings", "DEMO"); strings.Contains(r.Shown, "Older filings") {
				t.Error("says there are older filings when all are listed")
			}
		}
	}
	r := use(t, s, "list_filings", "DEMO")
	dates := regexp.MustCompile(`2026-01-\d\d`).FindAllString(r.Shown, -1)
	if len(dates) != maxListed || dates[0] != "2026-01-21" || dates[maxListed-1] != "2026-01-02" ||
		!strings.Contains(r.Shown, "Older filings are saved too") {
		t.Errorf("got %v in %q", dates, r.Shown)
	}
}

func TestSearchDocument(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	filler := strings.Repeat("The company sells cars in the usual way. ", 30)
	var lines []string
	for range 30 {
		lines = append(lines, filler)
	}
	lines[4] = "The chief executive RESIGNED on Monday. " + filler
	lines[20] = "The chief executive bought a boat. " + filler
	text := strings.Join(lines, "\n")
	id := save(t, s, "a-1", "2026-02-03", text)

	r := use(t, s, "search_document", fmt.Sprintf("%d resign", id))
	if !strings.HasPrefix(r.Shown, fmt.Sprintf("Document %d: 10-K in the 10-K that Demo Motors, Inc. filed on 2026-02-03\nThe best 1 of 1 matching parts", id)) ||
		!strings.Contains(r.Shown, "[Part 5 of 30]\nThe chief executive RESIGNED") || strings.Contains(r.Shown, "boat") {
		t.Errorf("one word: %q", r.Shown)
	}
	if want := []agent.Source{{ID: fmt.Sprint(id), Text: text}}; !reflect.DeepEqual(r.Sources, want) {
		t.Error("the source must be the whole saved text")
	}

	// "the" is in every part, so the rarer words must decide what is shown.
	r = use(t, s, "search_document", fmt.Sprintf("%d the executive's boat", id))
	first, second := strings.Index(r.Shown, "RESIGNED"), strings.Index(r.Shown, "boat")
	if first < 0 || second < first || !strings.Contains(r.Shown, "The best 8 of 30") || strings.Count(r.Shown, "[Part ") != maxPassages {
		t.Errorf("several words: %q", r.Shown)
	}

	r = use(t, s, "search_document", fmt.Sprint(id))
	if !strings.Contains(r.Shown, "The start of the document:\n\n[Part 1 of 30]") || strings.Count(r.Shown, "[Part ") != maxPassages || len(r.Sources) != 1 {
		t.Errorf("no words: %q", r.Shown)
	}
	if len(r.Shown) > 20_000 {
		t.Errorf("%d bytes is more than the agent loop shows", len(r.Shown))
	}
}

func TestToolsTellTheModelAboutMistakes(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	id := save(t, s, "a-1", "2026-02-03", "Costs rose in 2025, and sales of 4000 cars held up.")
	empty := save(t, s, "a-2", "2026-02-04", "")
	for _, tc := range []struct{ tool, input, want string }{
		{"list_filings", "why did Tesla drop?", "is not a ticker"},
		{"list_filings", "NOPE", "No company uses the ticker NOPE"},
		{"search_document", "", "must start with a document number"},
		{"search_document", "revenue", "must start with a document number"},
		{"search_document", "999 revenue", "There is no document 999"},
		{"search_document", fmt.Sprintf("%d ose", id), "Nothing in document"}, // not the start of "rose"
		{"search_document", fmt.Sprintf("%d ?!", id), "Nothing in document"},
		{"search_document", fmt.Sprintf("%d Tesla's boat", id), "Nothing in document"}, // "s" is not "sales"
		{"search_document", fmt.Sprintf("%d TESLA’S boat", id), "Nothing in document"}, // nor with a curly mark
		{"search_document", fmt.Sprintf("%d 4.2", id), "Nothing in document"},          // not in "4000" and "2025"
		{"search_document", fmt.Sprint(empty), "has no text"},
		{"search_document", fmt.Sprintf("%d costs", empty), "has no text"},
	} {
		if r := use(t, s, tc.tool, tc.input); !strings.Contains(r.Shown, tc.want) || len(r.Sources) != 0 {
			t.Errorf("%s %q: %+v", tc.tool, tc.input, r)
		}
	}
}

func TestToolsStopWhenALookupFails(t *testing.T) {
	t.Parallel()
	refusing := service(t, &sectest.SEC{Before: func(*http.Request) int { return 403 }})
	if _, err := refusing.listFilings(t.Context(), "DEMO"); err == nil {
		t.Error("the SEC refused, but there was no error")
	}
	s := service(t, &sectest.SEC{})
	if _, err := s.SEC.Company(t.Context(), "DEMO"); err != nil {
		t.Fatal(err)
	}
	s.DB.Close()
	if _, err := s.listFilings(t.Context(), "DEMO"); err == nil {
		t.Error("list: the database is gone, but there was no error")
	}
	if _, err := s.searchDocument(t.Context(), "1 x"); err == nil {
		t.Error("search: the database is gone, but there was no error")
	}
}

func TestSplit(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"empty":      "",
		"short":      "One line.",
		"exact":      strings.Repeat("x", passageSize),
		"lines":      strings.Repeat("A short line.\n", 500),
		"one line":   strings.Repeat("word ", 2000),
		"no spaces":  "x" + strings.Repeat("€", passageSize),
		"long first": strings.Repeat("word ", 400) + "\nnext",
	} {
		parts := split(text)
		for _, p := range parts {
			if p == "" || len(p) > passageSize || !utf8.ValidString(p) {
				t.Errorf("%s: bad part of %d bytes", name, len(p))
			}
		}
		// Nothing is lost, and words stay whole.
		if name == "no spaces" {
			if strings.Join(parts, "") != text {
				t.Errorf("%s: text was lost", name)
			}
		} else if !reflect.DeepEqual(strings.Fields(strings.Join(parts, " ")), strings.Fields(text)) {
			t.Errorf("%s: words were lost or cut", name)
		}
		if name == "lines" && !strings.HasSuffix(parts[0], "A short line.") {
			t.Errorf("%s: cut inside a line: %q", name, parts[0])
		}
	}
}

func TestBestFindsWholeNumbers(t *testing.T) {
	t.Parallel()
	parts := []string{"Sales in 2025.", "Sales were $4.2 billion.", "It sold 4000 cars and 2 boats."}
	if picked, matches := best(parts, "4.2"); matches != 2 || !slices.Equal(picked, []int{1, 2}) {
		t.Errorf("picked %v of %d", picked, matches)
	}
}

func TestOneRareWordBeatsTwoCommonOnes(t *testing.T) {
	t.Parallel()
	parts := slices.Repeat([]string{"The cars."}, 20)
	parts[15] = "A boat."
	if picked, matches := best(parts, "the cars boat"); matches != 20 || !slices.Contains(picked, 15) {
		t.Errorf("picked %v of %d", picked, matches)
	}
}

// scripted is a model that lists filings, searches the document it was told
// about, and claims what it is given.
type scripted struct {
	lookups []agent.Choice
	draft   claims.Claim
}

func (m scripted) Next(_ context.Context, _ string, _ []agent.Tool, past []agent.Lookup, _ int) (agent.Choice, error) {
	if len(past) == len(m.lookups) {
		return agent.Choice{Done: true}, nil
	}
	return m.lookups[len(past)], nil
}

func (m scripted) Draft(context.Context, string, []agent.Lookup) ([]claims.Claim, error) {
	return []claims.Claim{m.draft}, nil
}

func (scripted) Supports(context.Context, string, []claims.Passage) (claims.Verdict, error) {
	return claims.Verdict{Supported: true}, nil
}

func (scripted) Fix(_ context.Context, _ []agent.Lookup, c claims.Claim, _ string) (claims.Claim, error) {
	return c, nil
}

func TestAgentQuotesASavedFiling(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	looked, err := s.Lookup(t.Context(), "DEMO")
	if err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprint(looked.Filings[0].Documents[1].ID)
	lookups := []agent.Choice{{Tool: "list_filings", Input: "DEMO"}, {Tool: "search_document", Input: id + " forecast"}}
	for quote, kept := range map[string]int{"lowers its full-year forecast": 1, "raises its full-year forecast": 0} {
		m := scripted{lookups, claims.Claim{Text: "The forecast changed.", Quotes: []claims.Quote{{Source: id, Text: quote}}}}
		a, err := agent.Run(t.Context(), m, s.Tools(), "Why did DEMO drop?")
		if err != nil || len(a.Kept) != kept || len(a.Removed) != 1-kept {
			t.Errorf("%q: %+v, %v", quote, a, err)
		}
	}
}
