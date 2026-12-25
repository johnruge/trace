package filings

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

const lookupTimeout = 3 * time.Minute

// Routes adds this pack's pages to the API. The core puts them behind login.
func (s *Service) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/filings/lookup", s.handleLookup)
	mux.HandleFunc("GET /api/documents/{id}", s.handleDocument)
}

func (s *Service) handleLookup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query string `json:"query"`
	}
	if !httpapi.Read(w, r, &in) {
		return
	}
	ticker, ok := sec.CleanTicker(in.Query)
	if !ok {
		httpapi.Error(w, http.StatusUnprocessableEntity, "not_a_ticker",
			"For now I only understand ticker symbols, like TSLA or BRK.B. Full questions come in a later version.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), lookupTimeout)
	defer cancel()
	res, err := s.Lookup(ctx, ticker)
	switch {
	case err == nil:
		httpapi.JSON(w, http.StatusOK, res)
	case errors.Is(err, sec.ErrUnknownTicker):
		httpapi.Error(w, http.StatusNotFound, "unknown_ticker",
			"I couldn't find a company with the ticker "+ticker+" in the SEC's list. Is it spelled correctly?")
	case errors.Is(err, fetch.ErrRefused):
		httpapi.Error(w, http.StatusServiceUnavailable, "source_refused",
			"The SEC is refusing requests right now. Trace is waiting 10 minutes or more before trying again.")
	case errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil:
		httpapi.Error(w, http.StatusGatewayTimeout, "too_slow",
			"The SEC took too long to answer. What was finished is saved, so try again to continue.")
	default:
		httpapi.Internal(w, r, s.Log, err)
	}
}

func (s *Service) handleDocument(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpapi.Error(w, http.StatusNotFound, "not_found", "That document isn't saved here.")
		return
	}
	d, err := s.Document(r.Context(), id)
	switch {
	case err == nil:
		httpapi.JSON(w, http.StatusOK, d)
	case errors.Is(err, errNotFound):
		httpapi.Error(w, http.StatusNotFound, "not_found", "That document isn't saved here.")
	default:
		httpapi.Internal(w, r, s.Log, err)
	}
}
