package app

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/johnruge/trace/internal/core/auth"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
	"github.com/johnruge/trace/internal/stockpack/standin"
	"github.com/johnruge/trace/internal/store/storetest"
)

// TestRunServesTheWholeSite starts the real server with an invented SEC. It
// catches parts that work alone but aren't connected.
func TestRunServesTheWholeSite(t *testing.T) {
	t.Parallel()
	password := rand.Text()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse("http://localhost:8080")
	cfg := Config{
		Listen: "127.0.0.1:0", DatabaseURL: storetest.New(t).Config().ConnString(),
		PasswordHash: hash, Origin: origin, SECContact: "test@example.invalid",
	}
	demo := &Demo{SEC: &sectest.SEC{}, Model: standin.Model{}}
	logs, w := io.Pipe()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan error, 1)
	go func() {
		err := Run(ctx, cfg, slog.New(slog.NewJSONHandler(w, nil)), demo)
		w.Close()
		stopped <- err
	}()

	// The first line of the log says which port was free.
	lines := bufio.NewReader(logs)
	first, err := lines.ReadString('\n')
	if err != nil {
		t.Fatalf("the server did not start: %v", <-stopped)
	}
	go io.Copy(io.Discard, lines)
	var line struct{ Addr string }
	if err := json.Unmarshal([]byte(first), &line); err != nil || line.Addr == "" {
		t.Fatalf("no address in %q", first)
	}

	var session *http.Cookie
	ask := func(method, path, body string, status int, contains string) string {
		t.Helper()
		r, err := http.NewRequestWithContext(t.Context(), method, "http://"+line.Addr+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if session != nil {
			r.AddCookie(session)
		}
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		got, _ := io.ReadAll(res.Body)
		if res.StatusCode != status || !strings.Contains(string(got), contains) {
			t.Errorf("%s %s: got %d %s, want %d with %q", method, path, res.StatusCode, got, status, contains)
		}
		if c := res.Cookies(); len(c) > 0 {
			session = c[0]
		}
		return string(got)
	}

	ask("GET", "/api/health", "", 204, "")
	for _, path := range []string{"/api/documents/1", "/api/runs", "/api/runs/1", "/api/runs/1/answer", "/api/model"} {
		ask("GET", path, "", 401, "login_required")
	}
	ask("POST", "/api/runs", `{"question":"Why?"}`, 401, "login_required")
	ask("POST", "/api/login", `{"password":"`+password+`"}`, 204, "")
	// Each answer below comes from a different part of the program.
	ask("POST", "/api/filings/lookup", `{"query":"ZZZZ"}`, 404, "unknown_ticker")
	ask("GET", "/api/documents/1", "", 404, "That document isn't saved here.")
	ask("GET", "/api/runs/1", "", 404, "That run isn't saved here.")

	ask("GET", "/api/model", "", 200, `"standIn":true`)

	// The worker is another program that shares only the database.
	worked := make(chan error, 1)
	go func() {
		worked <- Work(ctx, WorkerConfig{Listen: "127.0.0.1:0", DatabaseURL: cfg.DatabaseURL, SECContact: cfg.SECContact},
			slog.New(slog.DiscardHandler), demo)
	}()
	ask("POST", "/api/runs", `{"question":"Why did DEMO fall?"}`, 201, `"id":1`)
	for end := time.Now().Add(30 * time.Second); !strings.Contains(ask("GET", "/api/runs/1", "", 200, "Why did DEMO fall?"), `"status":"done"`); {
		if time.Now().After(end) {
			t.Fatal("the question was not answered")
		}
		time.Sleep(200 * time.Millisecond)
	}
	answer := ask("GET", "/api/runs/1/answer", "", 200, `"about":"Demo Motors, Inc. (DEMO)"`)
	for _, want := range []string{"lowers its full-year forecast", "sec.gov/Archives", "removed", "this quote is not in source"} {
		if !strings.Contains(answer, want) {
			t.Errorf("%q is missing from the answer: %s", want, answer)
		}
	}
	ask("GET", "/api/runs", "", 200, `"status":"done"`)

	stop()
	for name, done := range map[string]chan error{"server": stopped, "worker": worked} {
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("stopping the %s: %v", name, err)
			}
		case <-time.After(15 * time.Second):
			t.Errorf("the %s did not stop", name)
		}
	}
}
