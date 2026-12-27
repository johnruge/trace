// Command devserver runs Trace against an invented SEC, for working on the page
// without the internet. Look up the ticker DEMO. It is never shipped.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/johnruge/trace/internal/app"
	"github.com/johnruge/trace/internal/stockpack/sec/sectest"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := app.FromEnv()
	if err == nil {
		log.Warn("using invented SEC data; try the ticker DEMO")
		err = app.Run(ctx, cfg, log, &sectest.SEC{})
	}
	if err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}
