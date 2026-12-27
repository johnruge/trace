// Package app reads settings, connects the parts, and runs the web server.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/johnruge/trace/internal/core/auth"
	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/core/runs"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/store"
)

type Config struct {
	Listen       string
	DatabaseURL  string
	PasswordHash string
	Origin       *url.URL
	SECContact   string
}

// FromEnv reads settings and reports every problem at once.
func FromEnv() (Config, error) {
	var problems []error
	need := func(key string) string {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			problems = append(problems, fmt.Errorf("%s is not set", key))
		}
		return v
	}
	c := Config{
		Listen:       os.Getenv("LISTEN_ADDR"),
		DatabaseURL:  need("DATABASE_URL"),
		PasswordHash: need("ADMIN_PASSWORD_HASH"),
		SECContact:   need("SEC_CONTACT"),
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8081"
	}
	if c.SECContact != "" && (!strings.Contains(c.SECContact, "@") || strings.ContainsAny(c.SECContact, "\r\n")) {
		problems = append(problems, errors.New("SEC_CONTACT must include an email address; the SEC requires it"))
	}
	if raw := need("PUBLIC_ORIGIN"); raw != "" {
		u, err := parseOrigin(raw)
		if err != nil {
			problems = append(problems, err)
		}
		c.Origin = u
	}
	return c, errors.Join(problems...)
}

func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("PUBLIC_ORIGIN must look like https://trace.example")
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return nil, errors.New("PUBLIC_ORIGIN must use https, except on localhost")
	}
	return u, nil
}

// Run serves until ctx is cancelled, then stops cleanly. secTransport is nil
// except in the demo server, which passes a fake SEC.
func Run(ctx context.Context, cfg Config, log *slog.Logger, secTransport http.RoundTripper) error {
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	a, err := auth.New(db, cfg.PasswordHash)
	if err != nil {
		return err
	}
	secLimit := fetch.SharedLimit(db, "sec", sec.Every)
	pack := &filings.Service{DB: db, SEC: sec.New(cfg.SECContact, secLimit, secTransport), Log: log}
	handler, err := httpapi.New(httpapi.Config{
		Auth: a, Origin: cfg.Origin, Log: log, Healthy: db.Ping,
		Packs: []func(*http.ServeMux){pack.Routes, (&runs.API{DB: db, Log: log}).Routes},
	})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      4 * time.Minute, // a first lookup downloads many files
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
		// Tying requests to ctx makes downloads stop as soon as Ctrl+C is pressed.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	log.Info("listening", "addr", ln.Addr().String())
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("stopping")
	grace, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(grace)
}
