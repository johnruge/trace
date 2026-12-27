// Package answers joins the agent to the job queue: it works on a run, saving
// each model call and lookup as a step, and saves the answer.
package answers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/core/claims"
	"github.com/johnruge/trace/internal/core/runs"
)

// maxEarlier is how many questions back a follow-up can see.
const maxEarlier = 3

// Document is a saved source. Its text must never change, because a run that
// carries on after a crash loads it again.
type Document struct {
	Title, URL, Text string
}

type Answerer struct {
	DB *pgxpool.Pool
	// Model returns the model to use for a run.
	Model func(*runs.Run) agent.Model
	Tools []agent.Tool
	// Load returns a source that one of the tools named.
	Load func(ctx context.Context, id string) (Document, error)
	// Prepare works out what is asked about and gets what the tools need, such as
	// a company's newest filings. The newest question comes first.
	Prepare func(ctx context.Context, questions []string) (Subject, error)
}

// Subject is what a question is about.
type Subject struct {
	Title   string // for the page
	Note    string // for the model
	Warning string // for the page, if something is missing
}

// Answer is what a run found, as the page receives it.
type Answer struct {
	About   string    `json:"about"`
	Warning string    `json:"warning,omitempty"`
	Claims  []Claim   `json:"claims"`
	Removed []Removed `json:"removed"`
}

type Claim struct {
	Text   string  `json:"text"`
	Quotes []Quote `json:"quotes"`
}

// Quote is the source's own words. Start and End are bytes in its saved text.
type Quote struct {
	Source string `json:"source"`
	Title  string `json:"title"`
	URL    string `json:"url"`
	Text   string `json:"text"`
	Start  int    `json:"start"`
	End    int    `json:"end"`
}

type Removed struct {
	Text    string `json:"text"`
	Problem string `json:"problem"`
}

// Do answers one run. It is a runs.Worker's Do.
func (a *Answerer) Do(ctx context.Context, r *runs.Run) error {
	earlier, err := a.earlier(ctx, r.Follows)
	if err != nil {
		return err
	}
	questions := []string{r.Question}
	if r.About != nil {
		questions = append(questions, *r.About)
	}
	for _, e := range earlier {
		questions = append(questions, e.question)
	}
	about, err := runs.Step(ctx, r, "Get the newest filings", func(ctx context.Context) (Subject, error) {
		return a.Prepare(ctx, questions)
	})
	if err != nil {
		return err
	}
	found, err := agent.Run(ctx, &stepped{r, a.Model(r), map[string]int{}}, a.tools(r), ask(r, about.Note, earlier))
	if err != nil {
		return err
	}
	answer, err := a.finish(ctx, found)
	if err != nil {
		return err
	}
	answer.About, answer.Warning = about.Title, about.Warning
	_, err = runs.Step(ctx, r, "Save the answer", func(ctx context.Context) (bool, error) {
		body, err := json.Marshal(answer)
		if err != nil {
			return false, err
		}
		// If a crash came just after this, the same answer is already there.
		_, err = a.DB.Exec(ctx, `INSERT INTO answers (run_id, body) VALUES ($1, $2) ON CONFLICT DO NOTHING`, r.ID, body)
		return err == nil, err
	})
	return err
}

// finish adds the source's own words and where they came from.
func (a *Answerer) finish(ctx context.Context, found agent.Answer) (Answer, error) {
	out := Answer{Claims: []Claim{}, Removed: []Removed{}}
	docs := map[string]Document{}
	for _, k := range found.Kept {
		c := Claim{Text: k.Text}
		for _, e := range k.Evidence {
			d, ok := docs[e.Source]
			if !ok {
				var err error
				if d, err = a.Load(ctx, e.Source); err != nil {
					return Answer{}, fmt.Errorf("load source %s: %w", e.Source, err)
				}
				docs[e.Source] = d
			}
			c.Quotes = append(c.Quotes, Quote{e.Source, d.Title, d.URL, d.Text[e.Start:e.End], e.Start, e.End})
		}
		out.Claims = append(out.Claims, c)
	}
	for _, r := range found.Removed {
		out.Removed = append(out.Removed, Removed{r.Claim.Text, r.Problem})
	}
	return out, nil
}

type exchange struct {
	question string
	answer   Answer
}

