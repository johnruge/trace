// Command server runs Trace. With no arguments it serves the site.
//
//	server migrate      update the database, as the trace_owner role
//	server healthcheck  ask the running server whether it is well
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/johnruge/trace/internal/app"
	"github.com/johnruge/trace/internal/store"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	if err := run(ctx, log, os.Args[1:]); err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string) error {
	if len(args) == 0 {
		cfg, err := app.FromEnv()
		if err != nil {
			return err
		}
		return app.Run(ctx, cfg, log, nil)
	}
	switch args[0] {
	case "migrate":
		return store.Migrate(ctx, os.Getenv("MIGRATE_DATABASE_URL"))
	case "healthcheck":
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8081/api/health", nil)
		if err != nil {
			return err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNoContent {
			return fmt.Errorf("unhealthy: status %d", res.StatusCode)
		}
		return nil
	}
	return fmt.Errorf("unknown command %q", args[0])
}
