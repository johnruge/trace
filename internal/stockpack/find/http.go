package find

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/johnruge/trace/internal/core/accounts"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/core/mcp"
	"github.com/johnruge/trace/internal/stockpack/ask"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

const (
	// How long a search may wait for downloads. Agents wait longer, because each
	// extra call costs them more than a person's page asking again.
	pageWait  = 8 * time.Second
	agentWait = 20 * time.Second

	memberTimes = 4 // how many times higher every limit is with an account
	atOnce      = 4 // large texts being searched or shown at the same time

	// Finished pages stay in memory until they are sent, and some readers are slow.
	pagesAtOnce, pagesEach = 16, 3

	usualPart = 65536 // bytes of a document's text in one reply
	leastPart = 500
)

// limit is how often one visitor may do something in a minute.
type limit struct{ guests, members *httpapi.Limiter }

func perMinute(n int) limit {
	return limit{httpapi.NewLimiter(n, time.Minute), httpapi.NewLimiter(n*memberTimes, time.Minute)}
}

func (l limit) allows(v httpapi.Visitor) bool {
	if v.Account != nil {
		return l.members.Allow(v.Key)
	}
	return l.guests.Allow(v.Key)
}

type limits struct{ understand, find, document, original limit }

// New prepares the search. demo says the companies are invented.
func New(library *filings.Library, origin *url.URL, log *slog.Logger, demo bool, now func() time.Time) *Service {
	return &Service{Library: library, Origin: origin, Log: log, Demo: demo, Now: now,
		limits:  limits{understand: perMinute(90), find: perMinute(30), document: perMinute(60), original: perMinute(20)},
		reading: make(chan struct{}, atOnce), sending: sending{by: map[string]int{}}}
}

// Routes adds the search to the site. saved keeps the questions of people with
// accounts.
func (s *Service) Routes(saved *accounts.Accounts) func(*httpapi.Routes) {
	site := strings.TrimSuffix(s.Origin.String(), "/")
	file := func(kind string, body []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", kind)
			w.Header().Set("Cache-Control", "public, max-age=3600")
			_, _ = w.Write(body)
		}
	}
	search := func(ctx context.Context, r *http.Request, in Asked, wait time.Duration) (Reply, error) {
		v := httpapi.VisitorOf(r)
		reply, err := s.Find(ctx, filings.Visitor{Key: v.Key, Address: v.Address, Member: v.Account != nil, SavedOnly: v.Passive}, in, wait)
		if err == nil && v.Account != nil && v.Account.SaveQuestions && reply.Understood.Company != nil {
			if err := saved.Remember(ctx, v.Account.ID, in.Q); err != nil {
				s.Log.Error("question not saved", "err", err)
			}
		}
		return reply, err
	}
	agents := mcp.New(mcp.Config{
		Name: "trace", Version: "1.0.0", Instructions: Instructions, Origin: s.Origin, Log: s.Log,
		Tools: Tools(func(ctx context.Context, r *http.Request, in Asked) (Reply, error) {
			if !s.limits.find.allows(httpapi.VisitorOf(r)) {
				return Reply{}, Problem("Too many searches. Wait a minute and try again.")
			}
			return search(ctx, r, in, agentWait)
		}, func(ctx context.Context, r *http.Request, id int64, start, most int) (any, error) {
			if !s.limits.document.allows(httpapi.VisitorOf(r)) {
				return nil, Problem("Too many requests. Wait a minute and try again.")
			}
			part, err := s.part(ctx, id, start, most)
			if errors.Is(err, filings.ErrNotFound) {
				return nil, Problem("That document isn't saved here. Use a documentId from search_filings.")
			}
			return part, err
		}),
	})

	return func(routes *httpapi.Routes) {
		routes.Public("GET /api/understand", s.handleUnderstand)
		routes.Public("GET /api/find", func(w http.ResponseWriter, r *http.Request) {
			if !s.limits.find.allows(httpapi.VisitorOf(r)) {
				httpapi.SlowDown(w, time.Minute)
				return
			}
			in, ok := asked(w, r)
			if !ok {
				return
			}
			reply, err := search(r.Context(), r, in, pageWait)
			if err != nil {
				httpapi.Internal(w, r, s.Log, err)
				return
			}
			httpapi.JSON(w, http.StatusOK, reply)
		})
		routes.Public("GET /api/documents/{id}", s.handleDocument)
		routes.Public("GET /api/documents/{id}/original", s.handleOriginal)
		routes.Public("GET /openapi.json", file("application/json", OpenAPI(site)))
		routes.Public("GET /llms.txt", file("text/plain; charset=utf-8", LLMs(site)))
		routes.Public("/mcp", agents.ServeHTTP)
	}
}

