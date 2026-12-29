package httpapi_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/core/httpapi"
)

func site(t *testing.T, origin string) http.Handler {
	t.Helper()
	return siteWith(t, origin, func(context.Context) error { return nil })
}

func siteWith(t *testing.T, origin string, healthy func(context.Context) error) http.Handler {
	t.Helper()
	u, _ := url.Parse(origin)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, err := httpapi.New(httpapi.Config{
		Origin: u, Log: log,
		Healthy: healthy,
		Packs: []func(*httpapi.Routes){func(r *httpapi.Routes) {
			r.Public("GET /api/find", func(w http.ResponseWriter, r *http.Request) {
				v := httpapi.VisitorOf(r)
				fmt.Fprintf(w, "%s passive=%v", v.Key, v.Passive)
			})
			r.Public("/mcp", func(w http.ResponseWriter, r *http.Request) {
				if _, err := io.ReadAll(r.Body); err != nil {
					httpapi.Error(w, http.StatusBadRequest, "bad_request", "too long")
				}
			})
			r.Public("GET /api/understand", func(http.ResponseWriter, *http.Request) { panic("internal detail") })
			r.Public("GET /api/documents/{id}", func(w http.ResponseWriter, r *http.Request) {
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

func TestOnlyListedAddressesExist(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	// The first four are from when there were accounts.
	for _, p := range []string{"POST /api/account", "GET /api/account", "POST /api/login", "GET /api/questions", "GET /api/nothing", "GET /"} {
		method, path, _ := strings.Cut(p, " ")
		if w := send(h, method, path, "", nil); w.Code != http.StatusNotFound || len(w.Result().Cookies()) > 0 {
			t.Errorf("%s: got %d, want 404", p, w.Code)
		}
	}
	if w := send(h, "GET", "/api/find", "", nil); w.Code != http.StatusOK || len(w.Header().Values("Access-Control-Allow-Origin")) > 0 {
		t.Errorf("find: got %d", w.Code)
	}
	if w := send(h, "GET", "/api/health", "", nil); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("health: %d %q", w.Code, w.Body)
	}
}

// Agents that were given a key before must keep working.
func TestAnOldKeyIsIgnored(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	w := send(h, "GET", "/api/find", "", func(r *http.Request) {
		r.RemoteAddr = "9.9.9.9:1"
		r.Header.Set("Authorization", "Bearer trace_old")
	})
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Body.String(), "9.9.9.9 ") {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

func TestAnUnlistedPublicAddressStopsTheServer(t *testing.T) {
	u, _ := url.Parse("https://trace.example")
	_, err := httpapi.New(httpapi.Config{Origin: u, Packs: []func(*httpapi.Routes){func(r *httpapi.Routes) {
		r.Public("GET /api/oops", func(http.ResponseWriter, *http.Request) {})
	}}})
	if err == nil || !strings.Contains(err.Error(), "/api/oops") {
		t.Errorf("got %v", err)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	from := func(forged int, ip string) func(*http.Request) {
		// The first entry is forged by the visitor; only the last is Caddy's.
		return func(r *http.Request) { r.Header.Set("X-Forwarded-For", fmt.Sprintf("1.2.3.%d, %s", forged%250, ip)) }
	}
	refused := false
	for i := range 400 { // some are refilled while this runs
		if w := send(h, "GET", "/api/health", "", from(i, "9.9.9.9")); w.Code == http.StatusTooManyRequests {
			if refused = true; i < 300 || w.Header().Get("Retry-After") == "" {
				t.Errorf("try %d was refused, Retry-After %q", i+1, w.Header().Get("Retry-After"))
			}
			break
		}
	}
	if !refused {
		t.Error("one visitor was never refused")
	}
	if w := send(h, "GET", "/api/health", "", from(1, "8.8.8.8")); w.Code != http.StatusNoContent {
		t.Errorf("someone else: got %d", w.Code)
	}
}

func TestAFloodOfVisitorsLocksNobodyOut(t *testing.T) {
	l := httpapi.NewLimiter(1, 1e18)
	for i := range 10_050 {
		if !l.Allow(fmt.Sprint(i)) {
			t.Fatalf("newcomer %d was refused", i)
		}
	}
	if l.Allow("10049") {
		t.Error("the newest visitor's use was forgotten")
	}
}

func TestPassiveRequests(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	for header, want := range map[[2]string]string{
		{"Sec-Fetch-Site", "cross-site"}:  "passive=true",
		{"Sec-Purpose", "prefetch"}:       "passive=true",
		{"Sec-Fetch-Site", "same-origin"}: "passive=false",
		{"Accept", "anything"}:            "passive=false",
	} {
		if w := send(h, "GET", "/api/find", "", func(r *http.Request) { r.Header.Set(header[0], header[1]) }); !strings.HasSuffix(w.Body.String(), want) {
			t.Errorf("%v: got %s, want %s", header, w.Body, want)
		}
	}
}

func TestRequestsFromOtherSitesAreRefused(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	w := send(h, "POST", "/mcp", "", func(r *http.Request) {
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
	for _, path := range []string{"/api/understand", "/api/documents/1"} {
		w := send(h, "GET", path, "", nil)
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
	for size, want := range map[int]int{64 << 10: http.StatusOK, 64<<10 + 1: http.StatusBadRequest} {
		if w := send(h, "POST", "/mcp", strings.Repeat("x", size), nil); w.Code != want {
			t.Errorf("%d bytes: got %d, want %d", size, w.Code, want)
		}
	}
}
