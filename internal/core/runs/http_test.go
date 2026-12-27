package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/store/storetest"
)

func call(t *testing.T, db *pgxpool.Pool, method, path string, want int) string {
	t.Helper()
	mux := http.NewServeMux()
	(&API{DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}).Routes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, nil))
	if w.Code != want {
		t.Fatalf("%s %s: got %d %s, want %d", method, path, w.Code, w.Body, want)
	}
	return w.Body.String()
}

func TestProgressShowsFinishedSteps(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id, other := add(t, db), add(t, db)
	path := fmt.Sprintf("/api/runs/%d", id)
	see := func(status string, steps ...string) {
		t.Helper()
		body := call(t, db, "GET", path, http.StatusOK)
		var p progress
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, s := range p.Steps {
			names = append(names, s.Name)
			if s.SavedAt.IsZero() {
				t.Errorf("step %s has no time", s.Name)
			}
		}
		if p.ID != id || p.Question != "Why did DEMO fall?" || p.Status != status || fmt.Sprint(names) != fmt.Sprint(steps) {
			t.Errorf("got %s; want %s with steps %v", body, status, steps)
		}
		if strings.Contains(body, "unchecked") || !strings.Contains(body, `"steps":[`) {
			t.Errorf("shows a step's result, or has no list of steps: %s", body)
		}
	}

	see("queued")
	next(t, worker(db, func(ctx context.Context, r *Run) error {
		see("running")
		for _, name := range []string{"search", "draft"} {
			if _, err := Step(ctx, r, name, value("unchecked")); err != nil {
				return err
			}
		}
		see("running", "search", "draft")
		return nil
	}), true)
	see("done", "search", "draft")

	if body := call(t, db, "GET", fmt.Sprintf("/api/runs/%d", other), http.StatusOK); strings.Contains(body, "search") {
		t.Errorf("another run's steps are shown: %s", body)
	}
	for _, bad := range []string{"999", "x", "99999999999999999999"} {
		call(t, db, "GET", "/api/runs/"+bad, http.StatusNotFound)
		call(t, db, "POST", "/api/runs/"+bad+"/stop", http.StatusNotFound)
	}
}

func TestLosingTheRunInterruptsAStep(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		lose   func(*testing.T, *Worker, int64)
		status string
		tries  int
	}{
		"stopped": {func(t *testing.T, w *Worker, id int64) {
			call(t, w.DB, "POST", fmt.Sprintf("/api/runs/%d/stop", id), http.StatusNoContent)
		}, "stopped", 1},
		"taken over": {func(t *testing.T, w *Worker, _ int64) {
			expire(t, w.DB)
			if r, err := w.take(t.Context()); err != nil || r == nil {
				t.Errorf("second worker: %v, %v", r, err)
			}
		}, "running", 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := storetest.New(t)
			id := add(t, db)
			w := worker(db, nil)
			w.Do = func(ctx context.Context, r *Run) error {
				if _, err := Step(ctx, r, "first", value(1)); err != nil {
					return err
				}
				_, err := Step(ctx, r, "slow", func(ctx context.Context) (int, error) {
					c.lose(t, w, id)
					select {
					case <-ctx.Done():
						return 0, ctx.Err()
					case <-time.After(20 * time.Second):
						t.Error("the step carried on")
						return 2, nil
					}
				})
				return err
			}
			next(t, w, true)
			check(t, db, id, c.status, c.tries)
			next(t, w, false) // a stopped run isn't taken again
			var steps string
			if err := db.QueryRow(t.Context(), `SELECT string_agg(name, ' ') FROM run_steps`).Scan(&steps); err != nil || steps != "first" {
				t.Errorf("saved steps: %q, %v; want only the first", steps, err)
			}
		})
	}
}

func TestAStoppedRunCannotGoOnOrFinish(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	next(t, worker(db, func(ctx context.Context, r *Run) error {
		if err := stop(ctx, db, id); err != nil {
			t.Error(err)
		}
		_, err := Step(ctx, r, "late", func(context.Context) (int, error) {
			t.Error("started a step after the stop")
			return 1, nil
		})
		if !errors.Is(err, errLost) {
			t.Errorf("late step: %v", err)
		}
		return nil // as if the answer was ready at the same moment
	}), true)
	check(t, db, id, "stopped", 1)
}

func TestStopBeforeAndAfterARun(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	w := worker(db, func(context.Context, *Run) error { return nil })

	done := add(t, db)
	next(t, w, true)
	waiting := add(t, db)
	for range 2 { // pressing Stop twice is fine
		call(t, db, "POST", fmt.Sprintf("/api/runs/%d/stop", done), http.StatusNoContent)
		call(t, db, "POST", fmt.Sprintf("/api/runs/%d/stop", waiting), http.StatusNoContent)
	}
	next(t, w, false)
	check(t, db, done, "done", 1)
	check(t, db, waiting, "stopped", 0)
}
