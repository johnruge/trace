package filings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/core/httpapi"
	"github.com/johnruge/trace/internal/stockpack/figures"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

// Limits protect the SEC, whose rules count everyone's downloads as ours, and the
// disk. They cover what visitors' questions cause, not KeepReady.
type Limits struct {
	Off           bool  // answer from saved filings only
	Requests      int64 // to the SEC each day
	Bytes         int64 // downloaded each day
	DatabaseBytes int64 // stop saving at this size
}

const (
	atOnce    = 2   // downloads for visitors at the same time
	mayWait   = 40  // and how many can be in line
	perHour   = 150 // new downloads for one visitor
	forMember = 4   // times as many with an account
	linePlace = 12  // places in the line for one visitor. A question can need 10.

	// One visitor may use this part of the site's day, so there is some for others.
	guestShare, memberShare = 0.1, 0.25

	// One download is one list, one company's figures, or one filing with its
	// press releases.
	jobRequests = 15
	jobBytes    = 60 << 20
	jobTime     = 90 * time.Second
)

var (
	ErrBusy    = errors.New("too many downloads are waiting")
	ErrVisitor = errors.New("this visitor has used their download allowance")
	ErrOff     = errors.New("downloads are switched off")
	ErrFull    = errors.New("the database has reached its size limit")
	// ErrWaiting means the download carries on, but the caller stopped waiting.
	ErrWaiting = errors.New("the download isn't finished yet")
)

// Visitor is who a download is for.
type Visitor struct {
	Key       string // an address or an account
	Address   string // the same as Key for those without an account
	Member    bool   // has an account
	SavedOnly bool   // may not cause downloads
}

// Job is a download that several visitors may be waiting for.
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
	ctx      context.Context
	slots    chan struct{}
	visitors atomic.Int32 // jobs for visitors, waiting or running
	guests   *httpapi.Limiter
	members  *httpapi.Limiter

	mu      sync.Mutex
	running map[string]*Job
	failed  map[string]failure
	paused  time.Time       // the SEC refused, so don't ask before this
	day     string          // the day that used is about
	used    map[string]*use // by visitor
}

// use is what one visitor has caused today, and has waiting now.
type use struct {
	requests, bytes int64
	waiting         int
}

type failure struct {
	err   error
	until time.Time
}

func newJobs(ctx context.Context) jobs {
	return jobs{ctx: ctx, slots: make(chan struct{}, atOnce), running: map[string]*Job{}, failed: map[string]failure{}, used: map[string]*use{},
		guests: httpapi.NewLimiter(perHour, time.Hour), members: httpapi.NewLimiter(perHour*forMember, time.Hour)}
}

// want starts a download for a visitor, unless one with this name is running or
// failed a short while ago. Joining a running one costs the visitor nothing.
func (l *Library) want(v Visitor, name string, do func(context.Context) error) *Job {
	w := &l.work
	w.mu.Lock()
	defer w.mu.Unlock()
	if j := w.running[name]; j != nil {
		return j
	}
	if f, ok := w.failed[name]; ok && time.Now().Before(f.until) {
		return finished(f.err)
	}
	allowance, share := w.guests, guestShare
	if v.Member {
		allowance, share = w.members, memberShare
	}
	// Someone with several accounts is still one address.
	mine := []*use{l.useOf(v.Key)}
	if v.Address != "" && v.Address != v.Key {
		mine = append(mine, l.useOf(v.Address))
	}
	over := func(u *use) bool {
		return v.Key != siteKey && (float64(u.requests) >= share*float64(l.limits.Requests) || float64(u.bytes) >= share*float64(l.limits.Bytes))
	}
	switch {
	case v.SavedOnly || l.limits.Off:
		return finished(ErrOff)
	case time.Now().Before(w.paused):
		return finished(fetch.ErrRefused)
	case w.visitors.Load() >= mayWait, slices.ContainsFunc(mine, func(u *use) bool { return u.waiting >= linePlace }):
		return finished(ErrBusy)
	case slices.ContainsFunc(mine, over), !allowance.Allow(v.Key), len(mine) > 1 && !allowance.Allow("at "+v.Address):
		return finished(ErrVisitor)
	}
	for _, u := range mine {
		u.waiting++
	}
	j := &Job{done: make(chan struct{})}
	w.running[name] = j
	w.visitors.Add(1)
	go func() {
		w.slots <- struct{}{}
		l.run(j, name, &spending{lib: l, visitors: mine}, do)
		<-w.slots
	}()
	return j
}

