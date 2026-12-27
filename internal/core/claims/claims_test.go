package claims

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

var sources = map[string]string{
	"10-Q": "Sales did not grow. Costs rose 5%.",
	"8-K":  "The chief executive\nresigned.",
}

// fake is a model with scripted answers. It records what it was asked.
type fake struct {
	verdicts []Verdict
	fixes    []Claim
	err      error

	calls    []string
	passages [][]Passage
	problems []string
}

func (f *fake) Supports(_ context.Context, claim string, p []Passage) (Verdict, error) {
	f.calls = append(f.calls, "supports "+claim)
	f.passages = append(f.passages, p)
	if len(f.verdicts) == 0 {
		return Verdict{}, f.err
	}
	v := f.verdicts[0]
	f.verdicts = f.verdicts[1:]
	return v, nil
}

func (f *fake) Fix(_ context.Context, c Claim, problem string) (Claim, error) {
	f.calls = append(f.calls, "fix "+c.Text)
	f.problems = append(f.problems, problem)
	if len(f.fixes) == 0 {
		return Claim{}, f.err
	}
	c = f.fixes[0]
	f.fixes = f.fixes[1:]
	return c, nil
}

func claim(text string, sourceAndQuote ...string) Claim {
	c := Claim{Text: text}
	for i := 0; i < len(sourceAndQuote); i += 2 {
		c.Quotes = append(c.Quotes, Quote{sourceAndQuote[i], sourceAndQuote[i+1]})
	}
	return c
}

var yes, no = Verdict{Supported: true}, Verdict{Why: "it says the opposite"}

func TestCheck(t *testing.T) {
	good := claim("Costs rose", "10-Q", "Costs rose 5%.")
	bad := claim("Costs rose", "10-Q", "Costs rose 6%.")
	keptGood := []Kept{{"Costs rose", []Evidence{{"10-Q", 20, 34}}}}

	for name, tc := range map[string]struct {
		draft    Claim
		verdicts []Verdict
		fixes    []Claim
		kept     []Kept
		problem  string // why it was removed
		calls    string
	}{
		"good": {draft: good, verdicts: []Verdict{yes}, kept: keptGood, calls: "supports"},
		"two sources": {
			draft:    claim("Both", "8-K", "executive resigned", "10-Q", "Costs rose"),
			verdicts: []Verdict{yes},
			kept:     []Kept{{"Both", []Evidence{{"8-K", 10, 28}, {"10-Q", 20, 30}}}},
			calls:    "supports",
		},
		"quote fixed": {draft: bad, fixes: []Claim{good}, verdicts: []Verdict{yes}, kept: keptGood, calls: "fix supports"},
		"claim fixed": {
			draft: claim("Costs fell", "10-Q", "Costs rose 5%."), verdicts: []Verdict{no, yes}, fixes: []Claim{good},
			kept: keptGood, calls: "supports fix supports",
		},
		"quote still wrong":       {draft: bad, fixes: []Claim{bad}, problem: `not in source "10-Q": "Costs rose 6%."`, calls: "fix"},
		"still not supported":     {draft: good, verdicts: []Verdict{no, no}, fixes: []Claim{good}, problem: "it says the opposite", calls: "supports fix supports"},
		"fix breaks the quote":    {draft: good, verdicts: []Verdict{no}, fixes: []Claim{bad}, problem: "not in source", calls: "supports fix"},
		"one of two quotes bad":   {draft: claim("Both", "10-Q", "Costs rose", "8-K", "was fired"), fixes: []Claim{bad}, problem: "not in source", calls: "fix"},
		"quote from other source": {draft: claim("Costs rose", "8-K", "Costs rose 5%."), fixes: []Claim{claim("Costs rose", "8-K", "Costs rose 5%.")}, problem: `not in source "8-K"`, calls: "fix"},
		"unknown source":          {draft: bad, fixes: []Claim{claim("Costs rose", "10-K", "Costs rose")}, problem: `no source "10-K"`, calls: "fix"},
		"no quotes":               {draft: bad, fixes: []Claim{claim("Costs rose")}, problem: "no quote", calls: "fix"},
		"empty claim":             {draft: bad, fixes: []Claim{claim(" ", "10-Q", "Costs rose")}, problem: "claim is empty", calls: "fix"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fake{verdicts: tc.verdicts, fixes: tc.fixes, err: errors.New("asked too often")}
			kept, removed, err := Check(t.Context(), f, sources, []Claim{tc.draft})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(kept, tc.kept) {
				t.Errorf("kept %+v, want %+v", kept, tc.kept)
			}
			if tc.problem == "" && len(removed) > 0 ||
				tc.problem != "" && (len(removed) != 1 || !strings.Contains(removed[0].Problem, tc.problem)) {
				t.Errorf("removed %+v, want problem %q", removed, tc.problem)
			}
			var calls []string
			for _, c := range f.calls {
				calls = append(calls, strings.Fields(c)[0])
			}
			if got := strings.Join(calls, " "); got != tc.calls {
				t.Errorf("calls %q, want %q", got, tc.calls)
			}
		})
	}
}

