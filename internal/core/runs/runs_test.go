package runs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/store/storetest"
)

func worker(db *pgxpool.Pool, do func(context.Context, *Run) error) *Worker {
	return &Worker{DB: db, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Do: do}
}

func add(t *testing.T, db *pgxpool.Pool) int64 {
	t.Helper()
	id, err := Add(t.Context(), db, "Why did DEMO fall?", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func next(t *testing.T, w *Worker, want bool) {
	t.Helper()
	if found, err := w.next(t.Context()); err != nil || found != want {
		t.Fatalf("found a run: %v, %v; want %v", found, err, want)
	}
}

func check(t *testing.T, db *pgxpool.Pool, id int64, status string, tries int) {
	t.Helper()
	var gotStatus string
	var gotTries int
	var finished bool
	err := db.QueryRow(context.Background(), `SELECT status, tries, finished_at IS NOT NULL FROM runs WHERE id = $1`, id).
		Scan(&gotStatus, &gotTries, &finished)
	if err != nil || gotStatus != status || gotTries != tries || finished != (status == "done" || status == "failed" || status == "stopped") {
		t.Errorf("run is %s after %d tries, finished %v, %v; want %s after %d", gotStatus, gotTries, finished, err, status, tries)
	}
}

// crash takes a run and drops it, as if the program had been killed, then lets
// its lease run out.
func crash(t *testing.T, w *Worker) *Run {
	t.Helper()
	r, err := w.take(t.Context())
	if err != nil || r == nil {
		t.Fatalf("take: %v, %v", r, err)
	}
	expire(t, w.DB)
	return r
}

func expire(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	if _, err := db.Exec(t.Context(), `UPDATE runs SET lease_until = now() - interval '1 second' WHERE status = 'running'`); err != nil {
		t.Fatal(err)
	}
}

func value[T any](v T) func(context.Context) (T, error) {
	return func(context.Context) (T, error) { return v, nil }
}

func TestCarriesOnAfterACrash(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	type found struct {
		Text  string
		Count int64
	}
	want := found{"a \x00 b", 1<<53 + 1} // both are changed or refused by jsonb or a float

	w := worker(db, func(ctx context.Context, r *Run) error {
		if r.ID != id || r.Question != "Why did DEMO fall?" {
			t.Errorf("got run %d, %q", r.ID, r.Question)
		}
		got, err := Step(ctx, r, "find", func(context.Context) (found, error) {
			t.Error("a saved step was done again")
			return found{}, nil
		})
		if err != nil || got != want {
			t.Errorf("saved step: %+v, %v", got, err)
		}
		_, err = Step(ctx, r, "answer", value("because"))
		return err
	})
	r := crash(t, w)
	if _, err := Step(t.Context(), r, "find", value(want)); err != nil {
		t.Fatal(err)
	}
	next(t, w, false) // saving the step renewed the lease, so nobody else gets the run yet
	expire(t, db)
	next(t, w, true)
	check(t, db, id, "done", 2)
	next(t, w, false)
}

func TestAWorkerThatLostItsRunCannotChangeIt(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	w := worker(db, nil)
	old := crash(t, w)
	if r, err := w.take(t.Context()); err != nil || r == nil {
		t.Fatalf("second worker: %v, %v", r, err)
	}
	_, err := Step(t.Context(), old, "late", func(context.Context) (int, error) {
		t.Error("did a step for a run it had lost")
		return 1, nil
	})
	if !errors.Is(err, errLost) {
		t.Errorf("late step: %v", err)
	}
	if err := old.save(t.Context(), "late", []byte("1")); !errors.Is(err, errLost) {
		t.Errorf("late save: %v", err)
	}
	if err := old.end(t.Context(), `UPDATE runs SET status = 'done'`); !errors.Is(err, errLost) {
		t.Errorf("late finish: %v", err)
	}
	check(t, db, id, "running", 2)
	var steps int
	if err := db.QueryRow(t.Context(), `SELECT count(*) FROM run_steps`).Scan(&steps); err != nil || steps != 0 {
		t.Errorf("%d late steps saved, %v", steps, err)
	}
}

func TestEachStepGetsTheFullTime(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	next(t, worker(db, func(ctx context.Context, r *Run) error {
		// A slow step failed, and the agent goes on without it. Its time is nearly up.
		if _, err := db.Exec(ctx, `UPDATE runs SET lease_until = now() + interval '1 second'`); err != nil {
			return err
		}
		_, err := Step(ctx, r, "next", func(ctx context.Context) (int, error) {
			var enough bool
			err := db.QueryRow(ctx, `SELECT lease_until > now() + $1 FROM runs WHERE id = $2`, stepLimit, id).Scan(&enough)
			if err != nil || !enough {
				t.Errorf("the run can be given away before the step must end: %v", err)
			}
			return 1, nil
		})
		return err
	}), true)
	check(t, db, id, "done", 1)
}

func TestGivesUpOnARunThatKeepsCrashing(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	w := worker(db, func(context.Context, *Run) error { return nil })
	for range maxTries {
		crash(t, w)
	}
	next(t, w, false)
	check(t, db, id, "failed", maxTries)
}

func TestStoppingPutsTheRunBack(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	ctx, stop := context.WithCancel(t.Context())
	w := worker(db, func(ctx context.Context, r *Run) error {
		// The stop arrives while a step is working. Its result is still saved.
		_, err := Step(ctx, r, "first", func(context.Context) (int, error) { stop(); return 1, nil })
		if err != nil {
			t.Errorf("first step: %v", err)
		}
		_, err = Step(ctx, r, "second", func(context.Context) (int, error) { t.Error("started a step after the stop"); return 2, nil })
		return err
	})
	w.Work(ctx) // returns because of the stop
	check(t, db, id, "queued", 0)
	r, err := w.take(t.Context())
	if err != nil || r == nil || string(r.saved["first"]) != "1" {
		t.Errorf("after the stop: %+v, %v", r, err)
	}
}

func TestAnErrorFailsTheRun(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	id := add(t, db)
	next(t, worker(db, func(ctx context.Context, r *Run) error {
		_, err := Step(ctx, r, "broken", func(context.Context) (int, error) { return 0, errors.New("no") })
		return err
	}), true)
	check(t, db, id, "failed", 1)
}

func TestTwoStepsCannotShareAName(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	add(t, db)
	next(t, worker(db, func(ctx context.Context, r *Run) error {
		if _, err := Step(ctx, r, "read", value(1)); err != nil {
			t.Error(err)
		}
		if _, err := Step(ctx, r, "read", value(2)); err == nil {
			t.Error("the second step got the first one's result")
		}
		return nil
	}), true)
}

func TestWorkersShareTheQueue(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	const total = 20 // more than Add lets in at once
	if _, err := db.Exec(t.Context(), `INSERT INTO runs (question) SELECT 'Why?' FROM generate_series(1, $1)`, total); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	var mu sync.Mutex
	seen := map[int64]int{}
	w := worker(db, func(_ context.Context, r *Run) error {
		mu.Lock()
		defer mu.Unlock()
		if seen[r.ID]++; len(seen) == total {
			stop()
		}
		return nil
	})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { w.Work(ctx) })
	}
	wg.Wait()
	if len(seen) != total {
		t.Errorf("%d of %d runs were done", len(seen), total)
	}
	for id, n := range seen {
		if n != 1 {
			t.Errorf("run %d was done %d times", id, n)
		}
	}
}

