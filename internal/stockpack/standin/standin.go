// Package standin pretends to be a language model, for the demo and for tests.
// It follows a fixed script, so it isn't clever and costs nothing.
package standin

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/core/claims"
)

// Model reads the newest press release and quotes it.
type Model struct {
	Pause time.Duration // before each answer, so there is something to watch
}

var (
	tickers  = regexp.MustCompile(`about .*\(([A-Z0-9-]+)\)\.`)
	releases = regexp.MustCompile(`document (\d+): EX-99`)
	source   = regexp.MustCompile(`^Document (\d+):`)
	// Sentences in an invented press release, and what to claim from each.
	lines = []struct{ find, claim string }{
		{"lowers its full-year forecast", "The company lowered its forecast for the full year."},
		{"Demand was weaker than we planned for", "The chief executive said demand was weaker than planned."},
	}
)

func (m Model) wait(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(m.Pause):
		return nil
	}
}

func (m Model) Next(ctx context.Context, question string, _ []agent.Tool, past []agent.Lookup, _ int) (agent.Choice, error) {
	if err := m.wait(ctx); err != nil {
		return agent.Choice{}, err
	}
	switch len(past) {
	case 0:
		if t := tickers.FindStringSubmatch(question); t != nil {
			return agent.Choice{Tool: "list_filings", Input: t[1]}, nil
		}
	case 1:
		if d := releases.FindStringSubmatch(past[0].Shown); d != nil {
			return agent.Choice{Tool: "search_document", Input: d[1] + " forecast demand"}, nil
		}
	}
	return agent.Choice{Done: true}, nil
}

// Draft also makes a claim with an invented quote, to show that it is removed.
func (m Model) Draft(ctx context.Context, question string, past []agent.Lookup) ([]claims.Claim, error) {
	if err := m.wait(ctx); err != nil {
		return nil, err
	}
	var out []claims.Claim
	add := func(id, text, quote string) {
		out = append(out, claims.Claim{Text: text, Quotes: []claims.Quote{{Source: id, Text: quote}}})
	}
	if strings.Contains(question[strings.LastIndex(question, "Question:")+1:], "lawsuit") {
		return nil, nil // to show an answer without evidence
	}
	for _, l := range past {
		id := source.FindStringSubmatch(l.Shown)
		if id == nil {
			continue
		}
		for _, line := range lines {
			if strings.Contains(l.Shown, line.find) {
				add(id[1], line.claim, line.find)
			}
		}
		add(id[1], "The company is closing its largest factory.", "we will close our largest factory")
	}
	return out, nil
}

func (m Model) Supports(ctx context.Context, _ string, _ []claims.Passage) (claims.Verdict, error) {
	return claims.Verdict{Supported: true}, m.wait(ctx)
}

func (m Model) Fix(ctx context.Context, _ []agent.Lookup, c claims.Claim, _ string) (claims.Claim, error) {
	return c, m.wait(ctx)
}
