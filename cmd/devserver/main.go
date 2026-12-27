// Command devserver runs Trace against an invented SEC, for working on the page
// without the internet. Ask about the company DEMO. It is never shipped.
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
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg, err := app.FromEnv()
	if err == nil {
		log.Warn("using invented SEC data; ask about DEMO")
		err = app.Run(ctx, cfg, log, &app.Demo{SEC: &sectest.SEC{Today: time.Now()}, Now: time.Now})
	}
	if err != nil {
		log.Error("stopped", "err", err)
		os.Exit(1)
	}
}
