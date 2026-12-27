package agent

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/core/claims"
)

var errDown = errors.New("down")

// fake is a model with scripted choices and claims. It says yes to every claim
// whose quotes are real, and never manages to fix one.
type fake struct {
	choices []Choice
	drafts  []claims.Claim
	failAt  string // the call that fails

	calls []string
	left  []int
	past  []Lookup // what Draft was shown
}

func (f *fake) call(name string) error {
	f.calls = append(f.calls, name)
	if name == f.failAt {
		return errDown
	}
	return nil
}

func (f *fake) Next(_ context.Context, _ string, _ []Tool, past []Lookup, left int) (Choice, error) {
	f.left = append(f.left, left)
	if err := f.call("next"); err != nil {
		return Choice{}, err
	}
	if len(past) >= len(f.choices) {
		return Choice{Done: true}, nil
	}
	return f.choices[len(past)], nil
}

func (f *fake) Draft(_ context.Context, _ string, past []Lookup) ([]claims.Claim, error) {
	f.past = past
	return f.drafts, f.call("draft")
}

func (f *fake) Supports(context.Context, string, []claims.Passage) (claims.Verdict, error) {
	return claims.Verdict{Supported: true}, f.call("supports")
}

func (f *fake) Fix(_ context.Context, past []Lookup, c claims.Claim, _ string) (claims.Claim, error) {
	if len(past) == 0 {
		return c, errors.New("fixing without seeing the sources")
	}
	return c, f.call("fix")
}

// texts are the sources the "read" tool can find.
var texts = map[string]string{
	"8-K":  "The chief executive resigned.",
	"10-Q": "Costs rose 5%.",
	"long": strings.Repeat("€", maxShown),
}

func tools(f *fake) []Tool {
	return []Tool{{Name: "read", Use: func(_ context.Context, id string) (Result, error) {
		if err := f.call("read " + id); err != nil {
			return Result{}, err
		}
		text, ok := texts[id]
		if !ok {
			return Result{Shown: "no such filing"}, nil
		}
		return Result{Shown: text, Sources: []Source{{id, text}}}, nil
	}}}
}

func read(id string) Choice { return Choice{Tool: "read", Input: id} }

func claim(text, source, quote string) claims.Claim {
	return claims.Claim{Text: text, Quotes: []claims.Quote{{Source: source, Text: quote}}}
}

func TestRun(t *testing.T) {
	f := &fake{
		choices: []Choice{read("10-K"), {Tool: "guess"}, read("8-K"), read("8-K")},
		drafts: []claims.Claim{
			claim("The boss left", "8-K", "chief executive resigned"),
			claim("Costs rose", "10-Q", "Costs rose 5%."), // real, but never looked up
		},
	}
	got, err := Run(t.Context(), f, tools(f), "Why did DEMO fall?")
	if err != nil {
		t.Fatal(err)
	}
	if want := []claims.Kept{{Text: "The boss left", Evidence: []claims.Evidence{{Source: "8-K", Start: 4, End: 28}}}}; !reflect.DeepEqual(got.Kept, want) {
		t.Errorf("kept %+v, want %+v", got.Kept, want)
	}
	if len(got.Removed) != 1 || got.Removed[0].Claim.Text != "Costs rose" {
		t.Errorf("removed %+v", got.Removed)
	}
	wantPast := []Lookup{
		{"read", "10-K", "no such filing"},
		{"guess", "", `There is no tool called "guess".`},
		{"read", "8-K", texts["8-K"]},
		{"read", "8-K", texts["8-K"]},
	}
	if !reflect.DeepEqual(f.past, wantPast) {
		t.Errorf("lookups %+v, want %+v", f.past, wantPast)
	}
	wantCalls := "next, read 10-K, next, next, read 8-K, next, read 8-K, next, draft, supports, fix"
	if calls := strings.Join(f.calls, ", "); calls != wantCalls {
		t.Errorf("calls %s, want %s", calls, wantCalls)
	}
}

