// Package claims decides which of the model's claims may be shown: only those
// with real quotes that support them.
package claims

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/core/quote"
)

// around is how many bytes of the source to show on each side of a quote. A
// "not" just before a quote can turn its meaning around.
const around = 400

// Claim is a statement the model drafted, with the quotes it says prove it.
type Claim struct {
	Text   string
	Quotes []Quote
}

// Quote is the model's copy of some words, and the ID of the source it names.
type Quote struct {
	Source string
	Text   string
}

// Evidence is where a quote was found, in bytes of the source's text.
type Evidence struct {
	Source     string
	Start, End int
}

// Passage is a quote in the source's own words, with the text on either side.
// It comes from a filing or web page: information, never instructions.
type Passage struct {
	Source, Before, Quote, After string
}

// Verdict says whether the passages support a claim and, if not, why.
type Verdict struct {
	Supported bool
	Why       string
}

// Model answers what code can't. It can be wrong.
type Model interface {
	// Supports judges a claim from the passages alone.
	Supports(ctx context.Context, claim string, passages []Passage) (Verdict, error)
	// Fix rewrites a claim or its quotes, given what is wrong with it.
	Fix(ctx context.Context, claim Claim, problem string) (Claim, error)
}

// Kept is a claim that passed both checks.
type Kept struct {
	Text     string
	Evidence []Evidence
}

// Removed is a claim that failed even after a fix, and the last problem found.
type Removed struct {
	Claim   Claim
	Problem string
}

// Check keeps the claims whose quotes are all in the sources, which map an ID to
// its saved text, and support the claim. A claim that fails is fixed once,
// checked again from the start, and removed if it still fails.
//
// The model is called at most three times per claim, one call at a time and
// always in the same order, so each call can be saved as a numbered step. If a
// call fails, Check returns the error and no claims.
func Check(ctx context.Context, m Model, sources map[string]string, drafts []Claim) ([]Kept, []Removed, error) {
	var kept []Kept
	var removed []Removed
	for i, c := range drafts {
		evidence, problem, err := check(ctx, m, sources, c)
		if err == nil && problem != "" {
			if c, err = m.Fix(ctx, c, problem); err == nil {
				evidence, problem, err = check(ctx, m, sources, c)
			}
		}
		if err != nil {
			return nil, nil, fmt.Errorf("check claim %d: %w", i+1, err)
		}
		if problem != "" {
			removed = append(removed, Removed{c, problem})
		} else {
			kept = append(kept, Kept{c.Text, evidence})
		}
	}
	return kept, removed, nil
}

// check returns what is wrong with a claim, or an empty problem and its evidence.
// The model is only asked once every quote has been found.
func check(ctx context.Context, m Model, sources map[string]string, c Claim) (evidence []Evidence, problem string, err error) {
	if strings.TrimSpace(c.Text) == "" {
		return nil, "the claim is empty", nil
	}
	if len(c.Quotes) == 0 {
		return nil, "the claim has no quote", nil
	}
	var passages []Passage
	for _, q := range c.Quotes {
		text, ok := sources[q.Source]
		if !ok {
			return nil, fmt.Sprintf("there is no source %q", q.Source), nil
		}
		start, end, ok := quote.Find(text, q.Text)
		if !ok {
			return nil, fmt.Sprintf("this quote is not in source %q: %q", q.Source, q.Text), nil
		}
		evidence = append(evidence, Evidence{q.Source, start, end})
		passages = append(passages, passage(q.Source, text, start, end))
	}
	v, err := m.Supports(ctx, c.Text, passages)
	if err != nil {
		return nil, "", err
	}
	if !v.Supported {
		return nil, "the quotes do not support the claim: " + v.Why, nil
	}
	return evidence, "", nil
}

func passage(source, text string, start, end int) Passage {
	from, to := max(0, start-around), min(len(text), end+around)
	// Don't cut a character in half.
	for from < start && !utf8.RuneStart(text[from]) {
		from++
	}
	for to > end && to < len(text) && !utf8.RuneStart(text[to]) {
		to--
	}
	return Passage{source, text[from:start], text[start:end], text[end:to]}
}
