package httpapi_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/core/auth"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/store/storetest"
)

// A fresh made-up login for each test run, so no password sits in the code.
var testLogin = rand.Text()

func site(t *testing.T, origin string) http.Handler {
	t.Helper()
	return siteWith(t, origin, func(context.Context) error { return nil })
}

func siteWith(t *testing.T, origin string, healthy func(context.Context) error) http.Handler {
	t.Helper()
	hash, err := auth.HashPassword(testLogin)
	if err != nil {
		t.Fatal(err)
	}
	a, err := auth.New(storetest.New(t), hash)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(origin)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, err := httpapi.New(httpapi.Config{
		Auth: a, Origin: u, Log: log,
		Healthy: healthy,
		Packs: []func(*http.ServeMux){func(m *http.ServeMux) {
			m.HandleFunc("GET /api/pack", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "secret") })
			m.HandleFunc("GET /api/panic", func(http.ResponseWriter, *http.Request) { panic("internal detail") })
			m.HandleFunc("GET /api/broken", func(w http.ResponseWriter, r *http.Request) {
				httpapi.Internal(w, r, log, errors.New("internal detail"))
			})
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func send(h http.Handler, method, path, body string, edit func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if edit != nil {
		edit(r)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	w := send(h, "POST", "/api/login", `{"password":"`+testLogin+`"}`, nil)
	if w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 1 {
		t.Fatalf("login: %d %s", w.Code, w.Body)
	}
	return w.Result().Cookies()[0]
}

func TestEverythingButLoginAndHealthNeedsLogin(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	for _, p := range []string{"GET /api/session", "POST /api/logout", "GET /api/pack", "GET /api/panic", "GET /api/nothing", "GET /", "GET /api/login"} {
		method, path, _ := strings.Cut(p, " ")
		if w := send(h, method, path, "", nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s logged out: got %d, want 401", p, w.Code)
		}
	}
	if w := send(h, "GET", "/api/health", "", nil); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("health: %d %q", w.Code, w.Body)
	}
}

func TestLoginThenLogout(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	c := login(t, h)
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || !strings.HasPrefix(c.Name, "__Host-") {
		t.Errorf("weak cookie: %+v", c)
	}
	with := func(r *http.Request) { r.AddCookie(c) }
	if w := send(h, "GET", "/api/pack", "", with); w.Code != 200 || w.Body.String() != "secret" {
		t.Errorf("logged in: %d %s", w.Code, w.Body)
	}
	if w := send(h, "POST", "/api/logout", "", with); w.Code != http.StatusNoContent {
		t.Errorf("logout: %d", w.Code)
	}
	if w := send(h, "GET", "/api/pack", "", with); w.Code != http.StatusUnauthorized {
		t.Errorf("old cookie after logout: got %d, want 401", w.Code)
	}
}

func TestWrongPasswordIsRefusedThenLimited(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	from := func(ip string) func(*http.Request) {
		// The first entry is forged by the visitor; only the last is Caddy's.
		return func(r *http.Request) { r.Header.Set("X-Forwarded-For", "1.2.3.4, "+ip) }
	}
	for i := range 6 {
		want := http.StatusUnauthorized
		if i == 5 {
			want = http.StatusTooManyRequests
		}
		if w := send(h, "POST", "/api/login", `{"password":"wrong password"}`, from("9.9.9.9")); w.Code != want {
			t.Errorf("try %d: got %d, want %d", i+1, w.Code, want)
		}
	}
	if w := send(h, "POST", "/api/login", `{"password":"wrong password"}`, from("8.8.8.8")); w.Code != http.StatusUnauthorized {
		t.Errorf("another visitor: got %d, want 401", w.Code)
	}
}

func TestRequestsFromOtherSitesAreRefused(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	w := send(h, "POST", "/api/login", `{"password":"`+testLogin+`"}`, func(r *http.Request) {
		r.Header.Set("Origin", "https://evil.example")
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	})
	if w.Code != http.StatusForbidden {
		t.Errorf("got %d, want 403", w.Code)
	}
}

func TestErrorsRevealNothing(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	c := login(t, h)
	for _, path := range []string{"/api/panic", "/api/broken"} {
		w := send(h, "GET", path, "", func(r *http.Request) { r.AddCookie(c) })
		if w.Code != 500 || strings.Contains(w.Body.String(), "internal detail") {
			t.Errorf("%s: got %d %s", path, w.Code, w.Body)
		}
	}
}

func TestUnhealthyRevealsNothing(t *testing.T) {
	t.Parallel()
	h := siteWith(t, "https://trace.example", func(context.Context) error { return errors.New("internal detail") })
	if w := send(h, "GET", "/api/health", "", nil); w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Errorf("got %d %q, want an empty 503", w.Code, w.Body)
	}
}

func TestLargeBodyIsRefused(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	w := send(h, "POST", "/api/login", `{"password":"`+strings.Repeat("x", 5000)+`"}`, nil)
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d, want 400", w.Code)
	}
}
