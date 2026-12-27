// Package httpapi is the web API's shared front half: who is asking, protection
// against abuse, and JSON replies. Source packs add their own routes to it.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/core/accounts"
)

// public is every address that works without an account. Anything else asks for
// one, even if whoever adds it forgets to think about it. Each of these needs its
// own limit on how often it can be used.
var public = []string{
	"GET /api/health",
	"POST /api/login",
	"GET /api/account",
	"POST /api/account",
	"GET /api/understand",
	"GET /api/find",
	"GET /api/documents/{id}",
	"GET /api/documents/{id}/original",
	"GET /openapi.json",
	"GET /llms.txt",
	"/mcp",
}

// overall is how many requests of any kind one address may make a minute. The
// page reads the question while someone types, so this is generous; the costly
// addresses have tighter limits of their own.
const overall = 300

type Config struct {
	Accounts *accounts.Accounts
	// Origin is the site's own address, such as https://trace.example.
	Origin *url.URL
	Log    *slog.Logger
	// Healthy reports whether the server can do useful work.
	Healthy func(context.Context) error
	// Packs add routes.
	Packs []func(*Routes)
}

// Routes is where packs add their addresses.
type Routes struct {
	root, private *http.ServeMux
	problems      []error
}

// Public adds an address that needs no account. It must be on the public list.
func (r *Routes) Public(pattern string, h http.HandlerFunc) {
	if !slices.Contains(public, pattern) {
		r.problems = append(r.problems, fmt.Errorf("%q is not on the public list", pattern))
		return
	}
	r.root.HandleFunc(pattern, h)
}

// Private adds an address that needs an account.
func (r *Routes) Private(pattern string, h http.HandlerFunc) { r.private.HandleFunc(pattern, h) }

type server struct {
	Config
	cookie string
	secure bool
}

func New(cfg Config) (http.Handler, error) {
	s := &server{Config: cfg, cookie: "trace_session"}
	if cfg.Origin.Scheme == "https" {
		// Browsers accept the __Host- prefix only on a secure, host-only cookie.
		s.cookie, s.secure = "__Host-trace_session", true
	}
	routes := &Routes{root: http.NewServeMux(), private: http.NewServeMux()}
	routes.root.Handle("/", needAccount(routes.private))
	routes.Private("/", func(w http.ResponseWriter, _ *http.Request) {
		Error(w, http.StatusNotFound, "not_found", "There is nothing here.")
	})
	routes.Public("GET /api/health", s.health)
	s.accountRoutes(routes)
	for _, add := range cfg.Packs {
		add(routes)
	}
	if err := errors.Join(routes.problems...); err != nil {
		return nil, err
	}

	sameSite := http.NewCrossOriginProtection()
	if err := sameSite.AddTrustedOrigin(cfg.Origin.Scheme + "://" + cfg.Origin.Host); err != nil {
		return nil, fmt.Errorf("PUBLIC_ORIGIN: %w", err)
	}
	sameSite.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		Error(w, http.StatusForbidden, "cross_site", "This request came from another site.")
	}))

	h := s.identify(routes.root)
	h = limitBody(h)
	h = sameSite.Handler(h)
	h = NewLimiter(overall, time.Minute).wrap(h)
	return s.logAndRecover(h), nil
}

// Visitor is who is asking.
type Visitor struct {
	// Key counts towards limits: the account, or else the address.
	Key     string
	Address string            // also counted for those with an account, who can make several
	Account *accounts.Account // nil without one
	// Passive means no person or agent chose to send this request: another website
	// did, or a browser that is guessing what comes next.
	Passive bool
}

type visitorKey struct{}

func VisitorOf(r *http.Request) Visitor {
	v, _ := r.Context().Value(visitorKey{}).(Visitor)
	return v
}

// identify finds the visitor's account from a key sent by a program, or from the
// browser's cookie. Having none is fine.
func (s *server) identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := Visitor{Key: clientKey(r), Address: clientKey(r)}
		site := r.Header.Get("Sec-Fetch-Site")
		v.Passive = site == "cross-site" || site == "same-site" || strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch")
		var acc accounts.Account
		err := accounts.ErrWrongKey
		key, sentKey := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if sentKey {
			acc, err = s.Accounts.ByKey(r.Context(), key)
		} else if c, noCookie := r.Cookie(s.cookie); noCookie == nil && c.Value != "" {
			acc, err = s.Accounts.BySession(r.Context(), c.Value)
		}
		switch {
		case err == nil:
			v.Key, v.Account = fmt.Sprintf("account %d", acc.ID), &acc
		case !errors.Is(err, accounts.ErrWrongKey):
			Internal(w, r, s.Log, err)
			return
		case sentKey: // better to say so than to quietly give lower limits
			Error(w, http.StatusUnauthorized, "wrong_key", "No account has this key.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, v)))
	})
}

func needAccount(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if VisitorOf(r).Account == nil {
			Error(w, http.StatusUnauthorized, "account_needed", "This needs an account.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.Healthy(r.Context()); err != nil {
		s.Log.Error("health check failed", "err", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// limitBody keeps requests small. Agents' messages can be longer than the page's.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		most := int64(4 << 10)
		if r.URL.Path == "/mcp" {
			most = 64 << 10
		}
		r.Body = http.MaxBytesReader(w, r.Body, most)
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// logAndRecover logs the outcome of each request, never what was asked: not the
// question in its address, its body or its cookies.
func (s *server) logAndRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if p := recover(); p != nil {
				s.Log.Error("panic", "path", r.URL.Path, "panic", fmt.Sprint(p))
				if sw.status == 0 {
					Error(sw, http.StatusInternalServerError, "internal", "Something went wrong.")
				}
			}
			if r.URL.Path != "/api/health" {
				s.Log.Info("request", "method", r.Method, "path", r.URL.Path,
					"status", sw.status, "ms", time.Since(start).Milliseconds())
			}
		}()
		sw.Header().Set("Cache-Control", "no-store")
		sw.Header().Set("X-Content-Type-Options", "nosniff")
		sw.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		next.ServeHTTP(sw, r)
	})
}

// Read decodes a small JSON body, replying with an error if it can't.
func Read(w http.ResponseWriter, r *http.Request, into any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		Error(w, http.StatusBadRequest, "bad_request", "The request wasn't understood.")
		return false
	}
	return true
}

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error sends a message written for the person using the site.
func Error(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, map[string]string{"code": code, "message": message})
}

// Internal logs the real problem and tells the browser nothing about it.
func Internal(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	if r.Context().Err() != nil {
		// The person pressed Stop, or the server is shutting down.
		Error(w, http.StatusServiceUnavailable, "stopped", "Trace is restarting. Try again in a moment.")
		return
	}
	log.Error("request failed", "path", r.URL.Path, "err", err)
	Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}
