package ask

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/topics"
)

// A Sunday, so that "yesterday" is a day without filings.
var sunday = time.Date(2026, 12, 27, 12, 0, 0, 0, sec.NewYork)

var write = flag.Bool("write", false, "rewrite testdata/corpus.txt with the current readings; check every changed line")

// Real companies, written from memory in the SEC's style. The order is invented.
var companies = func() *sec.Index {
	var list []sec.Company
	for i, line := range strings.Split(`NVDA|NVIDIA CORP
AAPL|Apple Inc.
GOOGL|Alphabet Inc.
MSFT|MICROSOFT CORP
AMZN|AMAZON COM INC
META|Meta Platforms, Inc.
TSLA|Tesla, Inc.
BRK-B|BERKSHIRE HATHAWAY INC
LLY|ELI LILLY & Co
WMT|Walmart Inc.
JPM|JPMORGAN CHASE & CO
XOM|EXXON MOBIL CORP
COST|COSTCO WHOLESALE CORP /NEW
NFLX|NETFLIX INC
PLTR|Palantir Technologies Inc.
AMD|ADVANCED MICRO DEVICES INC
BAC|BANK OF AMERICA CORP /DE/
KO|COCA COLA CO
GE|GENERAL ELECTRIC CO
UBER|Uber Technologies, Inc
T|AT&T INC.
DIS|Walt Disney Co
INTC|INTEL CORP
BA|BOEING CO
NOW|ServiceNow, Inc.
MCD|MCDONALDS CORP
PFE|PFIZER INC
GM|General Motors Co
F|FORD MOTOR CO
TGT|TARGET CORP
SBUX|STARBUCKS CORP
COF|CAPITAL ONE FINANCIAL CORP
XYZ|Block, Inc.
SNAP|Snap Inc
NET|Cloudflare, Inc.
MRNA|Moderna, Inc.
TSM|TAIWAN SEMICONDUCTOR MANUFACTURING CO LTD
BABA|Alibaba Group Holding Ltd
GIS|GENERAL MILLS INC
NKE|NIKE, Inc.
FSLR|FIRST SOLAR, INC.
OPEN|Opendoor Technologies Inc.
GAP|Gap, Inc.
CASH|PATHWARD FINANCIAL, INC.
FCF|FIRST COMMONWEALTH FINANCIAL CORP
AI|C3.ai, Inc.
GME|GameStop Corp.
SMCI|Super Micro Computer, Inc.
CHTR|CHARTER COMMUNICATIONS, INC. /MO/
C|CITIGROUP INC
GEHC|GE HealthCare Technologies Inc.
TMUS|T-Mobile US, Inc.
TROW|PRICE T ROWE GROUP INC
MSTR|Strategy Inc
ARM|Arm Holdings plc /UK
APLE|Apple Hospitality REIT, Inc.`, "\n") {
		ticker, name, _ := strings.Cut(line, "|")
		list = append(list, sec.Company{CIK: int64(i + 1), Ticker: ticker, Name: name})
	}
	return sec.NewIndex(list)
}()

func read(question string) Question { return Read(companies, question, Given{}, sunday) }

// brief is a reading on one line: company, topic, figure, form, item, [words],
// period, then a code and the companies suggested.
func brief(q Question) string {
	var out []string
	add := func(s string) {
		if s != "" {
			out = append(out, s)
		}
	}
	if q.Company != nil {
		add(q.Company.Ticker)
	}
	add(q.Topic)
	if q.Topic != "earnings" { // that always means the same four
		for _, id := range q.Figures {
			add("=" + id)
		}
	}
	add(q.Form)
	add(q.Item)
	if len(q.Words) > 0 {
		add("[" + strings.Join(q.Words, ", ") + "]")
	}
	if q.Why {
		add("why")
	}
	if p := q.Period; p != nil {
		add("(" + p.Label + ")")
	}
	if q.Also != nil {
		add("+ " + brief(Question{Topic: q.Also.Topic, Words: q.Also.Words, Form: q.Also.Form, Period: q.Also.Period}))
	}
	if q.Code != "" {
		add(q.Code)
		if q.Code == NoCompany || q.Code == SeveralFound {
			for _, s := range q.Suggestions {
				add(strings.ReplaceAll("<"+s.Q+">", "  ", " "))
			}
		}
	}
	return strings.Join(out, " ")
}