func TestSavedStepsCannotBeChanged(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	for _, q := range []string{`UPDATE run_steps SET name = 'x'`, `DELETE FROM run_steps`, `DELETE FROM runs`} {
		if _, err := db.Exec(t.Context(), q); err == nil {
			t.Errorf("the app was allowed to run: %s", q)
		}
	}
}

func TestTooManyWaiting(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	for range maxOpen {
		add(t, db)
	}
	if _, err := Add(t.Context(), db, "one more", nil, nil); !errors.Is(err, ErrBusy) {
		t.Errorf("one too many: %v", err)
	}
	next(t, worker(db, func(context.Context, *Run) error { return nil }), true)
	add(t, db)
}

func TestAFailedRunSaysWhy(t *testing.T) {
	t.Parallel()
	db := storetest.New(t)
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&Problem{"The model is down.", errors.New("secret detail")}, "The model is down."},
		{errors.New("secret detail"), "Something went wrong while working on this. Please ask again."},
		{context.DeadlineExceeded, "One of the steps took too long. Please ask again."},
	} {
		id := add(t, db)
		next(t, worker(db, func(ctx context.Context, r *Run) error {
			_, err := Step(ctx, r, "ask", func(context.Context) (int, error) { return 0, tc.err })
			return err
		}), true)
		var got string
		if err := db.QueryRow(t.Context(), `SELECT problem FROM runs WHERE id = $1`, id).Scan(&got); err != nil || got != tc.want {
			t.Errorf("%v: problem %q, %v", tc.err, got, err)
		}
	}
}