func TestCheckSeveral(t *testing.T) {
	f := &fake{verdicts: []Verdict{yes, no, no, yes}, fixes: []Claim{claim("B2", "10-Q", "Costs rose")}}
	kept, removed, err := Check(t.Context(), f, sources, []Claim{
		claim("A", "10-Q", "Costs rose"), claim("B", "10-Q", "Costs rose"), claim("C", "10-Q", "Costs rose"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0].Text != "A" || kept[1].Text != "C" {
		t.Errorf("kept %+v", kept)
	}
	if len(removed) != 1 || removed[0].Claim.Text != "B2" {
		t.Errorf("removed %+v", removed)
	}
	if got := strings.Join(f.calls, ", "); got != "supports A, supports B, fix B, supports B2, supports C" {
		t.Errorf("calls: %s", got)
	}
	if !strings.Contains(f.problems[0], "it says the opposite") {
		t.Errorf("the fix was told %q", f.problems[0])
	}
}

func TestCheckStopsWhenTheModelFails(t *testing.T) {
	down := errors.New("model is down")
	good, bad := claim("A", "10-Q", "Costs rose"), claim("B", "10-Q", "Costs fell")
	for name, tc := range map[string]struct {
		second   Claim
		verdicts []Verdict
		fixes    []Claim
	}{
		"judging":       {good, []Verdict{yes}, nil},
		"fixing":        {bad, []Verdict{yes}, nil},
		"judging a fix": {bad, []Verdict{yes}, []Claim{good}},
	} {
		f := &fake{verdicts: tc.verdicts, fixes: tc.fixes, err: down}
		kept, removed, err := Check(t.Context(), f, sources, []Claim{good, tc.second})
		if !errors.Is(err, down) || kept != nil || removed != nil {
			t.Errorf("%s: got %v, %v, %v", name, kept, removed, err)
		}
	}
}

func TestPassage(t *testing.T) {
	f := &fake{verdicts: []Verdict{yes}}
	// The model must see the "not", and the source's own words, not its copy.
	text := "Sales did not\n“grow” this year."
	if _, _, err := Check(t.Context(), f, map[string]string{"a": text}, []Claim{claim("Sales grew", "a", `"grow" this`)}); err != nil {
		t.Fatal(err)
	}
	want := []Passage{{"a", "Sales did not\n", "“grow” this", " year."}}
	if !reflect.DeepEqual(f.passages[0], want) {
		t.Errorf("got %q, want %q", f.passages[0], want)
	}

	// Long texts are cut, but never through a character. The shifts try every cut.
	for shift := range 3 {
		pad := strings.Repeat("€", around)
		text := pad + strings.Repeat("a", shift) + " fell " + strings.Repeat("b", shift) + pad
		start := strings.Index(text, "fell")
		p := passage("a", text, start, start+4)
		if p.Quote != "fell" || !strings.HasSuffix(text[:start], p.Before) || !strings.HasPrefix(text[start+4:], p.After) {
			t.Errorf("shift %d: got %q", shift, p)
		}
		for _, s := range []string{p.Before, p.After} {
			if !utf8.ValidString(s) || len(s) > around || len(s) < around-3 {
				t.Errorf("shift %d: %d bytes, valid %v", shift, len(s), utf8.ValidString(s))
			}
		}
	}
}
