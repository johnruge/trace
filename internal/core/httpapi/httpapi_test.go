package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/core/accounts"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/store/storetest"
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
		Accounts: &accounts.Accounts{DB: storetest.New(t)}, Origin: u, Log: log,
		Healthy: healthy,
		Packs: []func(*httpapi.Routes){func(r *httpapi.Routes) {
			r.Public("GET /api/find", func(w http.ResponseWriter, r *http.Request) {
				v := httpapi.VisitorOf(r)
				fmt.Fprintf(w, "%s passive=%v", v.Key, v.Passive)
			})
			r.Private("GET /api/pack", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "secret") })
			r.Private("GET /api/panic", func(http.ResponseWriter, *http.Request) { panic("internal detail") })
			r.Private("GET /api/broken", func(w http.ResponseWriter, r *http.Request) {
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

// join makes an account, and returns its key and the browser's cookie.
func join(t *testing.T, h http.Handler) (string, *http.Cookie) {
	t.Helper()
	w := send(h, "POST", "/api/account", "", nil)
	var out struct{ Key string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusCreated || len(w.Result().Cookies()) != 1 {
		t.Fatalf("new account: %d %s", w.Code, w.Body)
	}
	return out.Key, w.Result().Cookies()[0]
}

func bearer(key string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+key) }
}

func TestPrivateUnlessListed(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	for _, p := range []string{"POST /api/logout", "PATCH /api/account", "DELETE /api/account", "GET /api/questions", "DELETE /api/questions",
		"PATCH /api/questions/1", "DELETE /api/questions/1", "GET /api/pack", "GET /api/panic", "GET /api/nothing", "GET /", "GET /api/login"} {
		method, path, _ := strings.Cut(p, " ")
		if w := send(h, method, path, "", nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s without an account: got %d, want 401", p, w.Code)
		}
	}
	for _, p := range []string{"/api/find", "/api/account"} {
		if w := send(h, "GET", p, "", nil); w.Code != http.StatusOK || len(w.Header().Values("Access-Control-Allow-Origin")) > 0 {
			t.Errorf("%s: got %d", p, w.Code)
		}
	}
	if w := send(h, "GET", "/api/health", "", nil); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
		t.Errorf("health: %d %q", w.Code, w.Body)
	}
}

func TestAnUnlistedPublicAddressStopsTheServer(t *testing.T) {
	u, _ := url.Parse("https://trace.example")
	_, err := httpapi.New(httpapi.Config{Origin: u, Accounts: &accounts.Accounts{}, Packs: []func(*httpapi.Routes){func(r *httpapi.Routes) {
		r.Public("GET /api/oops", func(http.ResponseWriter, *http.Request) {})
	}}})
	if err == nil || !strings.Contains(err.Error(), "/api/oops") {
		t.Errorf("got %v", err)
	}
}

func TestAccountByKeyAndByCookie(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	key, c := join(t, h)
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || !strings.HasPrefix(c.Name, "__Host-") || strings.Contains(c.Value, key) {
		t.Errorf("weak cookie: %+v", c)
	}
	cookie := func(r *http.Request) { r.AddCookie(c) }
	for name, edit := range map[string]func(*http.Request){"key": bearer(key), "cookie": cookie} {
		if w := send(h, "GET", "/api/pack", "", edit); w.Code != 200 || w.Body.String() != "secret" {
			t.Errorf("by %s: %d %s", name, w.Code, w.Body)
		}
		if w := send(h, "GET", "/api/find", "", edit); !strings.HasPrefix(w.Body.String(), "account ") {
			t.Errorf("by %s: counted as %s", name, w.Body)
		}
	}
	if w := send(h, "POST", "/api/login", `{"key":" `+key+` "}`, nil); w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 1 {
		t.Errorf("login: %d %s", w.Code, w.Body)
	}
	if w := send(h, "GET", "/api/find", "", bearer("trace_wrong")); w.Code != http.StatusUnauthorized {
		t.Errorf("wrong key: got %d, want 401", w.Code)
	}

	if w := send(h, "POST", "/api/logout", "", cookie); w.Code != http.StatusNoContent {
		t.Errorf("logout: %d", w.Code)
	}
	if w := send(h, "GET", "/api/pack", "", cookie); w.Code != http.StatusUnauthorized {
		t.Errorf("old cookie after logout: got %d, want 401", w.Code)
	}
	if w := send(h, "DELETE", "/api/account", "", bearer(key)); w.Code != http.StatusNoContent {
		t.Errorf("delete: %d", w.Code)
	}
	if w := send(h, "GET", "/api/pack", "", bearer(key)); w.Code != http.StatusUnauthorized {
		t.Errorf("deleted account: got %d, want 401", w.Code)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	h := site(t, "https://trace.example")
	from := func(ip string) func(*http.Request) {
		// The first entry is forged by the visitor; only the last is Caddy's.
		return func(r *http.Request) { r.Header.Set("X-Forwarded-For", "1.2.3.4, "+ip) }
	}
	for _, tc := range []struct {
		path, body string
		allowed    int
		usual      int
	}{{"/api/login", `{"key":"wrong"}`, 5, 401}, {"/api/account", "", 3, 201}} {
		for i := range tc.allowed + 1 {
			want := tc.usual
			if i == tc.allowed {
				want = http.StatusTooManyRequests
			}
			w := send(h, "POST", tc.path, tc.body, from("9.9.9.9"))
			if w.Code != want || (want == 429) != (w.Header().Get("Retry-After") != "") {
				t.Errorf("%s try %d: got %d, want %d", tc.path, i+1, w.Code, want)
			}
		}
		if w := send(h, "POST", tc.path, tc.body, from("8.8.8.8")); w.Code != tc.usual {
			t.Errorf("%s from someone else: got %d, want %d", tc.path, w.Code, tc.usual)
		}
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
	w := send(h, "POST", "/api/account", "", func(r *http.Request) {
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
	key, _ := join(t, h)
	for _, path := range []string{"/api/panic", "/api/broken"} {
		w := send(h, "GET", path, "", bearer(key))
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
	w := send(h, "POST", "/api/login", `{"key":"`+strings.Repeat("x", 5000)+`"}`, nil)
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d, want 400", w.Code)
	}
}
