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
	"strconv"
	"strings"
	"time"
)

// public is every address the site has. Nobody logs in, so everything here is open
// to everyone. The server won't start with an address that isn't listed, so none
// is opened by accident. Each needs its own limit on how often it can be used.
var public = []string{
	"GET /api/health",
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
	root     *http.ServeMux
	problems []error
}

// Public adds an address that anyone may use. It must be on the public list.
func (r *Routes) Public(pattern string, h http.HandlerFunc) {
	if !slices.Contains(public, pattern) {
		r.problems = append(r.problems, fmt.Errorf("%q is not on the public list", pattern))
		return
	}
	r.root.HandleFunc(pattern, h)
}

type server struct{ Config }

func New(cfg Config) (http.Handler, error) {
	s := &server{Config: cfg}
	routes := &Routes{root: http.NewServeMux()}
	routes.root.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		Error(w, http.StatusNotFound, "not_found", "There is nothing here.")
	})
	routes.Public("GET /api/health", s.health)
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

	h := identify(routes.root)
	h = limitBody(h)
	h = sameSite.Handler(h)
	h = NewLimiter(overall, time.Minute).wrap(h)
	return s.logAndRecover(h), nil
}

// Visitor is who is asking.
type Visitor struct {
	Key string // their address, which limits are counted by
	// Passive means no person or agent chose to send this request: another website
	// did, or a browser that is guessing what comes next.
	Passive bool
}

type visitorKey struct{}

func VisitorOf(r *http.Request) Visitor {
	v, _ := r.Context().Value(visitorKey{}).(Visitor)
	return v
}

func identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site := r.Header.Get("Sec-Fetch-Site")
		v := Visitor{Key: clientKey(r),
			Passive: site == "cross-site" || site == "same-site" || strings.Contains(r.Header.Get("Sec-Purpose"), "prefetch")}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, v)))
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
// question in its address or its body.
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

// PathID reads the number in an address such as /api/documents/12.
func PathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		Error(w, http.StatusNotFound, "not_found", "There is nothing here.")
	}
	return id, err == nil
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
