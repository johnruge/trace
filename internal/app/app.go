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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/johnruge/trace/internal/core/accounts"
	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/stockpack/find"
	"github.com/johnruge/trace/internal/stockpack/sec"
	"github.com/johnruge/trace/internal/store"
)

type Config struct {
	Listen      string
	DatabaseURL string
	Origin      *url.URL
	SECContact  string
	// KeepReady is how many of the largest companies to download ahead of time.
	KeepReady int
	Limits    filings.Limits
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
	// number is for settings with a sensible value already.
	number := func(key string, usual int64) int64 {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			return usual
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || n > 1_000_000 {
			problems = append(problems, fmt.Errorf("%s must be a whole number, up to a million", key))
		}
		return n
	}
	c := Config{
		Listen:      os.Getenv("LISTEN_ADDR"),
		DatabaseURL: need("DATABASE_URL"),
		SECContact:  need("SEC_CONTACT"),
		KeepReady:   int(number("KEEP_READY", 0)),
		Limits: filings.Limits{
			Requests:      number("DAILY_SEC_REQUESTS", 5000),
			Bytes:         number("DAILY_SEC_MB", 2000) << 20,
			DatabaseBytes: number("DATABASE_GB", 10) << 30,
		},
	}
	switch v := os.Getenv("DOWNLOADS"); v {
	case "", "on":
	case "off":
		c.Limits.Off, c.KeepReady = true, 0
	default:
		problems = append(problems, errors.New("DOWNLOADS must be on or off"))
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

// Demo replaces the SEC with an invented one, for tests and the demo server.
type Demo struct {
	SEC http.RoundTripper
	Now func() time.Time
}

// Run serves until ctx is cancelled, then stops cleanly. demo is nil on a real site.
func Run(ctx context.Context, cfg Config, log *slog.Logger, demo *Demo) error {
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	// Work in the background must end before the database closes.
	var background sync.WaitGroup
	defer background.Wait()
	ctx, stop := context.WithCancel(ctx)
	defer stop()

	var transport http.RoundTripper
	now := time.Now
	if demo != nil {
		transport, now = demo.SEC, demo.Now
	}
	client := sec.New(cfg.SECContact, fetch.SharedLimit(db, "sec", sec.Every), transport)
	library := filings.New(ctx, db, client, log, cfg.Limits)
	people := &accounts.Accounts{DB: db}
	handler, err := httpapi.New(httpapi.Config{
		Accounts: people, Origin: cfg.Origin, Log: log, Healthy: db.Ping,
		Packs: []func(*httpapi.Routes){find.New(library, cfg.Origin, log, demo != nil, now).Routes(people)},
	})
	if err != nil {
		return err
	}
	background.Go(func() {
		people.CleanUp(ctx, func(err error) { log.Error("old questions not deleted", "err", err) })
	})
	if cfg.KeepReady > 0 {
		background.Go(func() { library.KeepReady(ctx, cfg.KeepReady) })
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      time.Minute, // a search may wait for downloads
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
		// Tying requests to ctx makes them stop as soon as Ctrl+C is pressed.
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