func TestCorpus(t *testing.T) {
	t.Parallel()
	const path = "testdata/corpus.txt"
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(file)), "\n")
	for i, line := range lines {
		question, want, ok := strings.Cut(line, " => ")
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		got := brief(read(question))
		lines[i] = question + " => " + got
		if (!ok || got != want) && !*write {
			t.Errorf("%s\n got %s\nwant %s", question, got, want)
		}
	}
	if *write {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The caller searches what a suggestion says, so it must be read the way it was meant.
func TestSuggestionsAreReadBackTheSame(t *testing.T) {
	t.Parallel()
	file, err := os.ReadFile("testdata/corpus.txt")
	if err != nil {
		t.Fatal(err)
	}
	tesla, _ := companies.Ticker("TSLA")
	for line := range strings.Lines(string(file)) {
		question, _, ok := strings.Cut(line, " => ")
		if !ok {
			continue
		}
		q := read(question)
		for _, s := range q.Suggestions {
			if again := read(s.Q); again.Code != "" {
				t.Errorf("%q suggests %q, which gives %s", question, s.Q, again.Code)
			}
		}
		if q.Code == Future {
			continue
		}
		s := q.about(tesla)
		again := read(s.Q)
		if len(q.Words) > 0 && q.Period != nil && q.Topic == "" && q.Figure == "" {
			q.Period, again.Period = nil, nil // without the words, dates can only mean when it was filed
		}
		if again.Company == nil || *again.Company != tesla || again.Topic != q.Topic || again.Figure != q.Figure || len(q.Words) == 0 && q.Code == "" && !slices.Equal(again.Figures, q.Figures) || again.Form != q.Form ||
			again.Item != q.Item || fmt.Sprint(period(again)) != fmt.Sprint(period(q)) {
			t.Errorf("%q\n became %q\n was %s\n now %s", question, s.Q, brief(q), brief(again))
		}
	}
}

func period(q Question) Period {
	if q.Period == nil {
		return Period{}
	}
	return *q.Period
}

// Two entries with the same words would hide each other.
func TestEveryPhraseLeadsToItsOwnTopic(t *testing.T) {
	t.Parallel()
	check := func(say string, want kind, id string) {
		low := []byte(strings.TrimSuffix(strings.ToLower(say), "*"))
		words := tokens(low)
		if p, n := phraseAt(low, words); p.kind != want || p.id != id || n != len(words) {
			t.Errorf("%q should be %q, but %d of its words are read as %q", say, id, n, p.id)
		}
	}
	for _, topic := range topics.All {
		for _, say := range topic.Say {
			check(say, aTopic, topic.ID)
		}
	}
	for _, f := range figureWords {
		for _, say := range f.say {
			check(say, aFigure, f.id)
		}
	}
	for _, say := range onlyWords {
		check(say, justWords, "")
	}
}

// docs/asking.md must give a working example of everything that can be asked.
func TestTheGuideIsTrue(t *testing.T) {
	t.Parallel()
	guide, err := os.ReadFile("../../../docs/asking.md")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for line := range strings.Lines(string(guide)) {
		cells := strings.Split(line, "|")
		if len(cells) != 5 || !strings.Contains(cells[3], "`") {
			continue
		}
		id, question := strings.Trim(cells[1], " `"), strings.Trim(cells[3], " `")
		q := read(question)
		if q.Code != "" || q.Topic != id && q.Figure != id {
			t.Errorf("%q should be about %s, but was read as %s", question, id, brief(q))
		}
		seen[id] = true
	}
	for _, topic := range topics.All {
		if !seen[topic.ID] {
			t.Errorf("no example for %s", topic.ID)
		}
	}
	for _, f := range figureWords {
		if !seen[f.id] {
			t.Errorf("no example for %s", f.id)
		}
	}
}

func TestFilters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		question string
		given    Given
		want     string
	}{
		{"And in 2022?", Given{Company: "TSLA"}, "TSLA (filed in 2022)"},
		{"what about their debt", Given{Company: "tesla"}, "TSLA borrowing"},
		{"", Given{Company: "TSLA", Form: "10k"}, "TSLA 10-K"},
		{"tsla revenue", Given{Company: "TSLA"}, "TSLA =revenue"},
		{"Apple payments", Given{Company: "TSLA"}, "TSLA [apple, payments]"},
		{"Tesla 8-K risks", Given{Form: "10-Q/A"}, "TSLA risks 10-Q"},
		{"Tesla layoffs in 2020", Given{From: "2024-01-01", To: "2024-06-30"}, "TSLA layoffs (filed from Jan 1, 2024 to Jun 30, 2024)"},
		{"Tesla layoffs", Given{To: "2024-06-30"}, "TSLA layoffs (filed up to Jun 30, 2024)"},
		{"Tesla revenue", Given{From: "2024-01-01", To: "2024-12-31"}, "TSLA =revenue (covers calendar 2024)"},
		{"Tesla", Given{From: "2027-01-01"}, "TSLA future"},
		{"Tesla", Given{Form: "S-1"}, "bad_filter"},
		{"Tesla", Given{From: "last week"}, "bad_filter"},
		{"Tesla", Given{To: "2024-02-30"}, "bad_filter"},
		{"Tesla", Given{From: "2024-02-02", To: "2024-02-01"}, "bad_filter"},
		{"Tesla", Given{Company: "NOBODY"}, "bad_filter"},
	} {
		got := Read(companies, tc.question, tc.given, sunday)
		if brief(got) != tc.want || (got.Code == "") != (got.Message == "") {
			t.Errorf("%q %+v\n got %s (%s)\nwant %s", tc.question, tc.given, brief(got), got.Message, tc.want)
		}
	}
}

