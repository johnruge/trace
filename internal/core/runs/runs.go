// Package runs keeps a queue of questions in Postgres and works through them,
// saving each step so that a run carries on where it stopped after a crash.
package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// A worker holds a run for this long. Starting or saving a step starts it again.
	// After a crash, this is the longest the run waits for another worker.
	lease = 5 * time.Minute
	// Shorter than the lease, so a slow step ends before the run is given away.
	stepLimit = 4 * time.Minute
	// A run that keeps killing its worker is given up on.
	maxTries = 3
	pollEach = 2 * time.Second
	// For saving after we've been told to stop.
	saveLimit = 5 * time.Second
	// How many runs may be waiting or working at once.
	maxOpen = 5
)

var (
	errLost = errors.New("the run was stopped or another worker has taken it over")
	ErrBusy = errors.New("too many runs are waiting")
)

// Problem is an error with a message for the person who asked. Any other error
// that ends a run is only logged.
type Problem struct {
	Message string
	Err     error
}

func (p *Problem) Error() string { return p.Message + ": " + fmt.Sprint(p.Err) }
func (p *Problem) Unwrap() error { return p.Err }

// Add puts a question in the queue and returns the run's ID. follows is the run
// it is a follow-up to, or nil. about is what the page was showing, or nil.
func Add(ctx context.Context, db *pgxpool.Pool, question string, follows *int64, about *string) (int64, error) {
	var id int64
	err := db.QueryRow(ctx, `INSERT INTO runs (question, follows, about) SELECT $1, $2, $4
		WHERE (SELECT count(*) FROM runs WHERE status IN ('queued', 'running')) < $3
		RETURNING id`, question, follows, maxOpen, about).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrBusy
	}
	if err != nil {
		return 0, fmt.Errorf("add run: %w", err)
	}
	return id, nil
}

// Run is a question a worker is working on. Use it from one goroutine only.
type Run struct {
	ID       int64
	Question string
	Asked    time.Time
	Follows  *int64  // the run this one follows up, if any
	About    *string // what the page was showing, if anything

	db    *pgxpool.Pool
	tries int
	saved map[string][]byte // steps finished before a crash or restart
	used  map[string]bool
}

// Step does one piece of work and saves what it returned. If the step was saved
// before a crash or restart, it returns that instead of doing the work again.
//
// Each step in a run needs its own name, and the same work must get the same
// name when the run is repeated. A crash just before saving means the work is
// done twice, so it must be safe to repeat.
func Step[T any](ctx context.Context, r *Run, name string, do func(context.Context) (T, error)) (T, error) {
	var out, none T
	if r.used[name] {
		return none, fmt.Errorf("two steps are called %q", name)
	}
	r.used[name] = true

	result, ok := r.saved[name]
	if !ok {
		// Time may have gone on a step that failed. This also stops a worker that
		// lost the run from paying for work it can't save.
		if err := r.hold(ctx, r.db); err != nil {
			return none, fmt.Errorf("start step %s: %w", name, err)
		}
		limited, cancel := context.WithTimeout(ctx, stepLimit)
		defer cancel()
		fresh, err := do(limited)
		if err != nil {
			return none, fmt.Errorf("step %s: %w", name, err)
		}
		if result, err = json.Marshal(fresh); err != nil {
			return none, fmt.Errorf("step %s: %w", name, err)
		}
		if err := r.save(ctx, name, result); err != nil {
			return none, fmt.Errorf("save step %s: %w", name, err)
		}
	}
	// Fresh results are read back too, so a repeated run sees exactly the same.
	if err := json.Unmarshal(result, &out); err != nil {
		return none, fmt.Errorf("read step %s: %w", name, err)
	}
	return out, nil
}

// hold starts the lease again, unless the run was stopped or another worker has it.
func (r *Run) hold(ctx context.Context, db interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) error {
	tag, err := db.Exec(ctx, `UPDATE runs SET lease_until = now() + $3
		WHERE id = $1 AND tries = $2 AND status = 'running'`, r.ID, r.tries, lease)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errLost
	}
	return nil
}