// useOf returns what a visitor has used today. The caller holds the lock.
func (l *Library) useOf(key string) *use {
	w := &l.work
	if today := time.Now().UTC().Format(time.DateOnly); w.day != today || len(w.used) > 100_000 {
		w.day = today
		for k, u := range w.used { // those with downloads in the line stay
			if u.requests, u.bytes = 0, 0; u.waiting == 0 {
				delete(w.used, k)
			}
		}
	}
	if w.used[key] == nil {
		w.used[key] = &use{}
	}
	return w.used[key]
}

// ready is want for the background: it does the download now, and leaves
// visitors' allowances alone.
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
	if b.visitors != nil {
		w.visitors.Add(-1)
	}
	for _, u := range b.visitors {
		u.waiting--
	}
	close(j.done)
}

// safely stops a strange file from taking the whole site down.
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

// roomLeft keeps a tenth of the space for KeepReady, so that visitors can't stop
// new filings of the largest companies from being saved.
func (l *Library) roomLeft(ctx context.Context, forVisitor bool) error {
	var size int64
	if err := l.DB.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&size); err != nil {
		return fmt.Errorf("measure database: %w", err)
	}
	limit := l.limits.DatabaseBytes
	if forVisitor {
		limit -= limit / 10
	}
	if size >= limit {
		return ErrFull
	}
	return nil
}

var errJobBudget = errors.New("the filing has too many or too large files")

// spending counts one job, and for visitors also the whole site's day.
type spending struct {
	lib             *Library
	visitors        []*use // empty for KeepReady
	requests, bytes int64
}

func (s *spending) Spend(ctx context.Context) error {
	if s.requests++; s.requests > jobRequests {
		return fmt.Errorf("%w: %w", fetch.ErrBudget, errJobBudget)
	}
	if s.visitors == nil {
		return nil
	}
	s.count(1, 0)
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
	if s.visitors != nil {
		s.count(0, bytes)
		if _, err := s.lib.DB.Exec(ctx, `UPDATE fetch_budget SET bytes = bytes + $1 WHERE day = current_date`, bytes); err != nil {
			return fmt.Errorf("count download: %w", err)
		}
	}
	if s.bytes += bytes; s.bytes > jobBytes {
		return fmt.Errorf("%w: %w", fetch.ErrBudget, errJobBudget)
	}
	return nil
}

func (s *spending) count(requests, bytes int64) {
	s.lib.work.mu.Lock()
	defer s.lib.work.mu.Unlock()
	for _, u := range s.visitors {
		u.requests += requests
		u.bytes += bytes
	}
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
		return "Trace has used up its downloads for today."
	case errors.Is(err, ErrVisitor):
		return "You have used up your downloads for now. Try again in a while."
	case errors.Is(err, ErrBusy):
		return "Many people are asking for downloads. Try again in a minute."
	case errors.Is(err, ErrFull):
		return "Trace has no room for more filings."
	case errors.Is(err, ErrOff):
		return "Trace is showing only saved filings right now."
	}
	return "The download didn't work."
}

func (l *Library) WantList(v Visitor, cik int64) *Job {
	return l.want(v, listName(cik), func(ctx context.Context) error { return l.refreshList(ctx, cik) })
}

func (l *Library) WantFigures(v Visitor, cik int64) *Job {
	return l.want(v, figuresName(cik), func(ctx context.Context) error { return l.refreshFigures(ctx, cik) })
}

func (l *Library) WantFiling(v Visitor, co sec.Company, f sec.Filing) *Job {
	return l.want(v, f.Accession, func(ctx context.Context) error { return l.download(ctx, co, f, true) })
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
