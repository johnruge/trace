package filings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

const (
	companiesName = "companies"
	companiesLife = 24 * time.Hour
	siteKey       = "site" // for what everyone needs, so nobody's share is used

	// Fresh is how long a company's filing list is used before asking the SEC again.
	Fresh = time.Hour
)

type companyIndex struct {
	mu      sync.Mutex
	index   *sec.Index
	all     []sec.Company
	checked time.Time
	looked  time.Time // when the database was last asked for a newer one
}

// Companies are all the companies Trace can find. An old list is better than
// none, so it is used while a new one downloads, or if that fails.
func (l *Library) Companies(ctx context.Context) (*sec.Index, error) {
	ix, _, err := l.companies(ctx)
	return ix, err
}

func (l *Library) companies(ctx context.Context) (*sec.Index, []sec.Company, error) {
	n := &l.names
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.index == nil {
		if err := l.loadCompanies(ctx); err != nil {
			return nil, nil, err
		}
	}
	if n.index == nil { // never downloaded: this once, everyone has to wait
		job := l.wantCompanies()
		n.mu.Unlock() // so that each waits only as long as they want to
		err := job.Wait(ctx)
		n.mu.Lock()
		if err != nil {
			return nil, nil, err
		}
		if n.index == nil {
			if err := l.loadCompanies(ctx); err != nil {
				return nil, nil, err
			}
		}
	} else if time.Since(n.checked) > companiesLife && time.Since(n.looked) > time.Minute {
		n.looked = time.Now()
		if err := l.loadCompanies(ctx); err != nil {
			l.Log.Warn("newer company list not loaded", "err", err)
		}
		if time.Since(n.checked) > companiesLife {
			l.wantCompanies() // and look for it again in a minute
		}
	}
	if n.index == nil {
		return nil, nil, errors.New("there is no company list")
	}
	return n.index, n.all, nil
}

func (l *Library) wantCompanies() *Job {
	return l.want(Visitor{Key: siteKey}, companiesName, func(ctx context.Context) error {
		all, err := l.SEC.Companies(ctx)
		if err != nil {
			return err
		}
		body, err := json.Marshal(all)
		if err != nil {
			return err
		}
		return l.save(ctx, companiesName, body)
	})
}

// loadCompanies reads the saved list, if there is one. The caller holds the lock.
func (l *Library) loadCompanies(ctx context.Context) error {
	body, checked, ok, err := l.saved(ctx, companiesName)
	if err != nil || !ok {
		return err
	}
	var all []sec.Company
	if err := json.Unmarshal(body, &all); err != nil {
		return fmt.Errorf("read saved company list: %w", err)
	}
	l.names.all, l.names.index, l.names.checked = all, sec.NewIndex(all), checked
	return nil
}

// KeepReady downloads what people will most likely ask about, before they ask:
// the figures and newest filings of the n largest companies. Then it looks for new
// ones every hour. It gives way whenever a visitor needs a download.
func (l *Library) KeepReady(ctx context.Context, n int) {
	for ctx.Err() == nil {
		began := time.Now()
		if err := l.round(ctx, n); err != nil && ctx.Err() == nil {
			l.Log.Warn("keeping filings ready was cut short", "err", err)
		} else if ctx.Err() == nil {
			l.Log.Info("filings are ready", "companies", n, "took", time.Since(began).Round(time.Second).String())
		}
		sleep(ctx, max(time.Minute*10, Fresh-5*time.Minute-time.Since(began)))
	}
}

// round goes once through the companies, the largest first.
func (l *Library) round(ctx context.Context, n int) error {
	_, all, err := l.companies(ctx)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, co := range all {
		if len(seen) >= n {
			break
		}
		if seen[co.CIK] { // another class of the same company's shares
			continue
		}
		seen[co.CIK] = true
		if err := l.readyCompany(ctx, co); err != nil {
			return err
		}
	}
	return nil
}

// readyCompany returns an error only if going on makes no sense.
func (l *Library) readyCompany(ctx context.Context, co sec.Company) error {
	step := func(name string, do func(context.Context) error) error {
		for l.work.visitors.Load() > 0 && ctx.Err() == nil {
			sleep(ctx, 200*time.Millisecond)
		}
		err := l.ready(name, do)
		if errors.Is(err, fetch.ErrRefused) || errors.Is(err, ErrFull) || ctx.Err() != nil {
			return err
		}
		return nil // one bad file shouldn't stop the rest
	}
	list, checked, err := l.List(ctx, co.CIK)
	if err != nil {
		return err
	}
	if time.Since(checked) > Fresh-10*time.Minute {
		if err := step(listName(co.CIK), func(ctx context.Context) error { return l.refreshList(ctx, co.CIK) }); err != nil {
			return err
		}
		if list, _, err = l.List(ctx, co.CIK); err != nil {
			return err
		}
	}
	missing, err := l.missing(ctx, likely(list, time.Now()))
	if err != nil {
		return err
	}
	for _, f := range missing {
		if err := step(f.Accession, func(ctx context.Context) error { return l.download(ctx, co, f, false) }); err != nil {
			return err
		}
	}
	_, figuresChecked, err := l.Figures(ctx, co.CIK)
	if err != nil {
		return err
	}
	if FiguresAreOld(list, figuresChecked) {
		return step(figuresName(co.CIK), func(ctx context.Context) error { return l.refreshFigures(ctx, co.CIK) })
	}
	return nil
}

// FiguresAreOld reports whether a 10-Q or 10-K came out after the figures were
// read. A filing has only a date here, so its whole day counts, checked hourly.
func FiguresAreOld(list sec.List, checked time.Time) bool {
	if checked.IsZero() {
		return true
	}
	for _, f := range list.Filings {
		if strings.HasPrefix(f.Form, "10-") {
			return f.FilingDate >= checked.In(sec.NewYork).Format(time.DateOnly) && time.Since(checked) > Fresh
		}
	}
	return false
}

// likely are the filings most questions are about: the newest annual report, three
// quarterly ones, and the news of the last half year.
func likely(list sec.List, now time.Time) []sec.Filing {
	since := now.AddDate(0, 0, -180).Format(time.DateOnly)
	left := map[string]int{"10-K": 1, "10-Q": 3, "8-K": 15}
	var out []sec.Filing
	for _, f := range list.Filings {
		if left[f.Form] > 0 && (f.Form != "8-K" || f.FilingDate >= since) {
			left[f.Form]--
			out = append(out, f)
		}
	}
	return out
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-time.After(d):
	case <-ctx.Done():
	}
}
