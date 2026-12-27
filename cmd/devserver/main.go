// Command devserver runs Trace against an invented SEC, for working on the page
// without the internet. Look up the ticker DEMO. It is never shipped.
// Like the real server, it answers questions only when run as "devserver worker".
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/johnruge/trace/internal/app"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
	"github.com/johnruge/trace/internal/stockpack/standin"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	log.Warn("using invented SEC data and a stand-in for the model; try the ticker DEMO")
	if err := run(ctx, log, os.Args[1:]); err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, args []string) error {
	demo := &app.Demo{SEC: &sectest.SEC{}, Model: standin.Model{Pause: time.Second}}
	if len(args) > 0 && args[0] == "worker" {
		cfg, err := app.WorkerFromEnv()
		if err != nil {
			return err
		}
		return app.Work(ctx, cfg, log, demo)
	}
	cfg, err := app.FromEnv()
	if err != nil {
		return err
	}
	return app.Run(ctx, cfg, log, demo)
}