func TestNotesSayWhatWasNotTakenLiterally(t *testing.T) {
	t.Parallel()
	for question, want := range map[string]string{
		"Tesla 8-Ks excluding earnings":             "can't leave things out",
		"Why did TSLA drop yesterday?":              "can't say why a price moved",
		"Tesla 8-K yesterday":                       "weekend",
		"Tesla profit":                              "net income",
		"Tesla cash on December 31, 2023":           "looks at Q4 2023",
		"Tesla revenue last month":                  "the newest one",
		"Tesla revenue before 2020":                 "looks at 2019",
		"Tesla lawsuits after 2024 and before 2020": "don't fit together",
		"Apple 10-K and 10-Q risks":                 "More than one form",
		"Tesla 10-K/A 2023":                         "amended",
		"Tesla revenue filed in 2024":               "not by when they were filed",
		"Microsoft 10-K year ended June 30, 2024":   "was in 2023",
		"Tesla loss 2017":                           "below zero",
	} {
		if notes := strings.Join(read(question).Notes, " "); !strings.Contains(notes, want) {
			t.Errorf("%q: notes %q don't say %q", question, notes, want)
		}
	}
	if q := read("has Tesla changed leadership recently?"); q.Period == nil || !q.Period.Recent || len(q.Notes) > 0 {
		t.Errorf("recently: %+v", q)
	}
}

func TestOnlyWordsRepeatTheQuestion(t *testing.T) {
	t.Parallel()
	for _, question := range []string{
		"telsa zebra revenue", "Apple zebra vs NVIDIA zebra", "should I buy zebra", "zebra S-1", "Tesla zebra revenue 2031",
		"which companies zebra", "Tesla zebra 8-K excluding zebra", "why did Tesla zebra drop",
	} {
		q := read(question)
		if said := fmt.Sprint(q.Message, q.Notes, q.Suggestions, period(q)); strings.Contains(said, "zebra") {
			t.Errorf("%q is repeated in %s", question, said)
		}
	}
}

func TestLength(t *testing.T) {
	t.Parallel()
	if got := read("Tesla " + strings.Repeat("a", 294)).Code; got != "" {
		t.Errorf("300 bytes: %s", got)
	}
	if got := read("Tesla " + strings.Repeat("a", 295)).Code; got != TooLong {
		t.Errorf("301 bytes: %s", got)
	}
}

func FuzzRead(f *testing.F) {
	for _, s := range []string{
		"has Tesla changed leadership recently?", "BRK.B’s cash 13/13/2024", "Tesla\x00\xff 收入 Q1 to Q3 '24", "$ & ' - |", "$$TSLA's's r&d&", "İTesla ẞ May 31",
		"last 999 years since before 1993-02-29",
	} {
		f.Add(s, "TSLA", "2024-01-01")
	}
	f.Fuzz(func(t *testing.T, question, company, from string) {
		text := clean(question)
		if len(text.low) != len(text.typed) {
			t.Fatal("the copies have different lengths")
		}
		for _, found := range [][]sec.Match{companies.Strong(text.typed), companies.Weak(text.typed), companies.Guess(text.typed, text.typed)} {
			for _, m := range found {
				if m.Start < 0 || m.Start >= m.End || m.End > len(text.typed) || !utf8.ValidString(text.typed[m.Start:m.End]) {
					t.Fatalf("bad position %+v", m)
				}
			}
		}
		for _, q := range []Question{read(question), Read(companies, question, Given{Company: company, From: from}, sunday)} {
			if (q.Code == "") != (q.Message == "") || q.Code == "" && q.Company == nil || len(q.Words) > maxWords {
				t.Fatalf("%+v", q)
			}
			for _, w := range q.Words {
				if !utf8.ValidString(w) {
					t.Fatalf("broken word %q", w)
				}
			}
			for _, s := range q.Suggestions {
				if again := read(s.Q); again.Code != "" {
					t.Fatalf("%q gives %s", s.Q, again.Code)
				}
			}
		}
	})
}

func BenchmarkRead(b *testing.B) {
	list := []sec.Company{{CIK: 1, Ticker: "TSLA", Name: "Tesla, Inc."}}
	for i := range 10_000 {
		list = append(list, sec.Company{CIK: int64(i + 2), Ticker: fmt.Sprintf("Z%d", i), Name: fmt.Sprintf("Zed%d Global Holdings Corp", i)})
	}
	ix := sec.NewIndex(list)
	for name, question := range map[string]string{
		"usual":   "has Tesla changed leadership recently?",
		"longest": strings.Repeat("global q3 zedd 1/2 may ", 13),
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				Read(ix, question, Given{}, sunday)
			}
		})
	}
}