// asked reads a search from the address. Everything but the length is checked when
// the question is read, where the message can be more helpful.
func asked(w http.ResponseWriter, r *http.Request) (Asked, bool) {
	v := r.URL.Query()
	in := Asked{Q: v.Get("q"), Company: v.Get("company"), Form: v.Get("form"), From: v.Get("from"), To: v.Get("to")}
	var err error
	if n := v.Get("limit"); n != "" {
		in.Limit, err = strconv.Atoi(n)
	}
	if err != nil || len(in.Company) > maxCompany || len(in.Form) > 20 || len(in.From) > 20 || len(in.To) > 20 {
		httpapi.Error(w, http.StatusBadRequest, "bad_request", "The request wasn't understood.")
		return in, false
	}
	return in, true
}

func (s *Service) handleUnderstand(w http.ResponseWriter, r *http.Request) {
	if !s.limits.understand.allows(httpapi.VisitorOf(r)) {
		httpapi.SlowDown(w, time.Minute)
		return
	}
	in, ok := asked(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), pageWait)
	defer cancel()
	index, err := s.Library.Companies(ctx)
	if err != nil {
		if r.Context().Err() == nil {
			s.Log.Warn("no company list", "err", err)
		}
		httpapi.Error(w, http.StatusServiceUnavailable, "sec_unavailable", "Trace can't reach the SEC's company list right now.")
		return
	}
	reply := Reply{Suggestions: []ask.Suggestion{}}
	reply.understand(ask.Read(index, in.Q, ask.Given{Company: in.Company, Form: in.Form, From: in.From, To: in.To}, s.Now()))
	httpapi.JSON(w, http.StatusOK, map[string]any{"understood": reply.Understood, "code": reply.Code, "note": reply.Note, "suggestions": reply.Suggestions})
}

// Part is a piece of a document's text. Positions are bytes in the whole text.
type Part struct {
	filings.Info
	Ticker     string `json:"ticker"`
	ReportDate string `json:"reportDate"`
	StartByte  int    `json:"startByte"`
	EndByte    int    `json:"endByte"`
	TotalBytes int    `json:"totalBytes"`
	NextStart  *int   `json:"nextStart"` // null at the end
	Text       string `json:"text"`
}

func (s *Service) part(ctx context.Context, id int64, start, most int) (Part, error) {
	info, text, at, total, err := s.Library.Text(ctx, id, start, most)
	if err != nil {
		return Part{}, err
	}
	p := Part{Info: info, Text: text, StartByte: at, EndByte: at + len(text), TotalBytes: total}
	if p.EndByte < total {
		p.NextStart = &p.EndByte
	}
	// These two only help the reader, so being unable to look them up is no reason
	// to fail.
	if index, err := s.Library.Companies(ctx); err == nil {
		if co, ok := index.Company(info.CIK); ok {
			p.Ticker = co.Ticker
		}
	}
	if list, _, err := s.Library.List(ctx, info.CIK); err == nil {
		for _, f := range list.Filings {
			if f.Accession == info.Accession {
				p.ReportDate = f.ReportDate
			}
		}
	}
	return p, nil
}

