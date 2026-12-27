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

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/core/answers"
	"github.com/johnruge/trace/internal/core/auth"
	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/core/runs"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/store"
)

const defaultListen = "127.0.0.1:8081"

type Config struct {
	Listen       string
	DatabaseURL  string
	PasswordHash string
	Origin       *url.URL
	SECContact   string
	Model        string // the model's name, or empty if none is set
}

// Demo replaces the outside world with invented parts. It is nil on a real site.
type Demo struct {
	SEC   http.RoundTripper
	Model agent.Model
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
		c.Listen = defaultListen
	}
	if err := checkContact(c.SECContact); err != nil {
		problems = append(problems, err)
	}
	// Only the worker calls the model, so the key never reaches this program.
	if os.Getenv("MODEL_URL") != "" {
		c.Model = need("MODEL_NAME")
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

func checkContact(contact string) error {
	if contact != "" && (!strings.Contains(contact, "@") || strings.ContainsAny(contact, "\r\n")) {
		return errors.New("SEC_CONTACT must include an email address; the SEC requires it")
	}
	return nil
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

// Run serves until ctx is cancelled, then stops cleanly.
func Run(ctx context.Context, cfg Config, log *slog.Logger, demo *Demo) error {
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	a, err := auth.New(db, cfg.PasswordHash)
	if err != nil {
		return err
	}
	ask := &answers.API{DB: db, Log: log, Model: cfg.Model}
	if demo != nil {
		ask.Model, ask.StandIn = "stand-in", true
	}
	handler, err := httpapi.New(httpapi.Config{
		Auth: a, Origin: cfg.Origin, Log: log, Healthy: db.Ping,
		Packs: []func(*http.ServeMux){newPack(db, cfg.SECContact, log, demo).Routes, (&runs.API{DB: db, Log: log}).Routes, ask.Routes},
	})
	if err != nil {
		return err
	}
	return serve(ctx, cfg.Listen, handler, log)
}

func newPack(db *pgxpool.Pool, contact string, log *slog.Logger, demo *Demo) *filings.Service {
	var transport http.RoundTripper
	if demo != nil {
		transport = demo.SEC
	}
	// The site and the worker share one limit, because the SEC counts them together.
	return &filings.Service{DB: db, Log: log, SEC: sec.New(contact, fetch.SharedLimit(db, "sec", sec.Every), transport)}
}

func serve(ctx context.Context, listen string, handler http.Handler, log *slog.Logger) error {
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
	ln, err := net.Listen("tcp", listen)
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
