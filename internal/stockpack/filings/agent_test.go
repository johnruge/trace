package filings

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/runs"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
)

func TestPrepare(t *testing.T) {
	t.Parallel()
	s := service(t, &sectest.SEC{})
	down := &Service{DB: s.DB, Log: s.Log, SEC: sec.New("test@example.com", fetch.MemoryLimit(sec.Every),
		&sectest.SEC{Before: func(*http.Request) int { return 500 }})}
	problem := func(s *Service, want string, questions ...string) {
		t.Helper()
		_, err := s.Prepare(t.Context(), questions)
		var p *runs.Problem
		if !errors.As(err, &p) || !strings.Contains(p.Message, want) {
			t.Errorf("%q: got %v, want %q", questions, err, want)
		}
	}
	problem(down, "no filings are saved yet", "Why did DEMO fall?")
	problem(s, "couldn't tell which company", "Why did it fall?", "And the market?")
	problem(s, "one company at a time", "Compare DEMO with NEW-B")
	problem(s, "nothing to quote", "Why did NEW-B fall?")

	// A follow-up is about the company in the question before it.
	got, err := s.Prepare(t.Context(), []string{"What about last year?", "Why did Demo Motors fall?"})
	if err != nil || got.Title != "Demo Motors, Inc. (DEMO)" || !strings.Contains(got.Note, "(DEMO)") || got.Warning != "" {
		t.Errorf("got %+v, %v", got, err)
	}
	if count(t, s, "filings") != 10 {
		t.Error("the filings were not saved")
	}
	got, err = down.Prepare(t.Context(), []string{"Why did Demo Motors fall?"})
	if err != nil || got.Title != "Demo Motors, Inc. (DEMO)" || !strings.Contains(got.Warning, "couldn't be reached") {
		t.Errorf("SEC down: got %+v, %v", got, err)
	}

	d, err := s.Source(t.Context(), "1")
	if err != nil || !strings.HasPrefix(d.Title, "Demo Motors, Inc.: ") || !strings.HasPrefix(d.URL, "https://www.sec.gov/") || d.Text == "" {
		t.Errorf("source: %+v, %v", d, err)
	}
	for _, bad := range []string{"x", "999"} {
		if _, err := s.Source(t.Context(), bad); err == nil {
			t.Errorf("source %s: no error", bad)
		}
	}
}