func (r *Run) save(ctx context.Context, name string, result []byte) error {
	// The work is done and may have cost money, so save it even when stopping.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveLimit)
	defer cancel()
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if err := r.hold(ctx, tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO run_steps (run_id, name, result) VALUES ($1, $2, $3)`, r.ID, name, result)
		return err
	})
}

// Worker does one run at a time. Several can share a database.
type Worker struct {
	DB  *pgxpool.Pool
	Log *slog.Logger
	// Do answers the question, with everything slow or costly inside a Step.
	// Returning an error ends the run as failed.
	Do func(context.Context, *Run) error
}

// Work takes runs from the queue until ctx is cancelled.
func (w *Worker) Work(ctx context.Context) {
	for ctx.Err() == nil {
		found, err := w.next(ctx)
		if err != nil && ctx.Err() == nil {
			w.Log.Error("run queue", "err", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(pollEach):
		}
	}
}

// next does the oldest waiting run, if there is one.
func (w *Worker) next(ctx context.Context) (found bool, err error) {
	r, err := w.take(ctx)
	if err != nil || r == nil {
		return false, err
	}
	log := w.Log.With("run", r.ID, "try", r.tries)
	log.Info("run started", "saved_steps", len(r.saved))
	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go w.watch(runCtx, r, cancel)
	err = w.Do(runCtx, r)
	switch {
	case err == nil:
		err = r.end(ctx, `UPDATE runs SET status = 'done', finished_at = now(), lease_until = NULL`)
	case errors.Is(err, errLost) || errors.Is(context.Cause(runCtx), errLost):
		err = errLost
	case ctx.Err() != nil:
		// We were told to stop. That isn't the run's fault, so it doesn't count as a try.
		log.Info("run put back in the queue")
		err = r.end(ctx, `UPDATE runs SET status = 'queued', tries = tries - 1, lease_until = NULL`)
	default:
		log.Warn("run failed", "err", err)
		message := "Something went wrong while working on this. Please ask again."
		var p *Problem
		if errors.As(err, &p) {
			message = p.Message
		} else if errors.Is(err, context.DeadlineExceeded) {
			message = "One of the steps took too long. Please ask again."
		}
		err = r.end(ctx, `UPDATE runs SET status = 'failed', problem = $3, finished_at = now(), lease_until = NULL`, message)
	}
	if errors.Is(err, errLost) {
		log.Info("run given up", "why", errLost)
		return true, nil
	}
	return true, err
}

// watch cancels the work soon after the run is stopped, so that a slow or costly
// step doesn't carry on for nothing.
func (w *Worker) watch(ctx context.Context, r *Run, cancel context.CancelCauseFunc) {
	tick := time.NewTicker(pollEach)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var ours bool
		err := w.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs
			WHERE id = $1 AND tries = $2 AND status = 'running')`, r.ID, r.tries).Scan(&ours)
		if err == nil && !ours {
			cancel(errLost)
			return
		}
		// After an error, look again next time. Saving a step checks this too.
	}
}

func (w *Worker) take(ctx context.Context) (*Run, error) {
	tag, err := w.DB.Exec(ctx, `UPDATE runs SET status = 'failed', finished_at = now(), lease_until = NULL,
			problem = 'Trace stopped several times while working on this, so it gave up.'
		WHERE status = 'running' AND lease_until < now() AND tries >= $1`, maxTries)
	if err != nil {
		return nil, fmt.Errorf("give up on runs: %w", err)
	}
	if n := tag.RowsAffected(); n > 0 {
		w.Log.Error("gave up on runs that kept stopping their worker", "runs", n)
	}

	r := &Run{db: w.DB, saved: map[string][]byte{}, used: map[string]bool{}}
	// SKIP LOCKED lets two workers ask at the same moment and get different runs.
	err = w.DB.QueryRow(ctx, `UPDATE runs SET status = 'running', tries = tries + 1, lease_until = now() + $1
		WHERE id = (SELECT id FROM runs
			WHERE status = 'queued' OR (status = 'running' AND lease_until < now())
			ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id, question, created_at, follows, about, tries`, lease).Scan(&r.ID, &r.Question, &r.Asked, &r.Follows, &r.About, &r.tries)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("take a run: %w", err)
	}

	rows, err := w.DB.Query(ctx, `SELECT name, result FROM run_steps WHERE run_id = $1`, r.ID)
	if err != nil {
		return nil, fmt.Errorf("load steps: %w", err)
	}
	var name string
	var result []byte
	_, err = pgx.ForEachRow(rows, []any{&name, &result}, func() error {
		r.saved[name] = append([]byte(nil), result...)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load steps: %w", err)
	}
	return r, nil
}

// end applies the update, unless the run was stopped or another worker has it.
// The update's own values start at $3.
func (r *Run) end(ctx context.Context, update string, args ...any) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveLimit)
	defer cancel()
	tag, err := r.db.Exec(ctx, update+` WHERE id = $1 AND tries = $2 AND status = 'running'`, append([]any{r.ID, r.tries}, args...)...)
	if err != nil {
		return fmt.Errorf("end run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return errLost
	}
	return nil
}
