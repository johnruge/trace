package answers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/core/claims"
	"github.com/johnruge/trace/internal/core/runs"
	"github.com/johnruge/trace/internal/store/storetest"
)

const text = "“Demand was weaker,” the company said. It lowers its forecast."

// fake counts every call, and can stop the worker during any of them.
type fake struct {
	calls  []string
	stopAt int // stop during this call, counting from 1
	stop   context.CancelFunc
	fail   error // returned by Draft

	questions []string // what Prepare was given
	asked     string   // what the model was asked
	fixing    []agent.Lookup
}

func (f *fake) call(name string) {
	f.calls = append(f.calls, name)
	if len(f.calls) == f.stopAt {
		f.stop()
	}
}

func (f *fake) Next(_ context.Context, question string, _ []agent.Tool, past []agent.Lookup, _ int) (agent.Choice, error) {
	f.asked = question
	f.call(fmt.Sprint("next ", len(past)))
	if len(past) == 2 {
		return agent.Choice{Done: true}, nil
	}
	return agent.Choice{Tool: "read", Input: []string{"7", "nothing\n here"}[len(past)]}, nil
}

func (f *fake) Draft(context.Context, string, []agent.Lookup) ([]claims.Claim, error) {
	f.call("draft")
	quote := func(q string) []claims.Quote { return []claims.Quote{{Source: "7", Text: q}} }
	return []claims.Claim{
		{Text: "Demand fell", Quotes: quote(`"Demand was weaker,"`)},
		{Text: "It raised its forecast", Quotes: quote("raises its forecast")},
	}, f.fail
}

func (f *fake) Supports(_ context.Context, claim string, _ []claims.Passage) (claims.Verdict, error) {
	f.call("supports " + claim)
	return claims.Verdict{Supported: claim == "Demand fell", Why: "it says the opposite"}, nil
}

func (f *fake) Fix(_ context.Context, past []agent.Lookup, c claims.Claim, _ string) (claims.Claim, error) {
	f.call("fix " + c.Text)
	f.fixing = past
	c.Quotes = []claims.Quote{{Source: "7", Text: "lowers its forecast"}}
	return c, nil
}

func (f *fake) answerer(db *pgxpool.Pool) *Answerer {
	return &Answerer{
		DB:    db,
		Model: func(*runs.Run) agent.Model { return f },
		Tools: []agent.Tool{{Name: "read", Use: func(_ context.Context, input string) (agent.Result, error) {
			f.call("read " + input)
			if input != "7" {
				return agent.Result{Shown: "no such document"}, nil
			}
			return agent.Result{Shown: "part of it", Sources: []agent.Source{{ID: "7", Text: text}}}, nil
		}}},
		Load: func(_ context.Context, id string) (Document, error) {
			if id != "7" {
				return Document{}, errors.New("no document " + id)
			}
			return Document{"8-K of DEMO", "https://www.sec.gov/7", text}, nil
		},
		Prepare: func(_ context.Context, questions []string) (Subject, error) {
			f.questions = questions
			f.call("prepare")
			return Subject{"Demo (DEMO)", "The company is DEMO.", "Old."}, nil
		},
	}
}

// work runs a worker until a run ends or the fake stops it.
func work(t *testing.T, db *pgxpool.Pool, f *fake) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.stop = cancel
	a := f.answerer(db)
	(&runs.Worker{DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Do: func(runCtx context.Context, r *runs.Run) error {
		err := a.Do(runCtx, r)
		if err == nil {
			cancel()
		}
		return err
	}}).Work(ctx)
}

