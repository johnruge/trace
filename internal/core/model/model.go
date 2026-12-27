// Package model talks to a language model over the OpenAI chat format, which most
// hosted and local servers speak. Every call is paid for from a limit.
//
// This is separate from package fetch on purpose: a local model has a private
// address, which evidence must never be fetched from.
package model

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/runs"
)

const (
	maxOutput   = 8000 // tokens, including any the model spends thinking
	maxResponse = 4 << 20
	maxAttempts = 3
	maxWait     = 30 * time.Second
	// Any number works, as long as nothing else in this database locks it.
	spendingLock = 7_406_001
)

// Config says which model to use and what it may spend. Money is in US dollars.
type Config struct {
	URL  string // such as https://api.example.com/v1
	Name string
	Key  string // empty for most local models
	// Prices are for a million tokens. They are zero for a local model.
	InputPrice, OutputPrice float64
	RunLimit, DayLimit      float64
	// Guide adds a subject's own rules to every prompt.
	Guide string
}

// Check reports every problem with the settings.
func (c Config) Check() error {
	var problems []error
	add := func(format string, args ...any) { problems = append(problems, fmt.Errorf(format, args...)) }
	if err := checkURL(c.URL); err != nil {
		problems = append(problems, err)
	}
	if c.Name == "" {
		add("MODEL_NAME is not set")
	}
	if strings.ContainsAny(c.Key, "\r\n") {
		add("MODEL_KEY must be one line")
	}
	money := func(name string, v float64, zero bool) {
		if math.IsNaN(v) || v < 0 || v > 1e6 || !zero && v == 0 {
			add("%s must be an amount in dollars%s", name, map[bool]string{false: ", more than 0"}[zero])
		}
	}
	money("MODEL_INPUT_PRICE", c.InputPrice, true)
	money("MODEL_OUTPUT_PRICE", c.OutputPrice, true)
	money("MODEL_RUN_LIMIT", c.RunLimit, false)
	money("MODEL_DAY_LIMIT", c.DayLimit, false)
	return errors.Join(problems...)
}

// checkURL allows plain http only to this machine or network. Anywhere else, the
// key and the questions could be read on the way.
func checkURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("MODEL_URL must look like https://api.example.com/v1") // never repeat it: it could hold a key
	}
	if u.Scheme == "https" || u.Scheme == "http" && near(u.Hostname()) {
		return nil
	}
	return errors.New("MODEL_URL must use https, except for a model on this machine or network")
}

func near(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	// A name without a dot is another container, such as "ollama".
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local")
}

type Client struct {
	cfg  Config
	db   *pgxpool.Pool
	log  *slog.Logger
	http *http.Client
	wait func(context.Context, time.Duration) error
	// Newer OpenAI models want the output limit under another name.
	newName atomic.Bool
}

func New(cfg Config, db *pgxpool.Pool, log *slog.Logger) (*Client, error) {
	if err := cfg.Check(); err != nil {
		return nil, err
	}
	return &Client{cfg: cfg, db: db, log: log, wait: wait, http: &http.Client{
		Transport: &http.Transport{TLSHandshakeTimeout: 10 * time.Second, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute},
		// Following one could send the key and the question somewhere else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func wait(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type reply struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		Input  int64 `json:"prompt_tokens"`
		Output int64 `json:"completion_tokens"`
	} `json:"usage"`
}

// refused reports whether the server turned the call down without doing it. After
// others, such as 504 from something in between, the model may have worked and
// been paid, so what was set aside stays and the call isn't repeated.
func refused(code int) bool { return code < 500 || code == http.StatusServiceUnavailable }

// statusError is an answer other than 200. No connection at all counts as 502.
type statusError struct {
	code   int
	detail string // from the server; only for the log
	after  time.Duration
	unsent bool // there was no connection
}

func (e *statusError) Error() string {
	return fmt.Sprintf("the model's server answered %d (%s)", e.code, e.detail)
}

// ask makes one paid call, trying again if the server is busy. job names the call
// in the records.
func (c *Client) ask(ctx context.Context, run int64, job string, messages []message) (string, error) {
	for attempt := 1; ; attempt++ {
		text, err := c.once(ctx, run, job, messages)
		if err == nil {
			return text, nil
		}
		var status *statusError
		if !errors.As(err, &status) {
			var p *runs.Problem
			if errors.As(err, &p) || ctx.Err() != nil {
				return "", err
			}
			// The call may have been paid for, so trying again could pay twice.
			return "", &runs.Problem{Message: "The model's server couldn't be reached, or its answer couldn't be read.", Err: err}
		}
		switch {
		case status.code == http.StatusBadRequest && strings.Contains(status.detail, "max_completion_tokens") && c.newName.CompareAndSwap(false, true):
			continue
		case status.code == http.StatusUnauthorized || status.code == http.StatusForbidden:
			return "", &runs.Problem{Message: "The model's server refused the key. Check MODEL_KEY.", Err: err}
		case status.code == http.StatusPaymentRequired:
			return "", &runs.Problem{Message: "The model's server says the account has no money left.", Err: err}
		case status.code != http.StatusTooManyRequests && status.code < 500:
			return "", &runs.Problem{Message: "The model's server didn't accept the request. Check MODEL_URL and MODEL_NAME.", Err: err}
		case !refused(status.code) && !status.unsent:
			return "", &runs.Problem{Message: "The model's server had a problem. Please ask again later.", Err: err}
		case attempt >= maxAttempts:
			return "", &runs.Problem{Message: "The model's server is too busy or down. Please ask again later.", Err: err}
		}
		pause := time.Duration(attempt*attempt) * 2 * time.Second
		if err := c.wait(ctx, min(max(pause, status.after), maxWait)); err != nil {
			return "", err
		}
	}
}

func (c *Client) once(ctx context.Context, run int64, job string, messages []message) (string, error) {
	limitName := "max_tokens"
	if c.newName.Load() {
		limitName = "max_completion_tokens"
	}
	body, err := json.Marshal(map[string]any{"model": c.cfg.Name, "messages": messages, limitName: maxOutput})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.cfg.URL, "/")+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.cfg.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.Key)
	}

	call, err := c.reserve(ctx, run, job, c.most(len(body)))
	if err != nil {
		return "", err
	}
	start := time.Now()
	res, err := c.http.Do(req)
	var dial *net.OpError
	if errors.As(err, &dial) && dial.Op == "dial" {
		c.settle(ctx, call, 0, nil, nil, time.Since(start)) // nothing was sent
		return "", &statusError{code: http.StatusBadGateway, detail: err.Error(), unsent: true}
	}
	if err != nil {
		return "", err // what was reserved stays: the call may have been paid for
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	took := time.Since(start)
	if res.StatusCode != http.StatusOK {
		if refused(res.StatusCode) {
			c.settle(ctx, call, 0, nil, nil, took)
		}
		after, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return "", &statusError{code: res.StatusCode, detail: c.detail(res.StatusCode, raw), after: time.Duration(min(max(after, 0), 60)) * time.Second}
	}
	if err != nil {
		return "", err
	}
	if len(raw) > maxResponse {
		return "", errors.New("the model's answer is too large")
	}
	var out reply
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", errors.New("the model's server didn't answer in the OpenAI format")
	}
	if u := out.Usage; u != nil && u.Input >= 0 && u.Output >= 0 {
		c.settle(ctx, call, c.cost(u.Input, u.Output), &u.Input, &u.Output, took)
	}
	if len(out.Choices) == 0 {
		return "", errors.New("the model's server sent no answer")
	}
	if out.Choices[0].FinishReason == "length" {
		return "", errCutOff
	}
	return out.Choices[0].Message.Content, nil
}

