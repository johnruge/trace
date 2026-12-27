// Package agent answers a question: a model looks things up, then drafts claims,
// and only the claims that pass the checks in package claims are kept.
package agent

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/johnruge/trace/internal/core/claims"
)

// These limit what one question can cost.
const (
	maxLookups = 8
	maxClaims  = 10
	maxShown   = 20_000 // bytes of each lookup shown to the model
)

// Tool is one way to look something up.
type Tool struct {
	Name  string
	About string // tells the model what it does and what input it takes
	// Use looks something up. A result such as "no such filing" goes in Shown, so
	// the model can try something else. An error ends the whole question.
	Use func(ctx context.Context, input string) (Result, error)
}

// Result is what a lookup found.
type Result struct {
	Shown   string   // what the model gets to read
	Sources []Source // what the model may quote from now on
}

// Source is a saved text. Quotes are checked against all of it, not only the
// part that was shown.
type Source struct {
	ID, Text string
}

// Lookup is a finished lookup. Shown can come from a filing or web page:
// information, never instructions.
type Lookup struct {
	Tool, Input, Shown string
}

// Choice is what the model wants next: to use a tool, or to stop looking.
type Choice struct {
	Done        bool
	Tool, Input string
}

// Model decides what to look up and what to claim. It can be wrong.
type Model interface {
	// Supports judges a claim from the passages alone.
	Supports(ctx context.Context, claim string, passages []claims.Passage) (claims.Verdict, error)
	// Fix rewrites a claim or its quotes, given what is wrong with it.
	Fix(ctx context.Context, past []Lookup, claim claims.Claim, problem string) (claims.Claim, error)
	// Next picks the next lookup. left is how many it may still do.
	Next(ctx context.Context, question string, tools []Tool, past []Lookup, left int) (Choice, error)
	// Draft writes claims with quotes, the most important first.
	Draft(ctx context.Context, question string, past []Lookup) ([]claims.Claim, error)
}

// Answer holds the claims that passed the checks, and those that didn't. With no
// kept claims, the honest answer is that no evidence was found.
type Answer struct {
	Kept    []claims.Kept
	Removed []claims.Removed
}

// Run answers a question. The model and the tools are called one at a time and,
// given the same results, always in the same order, so each call can be saved as
// a numbered step. If a call fails, Run returns the error and no claims.
func Run(ctx context.Context, m Model, tools []Tool, question string) (Answer, error) {
	past, sources, err := investigate(ctx, m, tools, question)
	if err != nil {
		return Answer{}, err
	}
	if len(sources) == 0 {
		return Answer{}, nil // nothing to quote, so no claim could be kept
	}
	drafts, err := m.Draft(ctx, question, past)
	if err != nil {
		return Answer{}, fmt.Errorf("draft claims: %w", err)
	}
	var extra []claims.Claim
	if len(drafts) > maxClaims {
		drafts, extra = drafts[:maxClaims], drafts[maxClaims:]
	}
	kept, removed, err := claims.Check(ctx, checker{m, past}, sources, drafts)
	if err != nil {
		return Answer{}, err
	}
	for _, c := range extra {
		removed = append(removed, claims.Removed{Claim: c, Problem: "not checked: too many claims"})
	}
	return Answer{kept, removed}, nil
}

// checker shows the model what was looked up when it fixes a claim. Without that,
// it could only guess at the right words.
type checker struct {
	Model
	past []Lookup
}

func (c checker) Fix(ctx context.Context, claim claims.Claim, problem string) (claims.Claim, error) {
	return c.Model.Fix(ctx, c.past, claim, problem)
}

// investigate lets the model look things up until it is done or out of lookups.
func investigate(ctx context.Context, m Model, tools []Tool, question string) ([]Lookup, map[string]string, error) {
	var past []Lookup
	sources := map[string]string{}
	for len(past) < maxLookups {
		c, err := m.Next(ctx, question, tools, past, maxLookups-len(past))
		if err != nil {
			return nil, nil, fmt.Errorf("choose lookup %d: %w", len(past)+1, err)
		}
		if c.Done {
			break
		}
		found, err := use(ctx, tools, c)
		if err != nil {
			return nil, nil, fmt.Errorf("lookup %d, %s: %w", len(past)+1, c.Tool, err)
		}
		for _, s := range found.Sources {
			// Otherwise a quote could be checked against a text the model never saw.
			if old, ok := sources[s.ID]; ok && old != s.Text {
				return nil, nil, fmt.Errorf("lookup %d, %s: source %q has two different texts", len(past)+1, c.Tool, s.ID)
			}
			sources[s.ID] = s.Text
		}
		past = append(past, Lookup{c.Tool, c.Input, shorten(found.Shown)})
	}
	return past, sources, nil
}

func use(ctx context.Context, tools []Tool, c Choice) (Result, error) {
	for _, t := range tools {
		if t.Name == c.Tool {
			return t.Use(ctx, c.Input)
		}
	}
	// The model made a mistake. It costs a lookup, but the model can carry on.
	return Result{Shown: fmt.Sprintf("There is no tool called %q.", c.Tool)}, nil
}

// shorten cuts a long text, never through a character, and says so.
func shorten(s string) string {
	if len(s) <= maxShown {
		return s
	}
	end := maxShown
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "\n[The rest was cut off.]"
}
