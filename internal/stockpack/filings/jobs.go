package filings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/figures"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

// Limits protect the SEC, and the owner's disk, from an agent that never stops asking.
// Those on downloads cover what questions cause, not KeepReady.
type Limits struct {
	Off           bool  // answer from saved filings only
	Requests      int64 // to the SEC each day
	Bytes         int64 // downloaded each day
	DatabaseBytes int64 // stop saving at this size
}

const (
	atOnce  = 2  // downloads for questions at the same time
	mayWait = 40 // and how many can be in line. A question can need 10.

	// One download is one list, one company's figures, or one filing with its
	// press releases.
	jobRequests = 15
	jobBytes    = 60 << 20
	jobTime     = 90 * time.Second
)

var (
	ErrBusy = errors.New("too many downloads are waiting")
	ErrOff  = errors.New("downloads are switched off")
	ErrFull = errors.New("the database has reached its size limit")
	// ErrWaiting means the download carries on, but the caller stopped waiting.
	ErrWaiting = errors.New("the download isn't finished yet")
)

// Job is a download that several questions may be waiting for.
type Job struct {
	done chan struct{}
	err  error
}

// Wait returns how the job went, or ErrWaiting if ctx ends first.
func (j *Job) Wait(ctx context.Context) error {
	select {
	case <-j.done:
		return j.err
	case <-ctx.Done():
		return ErrWaiting
	}
}

func finished(err error) *Job {
	j := &Job{done: make(chan struct{}), err: err}
	close(j.done)
	return j
}

type jobs struct {
	ctx   context.Context
	slots chan struct{}
	asked atomic.Int32 // jobs for questions, waiting or running

	mu      sync.Mutex
	running map[string]*Job
	failed  map[string]failure
	paused  time.Time // the SEC refused, so don't ask before this
}

type failure struct {
	err   error
	until time.Time
}

func newJobs(ctx context.Context) jobs {
	return jobs{ctx: ctx, slots: make(chan struct{}, atOnce), running: map[string]*Job{}, failed: map[string]failure{}}
}

// want starts a download for a question, unless one with this name is running or
// failed a short while ago. With savedOnly it may join one, but not start one.
func (l *Library) want(savedOnly bool, name string, do func(context.Context) error) *Job {
	w := &l.work
	w.mu.Lock()
	defer w.mu.Unlock()
	if j := w.running[name]; j != nil {
		return j
	}
	if f, ok := w.failed[name]; ok && time.Now().Before(f.until) {
		return finished(f.err)
	}
	switch {
	case savedOnly || l.limits.Off:
		return finished(ErrOff)
	case time.Now().Before(w.paused):
		return finished(fetch.ErrRefused)
	case w.asked.Load() >= mayWait:
		return finished(ErrBusy)
	}
	j := &Job{done: make(chan struct{})}
	w.running[name] = j
	w.asked.Add(1)
	go func() {
		w.slots <- struct{}{}
		l.run(j, name, &spending{lib: l, asked: true}, do)
		<-w.slots
	}()
	return j
}

// ready is want for the background: it does the download now, and doesn't count
// towards the day's limits.
func (l *Library) ready(name string, do func(context.Context) error) error {
	w := &l.work
	w.mu.Lock()
	j := w.running[name]
	if f, ok := w.failed[name]; j == nil && ok && time.Now().Before(f.until) {
		w.mu.Unlock()
		return f.err
	}
	if j != nil {
		w.mu.Unlock()
		return j.Wait(w.ctx)
	}
	j = &Job{done: make(chan struct{})}
	w.running[name] = j
	w.mu.Unlock()
	l.run(j, name, &spending{lib: l}, do)
	return j.err
}

func (l *Library) run(j *Job, name string, b *spending, do func(context.Context) error) {
	w := &l.work
	ctx, cancel := context.WithTimeout(fetch.WithBudget(w.ctx, b), jobTime)
	defer cancel()
	j.err = l.safely(ctx, do)
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.running, name)
	delete(w.failed, name)
	if errors.Is(j.err, fetch.ErrRefused) {
		w.paused = time.Now().Add(time.Minute)
	}
	if wait := retryAfter(j.err); wait > 0 {
		l.Log.Warn("download failed", "name", name, "err", j.err)
		if len(w.failed) >= 10_000 {
			clear(w.failed) // forgetting only means trying again
		}
		w.failed[name] = failure{j.err, time.Now().Add(wait)}
	}
	// Leave the line before saying it's done, so that whoever waited can ask again.
	if b.asked {
		w.asked.Add(-1)
	}
	close(j.done)
}

// safely stops a strange file from taking the whole server down.
func (l *Library) safely(ctx context.Context, do func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return do(ctx)
}

