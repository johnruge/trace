package moves

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/stockpack/filings"
)

const reportFile = "../../../docs/move-report.md"

var update = flag.Bool("update", false, "rewrite "+reportFile)

// question is an invented price move whose reason we decided ourselves.
type question struct {
	Name    string
	Days    []Day
	Filings []filings.FilingInfo
	Reason  string // accession of the filing behind the move, or empty if none was
}

const (
	right   = "right"
	extra   = "right, plus others"
	blamed  = "wrong: blamed a filing"
	missed  = "wrong: missed it"
	unknown = "can't say: no time"
)

var results = []string{right, extra, unknown, missed, blamed}

// grade scores one answer. unsure holds filings the rules couldn't place in time.
func grade(reason string, picked, unsure []string) string {
	switch {
	case slices.Contains(picked, reason) && len(picked) == 1:
		return right
	case slices.Contains(picked, reason):
		return extra
	case len(picked) > 0:
		return blamed
	case len(unsure) > 0:
		return unknown
	case reason == "":
		return right
	}
	return missed
}

func TestGrade(t *testing.T) {
	for _, c := range []struct {
		name           string
		reason         string
		picked, unsure []string
		want           string
	}{
		{"found it", "a", []string{"a"}, nil, right},
		{"found it among others", "a", []string{"a", "b"}, nil, extra},
		{"nothing to find", "", nil, nil, right},
		{"nothing to find, but one has no time", "", nil, []string{"b"}, unknown},
		{"nothing to find, but picked one", "", []string{"b"}, nil, blamed},
		{"the reason has no time", "a", nil, []string{"a"}, unknown},
		{"the reason has no time and another was picked", "a", []string{"b"}, []string{"a"}, blamed},
		{"missed it", "a", nil, nil, missed},
		{"missed it and picked another", "a", []string{"b"}, nil, blamed},
	} {
		if got := grade(c.reason, c.picked, c.unsure); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestReport asks every question and compares the results with the saved
// report, so a change in the rules shows up as a change in the report.
func TestReport(t *testing.T) {
	raw, err := os.ReadFile("testdata/questions.json")
	if err != nil {
		t.Fatal(err)
	}
	var questions []question
	if err := json.Unmarshal(raw, &questions); err != nil {
		t.Fatal(err)
	}

	var table strings.Builder
	rules, byDate := map[string]int{}, map[string]int{}
	for _, q := range questions {
		if q.Reason != "" && !slices.ContainsFunc(q.Filings, func(f filings.FilingInfo) bool { return f.Accession == q.Reason }) {
			t.Fatalf("%s: the reason %q is not one of the filings", q.Name, q.Reason)
		}
		day := q.Days[len(q.Days)-1].Date
		m, err := Explain(q.Days, day, q.Filings)
		if err != nil {
			t.Fatalf("%s: %v", q.Name, err)
		}
		var picked, unsure, sameDate []string
		for _, c := range m.InTime {
			picked = append(picked, c.Filing.Accession)
		}
		for _, f := range m.Unknown {
			unsure = append(unsure, f.Accession)
		}
		for _, f := range q.Filings {
			if f.FilingDate == day {
				sameDate = append(sameDate, f.Accession)
			}
		}
		a, b := grade(q.Reason, picked, unsure), grade(q.Reason, sameDate, nil)
		rules[a]++
		byDate[b]++
		fmt.Fprintf(&table, "| %s | %+.0f%% | %s | %s |\n", q.Name, m.Percent, a, b)
	}

	var totals strings.Builder
	for _, r := range results {
		fmt.Fprintf(&totals, "| %s | %d | %d |\n", r, rules[r], byDate[r])
	}
	got := fmt.Sprintf(reportPage, len(questions), totals.String(), table.String())
	if *update {
		if err := os.WriteFile(reportFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(reportFile)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the results changed. If that is intended, run `make report` and check the difference.\n%s", got)
	}
}

const reportPage = `<!-- Written by "make report". Don't edit by hand. -->
# How well do the rules explain price moves?

%d invented price moves, each with a reason decided in advance. They were
picked to cover different situations, including ones the rules can't handle, so
the totals are not a measure of how often the rules would be right on real moves.

"Rules" picks filings by the time the SEC accepted them. "Same date" is the
obvious shortcut, for comparison: pick filings dated the day of the move.

| Result | Rules | Same date |
|---|---|---|
%s
| Price move | Change | Rules | Same date |
|---|---|---|---|
%s
The rules check timing only. They can't tell an important filing from a routine
one, and they miss a filing that arrives after the move it explains.

The questions are in ` + "`internal/stockpack/moves/testdata/questions.json`" + `.
`
