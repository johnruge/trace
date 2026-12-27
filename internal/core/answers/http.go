package answers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/core/runs"
)

const (
	maxQuestion = 500 // characters
	maxListed   = 30
)

// API lets the page ask a question and read the answer.
type API struct {
	DB  *pgxpool.Pool
	Log *slog.Logger
	// Model is the name of the model that answers, or empty if there is none.
	Model string
	// StandIn is true in the demo, where no real model answers.
	StandIn bool
}

// Routes adds the pages to the API. They need login, like everything added there.
func (a *API) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/model", a.handleModel)
	mux.HandleFunc("GET /api/runs", a.handleList)
	mux.HandleFunc("POST /api/runs", a.handleAsk)
	mux.HandleFunc("GET /api/runs/{id}/answer", a.handleAnswer)
}

func (a *API) handleModel(w http.ResponseWriter, _ *http.Request) {
	httpapi.JSON(w, http.StatusOK, map[string]any{"name": a.Model, "standIn": a.StandIn})
}

func (a *API) handleAsk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Question string  `json:"question"`
		Follows  *int64  `json:"follows"`
		About    *string `json:"about"`
	}
	if !httpapi.Read(w, r, &in) {
		return
	}
	q := strings.TrimSpace(in.Question)
	if n := utf8.RuneCountInString(q); n == 0 || n > maxQuestion || strings.ContainsRune(q, 0) {
		httpapi.Error(w, http.StatusUnprocessableEntity, "bad_question", fmt.Sprintf("A question needs 1 to %d characters.", maxQuestion))
		return
	}
	if in.About != nil && (len(*in.About) > 20 || strings.ContainsRune(*in.About, 0)) {
		httpapi.Error(w, http.StatusUnprocessableEntity, "bad_question", "The request wasn't understood.")
		return
	}
	if a.Model == "" {
		httpapi.Error(w, http.StatusConflict, "no_model",
			"No model is set up, so Trace can't answer questions yet. You can still look up a ticker, such as TSLA.")
		return
	}
	if in.Follows != nil {
		var done bool
		err := a.DB.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM answers WHERE run_id = $1)`, *in.Follows).Scan(&done)
		if err != nil {
			httpapi.Internal(w, r, a.Log, err)
			return
		}
		if !done {
			httpapi.Error(w, http.StatusUnprocessableEntity, "bad_follow_up", "The question before this one has no answer yet.")
			return
		}
	}
	id, err := runs.Add(r.Context(), a.DB, q, in.Follows, in.About)
	switch {
	case err == nil:
		httpapi.JSON(w, http.StatusCreated, map[string]int64{"id": id})
	case errors.Is(err, runs.ErrBusy):
		httpapi.Error(w, http.StatusTooManyRequests, "busy", "Several questions are already waiting. Let one finish, or stop it.")
	default:
		httpapi.Internal(w, r, a.Log, err)
	}
}

type listed struct {
	ID       int64  `json:"id"`
	Question string `json:"question"`
	Status   string `json:"status"`
	Follows  *int64 `json:"follows"`
}

// handleList is the newest questions, newest first.
func (a *API) handleList(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(r.Context(), `SELECT id, question, status, follows FROM runs ORDER BY id DESC LIMIT $1`, maxListed)
	if err != nil {
		httpapi.Internal(w, r, a.Log, err)
		return
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[listed])
	if err != nil {
		httpapi.Internal(w, r, a.Log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, map[string]any{"runs": all})
}

func (a *API) handleAnswer(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	var body json.RawMessage
	if err == nil {
		body, err = a.answer(r.Context(), id)
	}
	var notNumber *strconv.NumError
	switch {
	case err == nil:
		httpapi.JSON(w, http.StatusOK, body)
	case errors.Is(err, pgx.ErrNoRows) || errors.As(err, &notNumber):
		httpapi.Error(w, http.StatusNotFound, "not_found", "There is no answer to that question.")
	default:
		httpapi.Internal(w, r, a.Log, err)
	}
}

// answer needs the run to be done: a run stopped while saving has no answer.
func (a *API) answer(ctx context.Context, id int64) (body json.RawMessage, err error) {
	err = a.DB.QueryRow(ctx, `SELECT a.body FROM answers a JOIN runs r ON r.id = a.run_id WHERE r.id = $1 AND r.status = 'done'`, id).Scan(&body)
	return body, err
}