// earlier loads what a follow-up refers to, newest first. It doesn't change
// once a run has started, so it needn't be a step.
func (a *Answerer) earlier(ctx context.Context, id *int64) ([]exchange, error) {
	var out []exchange
	for id != nil && len(out) < maxEarlier {
		var e exchange
		var body []byte
		err := a.DB.QueryRow(ctx, `SELECT r.question, r.follows, a.body FROM runs r
			JOIN answers a ON a.run_id = r.id WHERE r.id = $1`, *id).Scan(&e.question, &id, &body)
		if errors.Is(err, pgx.ErrNoRows) {
			break
		}
		if err == nil {
			err = json.Unmarshal(body, &e.answer)
		}
		if err != nil {
			return nil, fmt.Errorf("load earlier question: %w", err)
		}
		out = append(out, e)
	}
	return out, nil
}

// ask puts the question in context. The date is when it was asked, not now, so
// it stays the same if the run is repeated.
func ask(r *runs.Run, note string, earlier []exchange) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Asked on %s.\n", r.Asked.UTC().Format(time.DateOnly))
	if note != "" {
		b.WriteString(note + "\n")
	}
	for i := len(earlier) - 1; i >= 0; i-- {
		fmt.Fprintf(&b, "Earlier question: %s\n", earlier[i].question)
		for _, c := range earlier[i].answer.Claims {
			fmt.Fprintf(&b, "Earlier finding: %s\n", c.Text)
		}
	}
	fmt.Fprintf(&b, "Question: %s", r.Question)
	return b.String()
}

// stepped saves each model call. The agent makes its calls in a fixed order, so
// counting them gives each the same name when a run is repeated.
type stepped struct {
	r     *runs.Run
	model agent.Model
	count map[string]int
}

func (s *stepped) name(kind string) string {
	s.count[kind]++
	return fmt.Sprintf("%s (%d)", kind, s.count[kind])
}

func (s *stepped) Next(ctx context.Context, question string, tools []agent.Tool, past []agent.Lookup, left int) (agent.Choice, error) {
	return runs.Step(ctx, s.r, s.name("Decide what to look up"), func(ctx context.Context) (agent.Choice, error) {
		return s.model.Next(ctx, question, tools, past, left)
	})
}

func (s *stepped) Draft(ctx context.Context, question string, past []agent.Lookup) ([]claims.Claim, error) {
	return runs.Step(ctx, s.r, "Draft the claims", func(ctx context.Context) ([]claims.Claim, error) {
		return s.model.Draft(ctx, question, past)
	})
}

func (s *stepped) Supports(ctx context.Context, claim string, passages []claims.Passage) (claims.Verdict, error) {
	return runs.Step(ctx, s.r, s.name("Check that quotes support a claim"), func(ctx context.Context) (claims.Verdict, error) {
		return s.model.Supports(ctx, claim, passages)
	})
}

func (s *stepped) Fix(ctx context.Context, past []agent.Lookup, claim claims.Claim, problem string) (claims.Claim, error) {
	return runs.Step(ctx, s.r, s.name("Fix a claim"), func(ctx context.Context) (claims.Claim, error) {
		return s.model.Fix(ctx, past, claim, problem)
	})
}

// lookup is what is saved: which sources were found, not their text, which can be
// hundreds of pages and is already saved.
type lookup struct {
	Shown   string
	Sources []string
}

func (a *Answerer) tools(r *runs.Run) []agent.Tool {
	out := make([]agent.Tool, len(a.Tools))
	n := 0
	for i, t := range a.Tools {
		out[i] = agent.Tool{Name: t.Name, About: t.About, Use: func(ctx context.Context, input string) (agent.Result, error) {
			n++
			name := fmt.Sprintf("Look up (%d): %s", n, brief(t.Name+" "+input))
			saved, err := runs.Step(ctx, r, name, func(ctx context.Context) (lookup, error) {
				res, err := t.Use(ctx, input)
				l := lookup{Shown: res.Shown}
				for _, s := range res.Sources {
					l.Sources = append(l.Sources, s.ID)
				}
				return l, err
			})
			if err != nil {
				return agent.Result{}, err
			}
			res := agent.Result{Shown: saved.Shown}
			for _, id := range saved.Sources {
				d, err := a.Load(ctx, id)
				if err != nil {
					return agent.Result{}, fmt.Errorf("load source %s: %w", id, err)
				}
				res.Sources = append(res.Sources, agent.Source{ID: id, Text: d.Text})
			}
			return res, nil
		}}
	}
	return out
}

// brief keeps a step's name to one short line. The model wrote part of it.
func brief(s string) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "")), " ")
	if r := []rune(s); len(r) > 100 {
		return string(r[:100]) + "…"
	}
	return s
}