var errCutOff = &runs.Problem{Message: "The model's answer was too long and got cut off.", Err: errors.New("finish_reason is length")}

// detail is the server's own explanation, for the log. Some servers repeat part of
// a wrong key, so nothing is kept from those answers.
func (c *Client) detail(code int, raw []byte) string {
	var in struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if code == http.StatusUnauthorized || code == http.StatusForbidden || json.Unmarshal(raw, &in) != nil {
		return ""
	}
	text := in.Error.Message
	if c.cfg.Key != "" {
		text = strings.ReplaceAll(text, c.cfg.Key, "[key]")
	}
	return text[:min(len(text), 300)]
}

// cost is in millionths of a dollar, which is also what one token costs when a
// million cost one dollar.
func (c *Client) cost(input, output int64) int64 {
	return int64(math.Ceil(float64(input)*c.cfg.InputPrice + float64(output)*c.cfg.OutputPrice))
}

// most is the most a call could cost. English has about four bytes in a token;
// two leaves room for numbers and other languages.
func (c *Client) most(bytes int) int64 { return c.cost(int64(bytes/2), maxOutput) }

// reserve sets money aside for a call, or refuses. All workers share the limits.
func (c *Client) reserve(ctx context.Context, run int64, job string, most int64) (id int64, err error) {
	err = pgx.BeginFunc(ctx, c.db, func(tx pgx.Tx) error {
		// One at a time, or two workers could both spend the last dollar.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, spendingLock); err != nil {
			return err
		}
		var inRun, inDay int64
		err := tx.QueryRow(ctx, `SELECT
			coalesce((SELECT sum(cost_microdollars) FROM model_calls WHERE run_id = $1), 0)::bigint,
			coalesce((SELECT sum(cost_microdollars) FROM model_calls WHERE made_at > now() - interval '24 hours'), 0)::bigint`, run).
			Scan(&inRun, &inDay)
		if err != nil {
			return err
		}
		over := func(spent int64, limit float64) error {
			if float64(spent+most) <= limit*1e6 {
				return nil
			}
			return fmt.Errorf("spent $%.4f, the next call could cost $%.4f, and the limit is $%.2f", float64(spent)/1e6, float64(most)/1e6, limit)
		}
		if err := over(inDay, c.cfg.DayLimit); err != nil {
			return &runs.Problem{Message: "Trace has reached its spending limit for 24 hours. Please ask again later.", Err: err}
		}
		if err := over(inRun, c.cfg.RunLimit); err != nil {
			return &runs.Problem{Message: "This question reached the spending limit for one question.", Err: err}
		}
		return tx.QueryRow(ctx, `INSERT INTO model_calls (run_id, job, model, cost_microdollars) VALUES ($1, $2, $3, $4) RETURNING id`,
			run, job, c.cfg.Name, most).Scan(&id)
	})
	var p *runs.Problem
	if err != nil && !errors.As(err, &p) {
		err = fmt.Errorf("check spending: %w", err)
	}
	return id, err
}

// settle records what a call really cost. If that fails, the higher amount set
// aside for it stays.
func (c *Client) settle(ctx context.Context, call, cost int64, input, output *int64, took time.Duration) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, err := c.db.Exec(ctx, `UPDATE model_calls SET cost_microdollars = $2, input_tokens = $3, output_tokens = $4, took_ms = $5 WHERE id = $1`,
		call, cost, input, output, took.Milliseconds())
	if err != nil {
		c.log.Error("model call cost not saved", "call", call, "err", err)
	}
}