// numbers reads optional whole numbers from the address.
func numbers(w http.ResponseWriter, r *http.Request, names ...string) ([]int, bool) {
	out := make([]int, len(names))
	for i, name := range names {
		v := r.URL.Query().Get(name)
		if v == "" {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			httpapi.Error(w, http.StatusBadRequest, "bad_request", name+" must be a whole number.")
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

func (s *Service) handleDocument(w http.ResponseWriter, r *http.Request) {
	if !s.limits.document.allows(httpapi.VisitorOf(r)) {
		httpapi.SlowDown(w, time.Minute)
		return
	}
	id, ok := httpapi.PathID(w, r)
	if !ok {
		return
	}
	n, ok := numbers(w, r, "start", "max")
	if !ok {
		return
	}
	most := usualPart
	if n[1] > 0 {
		most = min(max(n[1], leastPart), usualPart)
	}
	part, err := s.part(r.Context(), id, n[0], most)
	if s.failed(w, r, err) {
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	httpapi.JSON(w, http.StatusOK, part)
}

// sorry answers with a page, because people see it inside a frame.
func sorry(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, "<!doctype html><html lang=\"en\"><title>Filing</title><p style=\"font-family: monospace\">%s</p></html>", html.EscapeString(message))
}

// original gives its place back before the page is sent, because a slow reader
// must not hold up everyone's searches.
func (s *Service) original(ctx context.Context, id int64, start, end int) ([]byte, error) {
	leave, err := s.place(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	info, text, content, err := s.Library.Original(ctx, id)
	if err != nil {
		return nil, err
	}
	kind := "text/html"
	if path.Ext(strings.ToLower(info.Name)) == ".txt" {
		kind = "text/plain"
	}
	page, marked, err := sec.Original(content, kind, text, start, end)
	if err == nil && end > 0 && !marked {
		s.Log.Warn("passage not marked in the original", "document", id)
	}
	return page, err
}

// place waits for a turn to have a large text in memory, but not for long.
func (s *Service) place(ctx context.Context) (leave func(), err error) {
	select {
	case s.reading <- struct{}{}:
		return func() { <-s.reading }, nil
	case <-time.After(5 * time.Second):
		return nil, filings.ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// sending counts the pages being sent, by address.
type sending struct {
	mu  sync.Mutex
	all int
	by  map[string]int
}

func (s *sending) start(visitor string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all >= pagesAtOnce || s.by[visitor] >= pagesEach {
		return false
	}
	s.all++
	s.by[visitor]++
	return true
}

func (s *sending) end(visitor string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all--
	if s.by[visitor]--; s.by[visitor] == 0 {
		delete(s.by, visitor)
	}
}

func (s *Service) failed(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, filings.ErrNotFound) {
		httpapi.Error(w, http.StatusNotFound, "not_found", "That document isn't saved here.")
	} else if err != nil {
		httpapi.Internal(w, r, s.Log, err)
	}
	return err != nil
}

// handleOriginal shows the filing as the company laid it out. It is a stranger's
// page, so it is cleaned first and then may not run or load anything, even if
// someone opens it outside the frame it is made for.
func (s *Service) handleOriginal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'self'; sandbox")
	if !s.limits.original.allows(httpapi.VisitorOf(r)) {
		w.Header().Set("Retry-After", "60")
		sorry(w, http.StatusTooManyRequests, "Too many filings opened. Wait a minute, or use the text view.")
		return
	}
	id, ok := httpapi.PathID(w, r)
	if !ok {
		return
	}
	n, ok := numbers(w, r, "start", "end")
	if !ok {
		return
	}
	visitor := httpapi.VisitorOf(r).Address
	page, err := []byte(nil), filings.ErrBusy
	if s.sending.start(visitor) {
		defer s.sending.end(visitor)
		page, err = s.original(r.Context(), id, n[0], n[1])
	}
	switch {
	case errors.Is(err, filings.ErrBusy):
		w.Header().Set("Retry-After", "10")
		sorry(w, http.StatusServiceUnavailable, "Many filings are being opened right now. Try again in a moment, or use the text view.")
		return
	case errors.Is(err, filings.ErrNotFound):
		sorry(w, http.StatusNotFound, "That document isn't saved here.")
		return
	case err != nil:
		if r.Context().Err() == nil {
			s.Log.Error("filing not shown", "document", id, "err", err)
		}
		sorry(w, http.StatusInternalServerError, "This filing can't be shown here. Use the text view.")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(page)
}
