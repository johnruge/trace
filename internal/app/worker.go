package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/core/answers"
	"github.com/johnruge/trace/internal/core/model"
	"github.com/johnruge/trace/internal/core/runs"
	"github.com/johnruge/trace/internal/stockpack/filings"
	"github.com/johnruge/trace/internal/store"
)

type WorkerConfig struct {
	Listen      string // for the health check only
	DatabaseURL string
	SECContact  string
	Model       *model.Config // nil if no model is set
}

// WorkerFromEnv reads the worker's settings and reports every problem at once.
func WorkerFromEnv() (WorkerConfig, error) {
	var problems []error
	c := WorkerConfig{Listen: os.Getenv("LISTEN_ADDR"), DatabaseURL: os.Getenv("DATABASE_URL"), SECContact: strings.TrimSpace(os.Getenv("SEC_CONTACT"))}
	if c.Listen == "" {
		c.Listen = defaultListen
	}
	if c.DatabaseURL == "" {
		problems = append(problems, errors.New("DATABASE_URL is not set"))
	}
	if c.SECContact == "" {
		problems = append(problems, errors.New("SEC_CONTACT is not set"))
	}
	if err := checkContact(c.SECContact); err != nil {
		problems = append(problems, err)
	}
	if os.Getenv("MODEL_URL") != "" {
		dollars := func(key string) float64 {
			raw := strings.TrimPrefix(strings.TrimSpace(os.Getenv(key)), "$")
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				problems = append(problems, fmt.Errorf("%s must be an amount in dollars, such as 0.50", key))
			}
			return v
		}
		c.Model = &model.Config{
			URL: strings.TrimSpace(os.Getenv("MODEL_URL")), Name: strings.TrimSpace(os.Getenv("MODEL_NAME")),
			Key:        strings.TrimSpace(os.Getenv("MODEL_KEY")),
			InputPrice: dollars("MODEL_INPUT_PRICE"), OutputPrice: dollars("MODEL_OUTPUT_PRICE"),
			RunLimit: dollars("MODEL_RUN_LIMIT"), DayLimit: dollars("MODEL_DAY_LIMIT"),
			Guide: filings.Guide,
		}
		if len(problems) == 0 {
			problems = append(problems, c.Model.Check())
		}
	}
	return c, errors.Join(problems...)
}

// Work answers questions from the queue until ctx is cancelled.
func Work(ctx context.Context, cfg WorkerConfig, log *slog.Logger, demo *Demo) error {
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	var pick func(*runs.Run) agent.Model
	switch {
	case demo != nil:
		pick = func(*runs.Run) agent.Model { return demo.Model }
	case cfg.Model != nil:
		client, err := model.New(*cfg.Model, db, log)
		if err != nil {
			return err
		}
		pick = client.For
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	health := http.NewServeMux()
	health.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		if err := db.Ping(r.Context()); err != nil {
			log.Error("health check failed", "err", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	served := make(chan error, 1)
	go func() {
		served <- serve(ctx, cfg.Listen, health, log)
		stop() // without its health check, the worker would look dead
	}()

	if pick == nil {
		log.Info("no model is set, so there is nothing to do")
		<-ctx.Done()
	} else {
		pack := newPack(db, cfg.SECContact, log, demo)
		a := &answers.Answerer{DB: db, Model: pick, Tools: pack.Tools(), Load: pack.Source, Prepare: pack.Prepare}
		(&runs.Worker{DB: db, Log: log, Do: a.Do}).Work(ctx)
	}
	return <-served
}