// retryAfter is how long to remember a failure. Zero is for those that are not
// about this file: trying another moment may work.
func retryAfter(err error) time.Duration {
	switch {
	case errors.Is(err, errJobBudget): // before ErrBudget, which it also is
		return 24 * time.Hour
	case err == nil, errors.Is(err, context.Canceled), errors.Is(err, fetch.ErrRefused), errors.Is(err, fetch.ErrBudget), errors.Is(err, ErrFull):
		return 0
	case errors.Is(err, fetch.ErrTooLarge), errors.Is(err, fetch.ErrNotFound), errors.Is(err, figures.ErrNoFigures):
		return 24 * time.Hour
	}
	return 10 * time.Minute
}

func (l *Library) roomLeft(ctx context.Context) error {
	var size int64
	if err := l.DB.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&size); err != nil {
		return fmt.Errorf("measure database: %w", err)
	}
	if size >= l.limits.DatabaseBytes {
		return ErrFull
	}
	return nil
}

var errJobBudget = errors.New("the filing has too many or too large files")

// spending counts one job, and for questions also the day.
type spending struct {
	lib             *Library
	asked           bool // for a question, not KeepReady
	requests, bytes int64
}

func (s *spending) Spend(ctx context.Context) error {
	if s.requests++; s.requests > jobRequests {
		return fmt.Errorf("%w: %w", fetch.ErrBudget, errJobBudget)
	}
	if !s.asked {
		return nil
	}
	// In the database, so that a restart doesn't start the day again.
	tag, err := s.lib.DB.Exec(ctx, `INSERT INTO fetch_budget AS b (day, requests) VALUES (current_date, 1)
		ON CONFLICT (day) DO UPDATE SET requests = b.requests + 1 WHERE b.requests < $1 AND b.bytes < $2`,
		s.lib.limits.Requests, s.lib.limits.Bytes)
	if err != nil {
		return fmt.Errorf("count request: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fetch.ErrBudget
	}
	return nil
}

func (s *spending) Received(ctx context.Context, bytes int64) error {
	if s.asked {
		if _, err := s.lib.DB.Exec(ctx, `UPDATE fetch_budget SET bytes = bytes + $1 WHERE day = current_date`, bytes); err != nil {
			return fmt.Errorf("count download: %w", err)
		}
	}
	if s.bytes += bytes; s.bytes > jobBytes {
		return fmt.Errorf("%w: %w", fetch.ErrBudget, errJobBudget)
	}
	return nil
}

// TooLarge reports whether a filing will never be saved, because of its size.
func TooLarge(err error) bool {
	return errors.Is(err, errJobBudget) || errors.Is(err, fetch.ErrTooLarge)
}

// Reason explains a failed download to a person.
func Reason(err error) string {
	switch {
	case errors.Is(err, fetch.ErrRefused):
		return "The SEC is refusing requests for now."
	case TooLarge(err):
		return "It is too large."
	case errors.Is(err, fetch.ErrNotFound):
		return "The SEC says it is missing."
	case errors.Is(err, fetch.ErrBudget):
		return "Trace has used up its downloads for today. DAILY_SEC_REQUESTS and DAILY_SEC_MB in .env set how many."
	case errors.Is(err, ErrBusy):
		return "Many downloads are waiting. Try again in a minute."
	case errors.Is(err, ErrFull):
		return "Trace has reached its size limit, which is DATABASE_GB in .env."
	case errors.Is(err, ErrOff):
		return "Trace is showing only saved filings right now."
	}
	return "The download didn't work."
}

func (l *Library) WantList(savedOnly bool, cik int64) *Job {
	return l.want(savedOnly, listName(cik), func(ctx context.Context) error { return l.refreshList(ctx, cik) })
}

func (l *Library) WantFigures(savedOnly bool, cik int64) *Job {
	return l.want(savedOnly, figuresName(cik), func(ctx context.Context) error { return l.refreshFigures(ctx, cik) })
}

func (l *Library) WantFiling(savedOnly bool, co sec.Company, f sec.Filing) *Job {
	return l.want(savedOnly, f.Accession, func(ctx context.Context) error { return l.download(ctx, co, f) })
}

func (l *Library) refreshList(ctx context.Context, cik int64) error {
	list, err := l.SEC.List(ctx, cik)
	if err != nil {
		return err
	}
	body, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return l.save(ctx, listName(cik), body)
}

func (l *Library) refreshFigures(ctx context.Context, cik int64) error {
	raw, err := l.SEC.Figures(ctx, cik)
	if err != nil {
		return err
	}
	body, err := figures.Trim(raw)
	if err != nil {
		return err
	}
	return l.save(ctx, figuresName(cik), body)
}
