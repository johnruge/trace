package app

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/johnruge/trace/internal/store/storetest"
)

func setAll(t *testing.T, settings map[string]string) {
	for _, k := range []string{"LISTEN_ADDR", "DATABASE_URL", "SEC_CONTACT", "MODEL_URL", "MODEL_NAME", "MODEL_KEY",
		"MODEL_INPUT_PRICE", "MODEL_OUTPUT_PRICE", "MODEL_RUN_LIMIT", "MODEL_DAY_LIMIT"} {
		t.Setenv(k, settings[k])
	}
}

func TestWorkerSettings(t *testing.T) {
	good := map[string]string{"DATABASE_URL": "x", "SEC_CONTACT": "a@example.invalid"}
	setAll(t, good)
	if c, err := WorkerFromEnv(); err != nil || c.Model != nil {
		t.Errorf("without a model: %+v, %v", c.Model, err)
	}
	for k, v := range map[string]string{"MODEL_URL": "https://api.example.com/v1", "MODEL_NAME": "m", "MODEL_KEY": "test-only",
		"MODEL_INPUT_PRICE": "3", "MODEL_OUTPUT_PRICE": "0", "MODEL_RUN_LIMIT": "$0.50", "MODEL_DAY_LIMIT": "2"} {
		good[k] = v
	}
	setAll(t, good)
	if c, err := WorkerFromEnv(); err != nil || c.Model == nil || c.Model.RunLimit != 0.5 || c.Model.Guide == "" {
		t.Errorf("with a model: %+v, %v", c.Model, err)
	}
	// A model without limits must not start.
	for _, k := range []string{"DATABASE_URL", "SEC_CONTACT", "MODEL_NAME", "MODEL_INPUT_PRICE", "MODEL_RUN_LIMIT", "MODEL_DAY_LIMIT"} {
		setAll(t, good)
		t.Setenv(k, "")
		if _, err := WorkerFromEnv(); err == nil || !strings.Contains(err.Error(), k) || strings.Contains(err.Error(), "test-only") {
			t.Errorf("without %s: %v", k, err)
		}
	}
}

func TestWorkerWithoutAModelWaits(t *testing.T) {
	t.Parallel()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	logs, w := io.Pipe()
	cfg := WorkerConfig{Listen: "127.0.0.1:0", DatabaseURL: storetest.New(t).Config().ConnString(), SECContact: "a@example.invalid"}
	done := make(chan error, 1)
	go func() {
		done <- Work(ctx, cfg, slog.New(slog.NewTextHandler(w, nil)), nil)
		w.Close()
	}()
	for lines := bufio.NewScanner(logs); lines.Scan(); {
		if strings.Contains(lines.Text(), "no model is set") {
			stop()
		}
	}
	if err := <-done; err != nil || ctx.Err() == nil {
		t.Errorf("stopped early or badly: %v", err)
	}
}

func TestWorkerStopsWithoutItsHealthCheck(t *testing.T) {
	t.Parallel()
	cfg := WorkerConfig{Listen: "nowhere", DatabaseURL: storetest.New(t).Config().ConnString()}
	if err := Work(t.Context(), cfg, slog.New(slog.DiscardHandler), nil); err == nil {
		t.Error("no error")
	}
}