func add(t *testing.T, db *pgxpool.Pool, question string, follows *int64) int64 {
	t.Helper()
	id, err := runs.Add(t.Context(), db, question, follows, nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func saved(t *testing.T, db *pgxpool.Pool, id int64) (status string, a Answer) {
	t.Helper()
	var body []byte
	err := db.QueryRow(t.Context(), `SELECT r.status, a.body FROM runs r LEFT JOIN answers a ON a.run_id = r.id WHERE r.id = $1`, id).
		Scan(&status, &body)
	if err == nil && body != nil {
		err = json.Unmarshal(body, &a)
	}
	if err != nil {
		t.Fatal(err)
	}
	return status, a
}

func TestStoppedAtAnyCallItCarriesOn(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	want := Answer{
		About: "Demo (DEMO)", Warning: "Old.",
		Claims:  []Claim{{"Demand fell", []Quote{{"7", "8-K of DEMO", "https://www.sec.gov/7", "“Demand was weaker,”", 0, 24}}}},
		Removed: []Removed{{"It raised its forecast", "the quotes do not support the claim: it says the opposite"}},
	}
	calls := []string{"prepare", "next 0", "read 7", "next 1", "read nothing\n here", "next 2", "draft",
		"supports Demand fell", "fix It raised its forecast", "supports It raised its forecast"}
	for at := range len(calls) + 1 { // 0 never stops
		id := add(t, db, "Why did DEMO fall?", nil)
		f := &fake{stopAt: at}
		work(t, db, f)
		if at > 0 {
			if status, _ := saved(t, db, id); status != "queued" {
				t.Errorf("stopped at %d: run is %s", at, status)
			}
			work(t, db, f)
		}
		status, got := saved(t, db, id)
		if status != "done" || !reflect.DeepEqual(got, want) {
			t.Errorf("stopped at %d: %s, %+v", at, status, got)
		}
		if !reflect.DeepEqual(f.calls, calls) {
			t.Errorf("stopped at %d: calls %q, want %q", at, f.calls, calls)
		}
		if len(f.fixing) != 2 || f.fixing[0].Shown != "part of it" {
			t.Errorf("stopped at %d: a claim was fixed without seeing the lookups: %+v", at, f.fixing)
		}
	}
}

func TestStepsDoNotHoldTheFiling(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	add(t, db, "Why?", nil)
	work(t, db, &fake{})
	rows, err := db.Query(t.Context(), `SELECT name, result::text FROM run_steps ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name, result string
		if err := rows.Scan(&name, &result); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(result, "the company said") {
			t.Errorf("step %s holds the filing's text: %s", name, result)
		}
		names = append(names, name)
	}
	want := []string{"Get the newest filings", "Decide what to look up (1)", "Look up (1): read 7", "Decide what to look up (2)",
		"Look up (2): read nothing here", "Decide what to look up (3)", "Draft the claims", "Check that quotes support a claim (1)",
		"Fix a claim (1)", "Check that quotes support a claim (2)", "Save the answer"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("steps %q, want %q", names, want)
	}
}

func TestAFollowUpSeesTheAnswersBefore(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	var last *int64
	f := &fake{}
	for _, q := range []string{"q1", "q2", "q3", "q4", "q5"} {
		id := add(t, db, q, last)
		last = &id
		f = &fake{}
		work(t, db, f)
	}
	if want := []string{"q5", "q4", "q3", "q2"}; !reflect.DeepEqual(f.questions, want) {
		t.Errorf("prepared with %q, want %q", f.questions, want)
	}
	for _, want := range []string{"Asked on 20", "The company is DEMO.\nEarlier question: q2\nEarlier finding: Demand fell\nEarlier question: q3", "Question: q5"} {
		if !strings.Contains(f.asked, want) {
			t.Errorf("%q is missing from %q", want, f.asked)
		}
	}
	if strings.Contains(f.asked, "raised") {
		t.Errorf("a removed claim was passed on: %q", f.asked)
	}
}

func TestAnswersCannotBeChanged(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db, "Why?", nil)
	work(t, db, &fake{})
	for _, sql := range []string{`UPDATE answers SET body = '{}' WHERE run_id = $1`, `DELETE FROM answers WHERE run_id = $1`} {
		if _, err := db.Exec(t.Context(), sql, id); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v", sql, err)
		}
	}
}

func TestBrief(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		" a\n b\x00\xff ":        "a b",
		strings.Repeat("é", 101): strings.Repeat("é", 100) + "…",
	} {
		if got := brief(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

func TestWhatThePageShowedComesBeforeEarlierQuestions(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	first := add(t, db, "q1", nil)
	work(t, db, &fake{})
	about := "$DEMO"
	if _, err := runs.Add(t.Context(), db, "q2", &first, &about); err != nil {
		t.Fatal(err)
	}
	f := &fake{}
	work(t, db, f)
	if want := []string{"q2", "$DEMO", "q1"}; !reflect.DeepEqual(f.questions, want) {
		t.Errorf("prepared with %q, want %q", f.questions, want)
	}
}
