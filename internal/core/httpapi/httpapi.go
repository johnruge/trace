// Package httpapi is the web API's shared front half: login, protection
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
	"time"

	"github.com/johnruge/trace/internal/core/auth"
)

const maxBody = 4 << 10

type Config struct {
	Auth *auth.Auth
	// Origin is the site's own address, such as https://trace.example.
	Origin *url.URL
	Log    *slog.Logger
	// Healthy reports whether the server can do useful work.
	Healthy func(context.Context) error
	// Packs add routes. Everything they add requires login.
	Packs []func(*http.ServeMux)
}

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

	private := http.NewServeMux()
	private.HandleFunc("GET /api/session", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	private.HandleFunc("POST /api/logout", s.logout)
	for _, add := range cfg.Packs {
		add(private)
	}
	private.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		Error(w, http.StatusNotFound, "not_found", "There is nothing here.")
	})

	// Private is the default: only these two routes skip the login check.
	root := http.NewServeMux()
	root.HandleFunc("GET /api/health", s.health)
	root.Handle("POST /api/login", newIPLimiter(5, time.Minute).wrap(http.HandlerFunc(s.login)))
	root.Handle("/", s.requireLogin(private))

	sameSite := http.NewCrossOriginProtection()
	if err := sameSite.AddTrustedOrigin(cfg.Origin.Scheme + "://" + cfg.Origin.Host); err != nil {
		return nil, fmt.Errorf("PUBLIC_ORIGIN: %w", err)
	}
	sameSite.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		Error(w, http.StatusForbidden, "cross_site", "This request came from another site.")
	}))

	var h http.Handler = root
	h = limitBody(h)
	h = sameSite.Handler(h)
	h = newIPLimiter(120, time.Minute).wrap(h)
	return s.logAndRecover(h), nil
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.Healthy(r.Context()); err != nil {
		s.Log.Error("health check failed", "err", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if !Read(w, r, &in) {
		return
	}
	token, err := s.Auth.Login(r.Context(), in.Password)
	if errors.Is(err, auth.ErrWrongPassword) {
		Error(w, http.StatusUnauthorized, "wrong_password", "That password isn't right.")
		return
	}
	if err != nil {
		Internal(w, r, s.Log, err)
		return
	}
	s.setCookie(w, token, int(auth.SessionLife.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cookie); err == nil {
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			Internal(w, r, s.Log, err)
			return
		}
	}
	s.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		if c, err := r.Cookie(s.cookie); err == nil {
			token = c.Value
		}
		ok, err := s.Auth.Valid(r.Context(), token)
		if err != nil {
			Internal(w, r, s.Log, err)
			return
		}
		if !ok {
			Error(w, http.StatusUnauthorized, "login_required", "Please log in.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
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

// logAndRecover logs the outcome of each request, never its body or cookies.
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
		Error(w, http.StatusServiceUnavailable, "stopped", "Stopped.")
		return
	}
	log.Error("request failed", "path", r.URL.Path, "err", err)
	Error(w, http.StatusInternalServerError, "internal", "Something went wrong.")
}
