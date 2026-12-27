package runs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/httpapi"
)

var errNotFound = errors.New("no such run")

// API lets the page follow a run and stop it.
type API struct {
	DB  *pgxpool.Pool
	Log *slog.Logger
}

// Routes adds the pages to the API. They need login, like everything added there.
func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/runs/{id}", a.handleProgress)
	mux.HandleFunc("POST /api/runs/{id}/stop", a.handleStop)
}

func (a *API) handleProgress(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	p, err := getProgress(r.Context(), a.DB, id)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, p)
}

func (a *API) handleStop(w http.ResponseWriter, r *http.Request) {
	id, ok := runID(w, r)
	if !ok {
		return
	}
	if err := stop(r.Context(), a.DB, id); err != nil {
		a.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func runID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		notFound(w)
	}
	return id, err == nil
}

func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errNotFound) {
		notFound(w)
		return
	}
	httpapi.Internal(w, r, a.Log, err)
}

func notFound(w http.ResponseWriter) {
	httpapi.Error(w, http.StatusNotFound, "not_found", "That run isn't saved here.")
}

// progress leaves out what the steps returned: it can be long, and nothing in it
// has been checked yet.
type progress struct {
	ID       int64      `json:"id"`
	Question string     `json:"question"`
	Status   string     `json:"status"`
	Problem  *string    `json:"problem"` // why it failed
	Follows  *int64     `json:"follows"`
	About    *string    `json:"about"`
	Steps    []stepDone `json:"steps"` // in the order they finished
}

type stepDone struct {
	Name    string    `json:"name"`
	SavedAt time.Time `json:"saved_at"`
}

func getProgress(ctx context.Context, db *pgxpool.Pool, id int64) (progress, error) {
	p := progress{ID: id}
	// The status is read before the steps, so a finished run always has all of them.
	err := db.QueryRow(ctx, `SELECT question, status, problem, follows, about FROM runs WHERE id = $1`, id).
		Scan(&p.Question, &p.Status, &p.Problem, &p.Follows, &p.About)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, errNotFound
	}
	if err != nil {
		return p, fmt.Errorf("load run: %w", err)
	}
	rows, err := db.Query(ctx, `SELECT name, saved_at FROM run_steps WHERE run_id = $1 ORDER BY id`, id)
	if err != nil {
		return p, fmt.Errorf("load steps: %w", err)
	}
	if p.Steps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[stepDone]); err != nil {
		return p, fmt.Errorf("load steps: %w", err)
	}
	return p, nil
}

// stop ends a run for good. Stopping one that has already ended changes nothing.
func stop(ctx context.Context, db *pgxpool.Pool, id int64) error {
	tag, err := db.Exec(ctx, `UPDATE runs SET status = 'stopped', finished_at = now(), lease_until = NULL
		WHERE id = $1 AND status IN ('queued', 'running')`, id)
	if err != nil {
		return fmt.Errorf("stop run: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM runs WHERE id = $1)`, id).Scan(&exists); err != nil {
		return fmt.Errorf("stop run: %w", err)
	}
	if !exists {
		return errNotFound
	}
	return nil
}