func TestLookupsAreLimited(t *testing.T) {
	f := &fake{}
	for range maxLookups + 5 {
		f.choices = append(f.choices, read("8-K"))
	}
	if _, err := Run(t.Context(), f, tools(f), "?"); err != nil {
		t.Fatal(err)
	}
	if want := []int{8, 7, 6, 5, 4, 3, 2, 1}; !reflect.DeepEqual(f.left, want) {
		t.Errorf("left %v, want %v", f.left, want)
	}
	if len(f.past) != 8 {
		t.Errorf("%d lookups, want 8", len(f.past))
	}
}

func TestClaimsAreLimited(t *testing.T) {
	f := &fake{choices: []Choice{read("8-K")}}
	for i := range maxClaims + 2 {
		f.drafts = append(f.drafts, claim(fmt.Sprint(i), "8-K", "resigned"))
	}
	got, err := Run(t.Context(), f, tools(f), "?")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Kept) != 10 || got.Kept[9].Text != "9" {
		t.Errorf("kept %+v", got.Kept)
	}
	if len(got.Removed) != 2 || got.Removed[0].Claim.Text != "10" || !strings.Contains(got.Removed[1].Problem, "too many") {
		t.Errorf("removed %+v", got.Removed)
	}
}

func TestNoSourcesMeansNoClaims(t *testing.T) {
	f := &fake{choices: []Choice{read("10-K")}, drafts: []claims.Claim{claim("Made up", "8-K", "resigned")}}
	got, err := Run(t.Context(), f, tools(f), "?")
	if err != nil || !reflect.DeepEqual(got, Answer{}) {
		t.Errorf("got %+v, %v", got, err)
	}
	if calls := strings.Join(f.calls, ", "); calls != "next, read 10-K, next" {
		t.Errorf("calls %s", calls)
	}
}

func TestLongResultsAreCut(t *testing.T) {
	// The quote runs past the cut, but it is checked against the whole text.
	f := &fake{choices: []Choice{read("long")}, drafts: []claims.Claim{claim("Long", "long", texts["long"])}}
	got, err := Run(t.Context(), f, tools(f), "?")
	if err != nil || len(got.Kept) != 1 {
		t.Errorf("kept %d claims, %v", len(got.Kept), err)
	}
	shown, ok := strings.CutSuffix(f.past[0].Shown, "\n[The rest was cut off.]")
	if !ok || !utf8.ValidString(shown) || len(shown) > maxShown || len(shown) < maxShown-3 {
		t.Errorf("shown %d bytes, says it was cut: %v", len(shown), ok)
	}
	if s := strings.Repeat("a", maxShown); shorten(s) != s {
		t.Error("cut a text that fits")
	}
}

func TestAFailedCallEndsTheRun(t *testing.T) {
	for _, call := range []string{"next", "read 8-K", "draft", "supports", "fix"} {
		f := &fake{failAt: call, choices: []Choice{read("8-K")}, drafts: []claims.Claim{
			claim("Good", "8-K", "resigned"), claim("Bad", "8-K", "was fired"),
		}}
		got, err := Run(t.Context(), f, tools(f), "?")
		if !errors.Is(err, errDown) || !reflect.DeepEqual(got, Answer{}) {
			t.Errorf("%s: got %+v, %v", call, got, err)
		}
		if last := f.calls[len(f.calls)-1]; last != call {
			t.Errorf("%s failed, but %s was called after it", call, last)
		}
	}
}

func TestASourceCannotChange(t *testing.T) {
	f := &fake{choices: []Choice{read("a"), read("b")}}
	tool := Tool{Name: "read", Use: func(_ context.Context, text string) (Result, error) {
		return Result{Sources: []Source{{"same ID", text}}}, nil
	}}
	if _, err := Run(t.Context(), f, []Tool{tool}, "?"); err == nil || !strings.Contains(err.Error(), "two different texts") {
		t.Errorf("got %v", err)
	}
}
