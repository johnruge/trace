// Package filings saves SEC filings and serves them to the chat page.
package filings

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/core/fetch"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

const (
	perLookup = 10
	parallel  = 3 // keeps the rate limit busy while large files download
)

var errNotFound = errors.New("no such document")

type Service struct {
	DB  *pgxpool.Pool
	SEC *sec.Client
	Log *slog.Logger
}

type DocumentInfo struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type FilingInfo struct {
	Accession  string         `json:"accession"`
	Form       string         `json:"form"`
	FilingDate string         `json:"filingDate"`
	AcceptedAt *time.Time     `json:"acceptedAt"` // null if saved before Trace recorded it
	Items      []string       `json:"items"`
	SourceURL  string         `json:"sourceUrl"`
	Documents  []DocumentInfo `json:"documents"`
}

type Failure struct {
	Form       string `json:"form"`
	FilingDate string `json:"filingDate"`
	SourceURL  string `json:"sourceUrl"`
	Reason     string `json:"reason"`
}

type Result struct {
	Company  sec.Company  `json:"company"`
	Filings  []FilingInfo `json:"filings"`
	NewCount int          `json:"newCount"`
	Failed   []Failure    `json:"failed"`
	// NotChecked says why newer filings couldn't be looked for. Usually empty.
	NotChecked string `json:"notChecked,omitempty"`
}

// Lookup downloads any of the company's recent filings we don't have, then
// returns the saved ones. Each filing is saved whole or not at all, so stopping
// halfway is safe and asking again carries on from there.
//
// If the SEC can't be reached, it returns the saved filings and says so.
func (s *Service) Lookup(ctx context.Context, ticker string) (Result, error) {
	co, down, err := s.company(ctx, ticker)
	if err != nil {
		return Result{}, err
	}
	var recent []sec.Filing
	if down == nil {
		recent, down = s.SEC.Recent(ctx, co.CIK, perLookup)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if down != nil {
		return s.savedOnly(ctx, co, down)
	}
	ids := make([]string, len(recent))
	for i, f := range recent {
		ids[i] = f.Accession
	}
	saved, err := s.load(ctx, ids)
	if err != nil {
		return Result{}, err
	}

	res := Result{Company: co, Filings: []FilingInfo{}, Failed: []Failure{}}
	errs := make([]error, len(recent))
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, f := range recent {
		if _, ok := saved[f.Accession]; ok {
			continue
		}
		res.NewCount++
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			errs[i] = s.download(ctx, co, f)
		})
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}

	if res.NewCount > 0 {
		if saved, err = s.load(ctx, ids); err != nil {
			return Result{}, err
		}
	}
	if err := s.remember(ctx, co); err != nil {
		return Result{}, err
	}
	for i, f := range recent {
		if info, ok := saved[f.Accession]; ok {
			res.Filings = append(res.Filings, info)
			continue
		}
		res.NewCount--
		s.Log.Warn("filing not saved", "accession", f.Accession, "err", errs[i])
		res.Failed = append(res.Failed, Failure{f.Form, f.FilingDate, f.IndexURL(), reason(errs[i])})
	}
	return res, nil
}

// company finds a company in the SEC's list or, when the list can't be reached,
// among those looked up before. Then down says what went wrong with the SEC.
func (s *Service) company(ctx context.Context, ticker string) (co sec.Company, down, err error) {
	co, err = s.SEC.Company(ctx, ticker)
	if err == nil || errors.Is(err, sec.ErrUnknownTicker) || ctx.Err() != nil {
		return co, nil, err
	}
	co.Ticker = ticker
	dbErr := s.DB.QueryRow(ctx, `SELECT cik, name FROM companies WHERE $1 = ANY (tickers)`, ticker).Scan(&co.CIK, &co.Name)
	if errors.Is(dbErr, pgx.ErrNoRows) {
		return co, nil, err
	}
	if dbErr != nil {
		return co, nil, fmt.Errorf("find saved company: %w", dbErr)
	}
	return co, err, nil
}

// savedOnly is the answer when the SEC can't be reached. With nothing saved, that
// is just an error.
func (s *Service) savedOnly(ctx context.Context, co sec.Company, down error) (Result, error) {
	ids, err := s.newest(ctx, co.CIK, perLookup)
	if err != nil {
		return Result{}, err
	}
	if len(ids) == 0 {
		return Result{}, down
	}
	s.Log.Warn("showing saved filings only", "cik", co.CIK, "err", down)
	saved, err := s.load(ctx, ids)
	if err != nil {
		return Result{}, err
	}
	res := Result{Company: co, Failed: []Failure{}, NotChecked: "The SEC couldn't be reached."}
	if errors.Is(down, fetch.ErrRefused) {
		res.NotChecked = reason(down)
	}
	for _, id := range ids {
		res.Filings = append(res.Filings, saved[id])
	}
	return res, nil
}

// newest lists a company's saved filings, newest first.
func (s *Service) newest(ctx context.Context, cik int64, limit int) ([]string, error) {
	rows, err := s.DB.Query(ctx, `SELECT accession FROM filings WHERE cik = $1
		ORDER BY filing_date DESC, accession DESC LIMIT $2`, cik, limit)
	if err != nil {
		return nil, fmt.Errorf("list filings: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list filings: %w", err)
	}
	return ids, nil
}

// remember saves which company uses a ticker. A ticker can move to another
// company, so it is taken away from any other.
func (s *Service) remember(ctx context.Context, co sec.Company) error {
	_, err := s.DB.Exec(ctx, `UPDATE companies
		SET tickers = CASE WHEN cik = $1 THEN array_append(tickers, $2) ELSE array_remove(tickers, $2) END
		WHERE (cik = $1) <> ($2 = ANY (tickers))`, co.CIK, co.Ticker)
	if err != nil {
		return fmt.Errorf("save ticker: %w", err)
	}
	return nil
}

func reason(err error) string {
	switch {
	case errors.Is(err, fetch.ErrRefused):
		return "The SEC is refusing requests for now."
	case errors.Is(err, fetch.ErrTooLarge):
		return "The file is too large."
	case errors.Is(err, fetch.ErrNotFound):
		return "The SEC says the file is missing."
	}
	return "The download didn't work."
}

func (s *Service) download(ctx context.Context, co sec.Company, f sec.Filing) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	docs, accepted, err := s.SEC.Documents(ctx, f)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO companies (cik, name) VALUES ($1, $2)
			ON CONFLICT (cik) DO UPDATE SET name = excluded.name`, co.CIK, co.Name)
		if err != nil {
			return fmt.Errorf("save company: %w", err)
		}
		date, err := time.Parse(time.DateOnly, f.FilingDate)
		if err != nil {
			return fmt.Errorf("filing date: %w", err)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO filings (accession, cik, form, filing_date, accepted_raw, accepted_at, items)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
			f.Accession, co.CIK, f.Form, date, f.AcceptedRaw, accepted, f.Items)
		if err != nil {
			return fmt.Errorf("save filing: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil // another request saved it first
		}
		for _, d := range docs {
			sum := sha256.Sum256(d.Content)
			_, err := tx.Exec(ctx, `INSERT INTO documents (accession, name, doc_type, url, content, sha256, body_text)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				f.Accession, d.Name, d.Type, d.URL, d.Content, sum[:], d.Text)
			if err != nil {
				return fmt.Errorf("save document: %w", err)
			}
		}
		return nil
	})
}

func (s *Service) load(ctx context.Context, accessions []string) (map[string]FilingInfo, error) {
	rows, err := s.DB.Query(ctx, `
		SELECT f.accession, f.cik, f.form, f.filing_date, f.accepted_at, f.items, d.id, d.name, d.doc_type
		FROM filings f JOIN documents d USING (accession)
		WHERE f.accession = ANY ($1) ORDER BY d.id`, accessions)
	if err != nil {
		return nil, fmt.Errorf("load filings: %w", err)
	}
	defer rows.Close()
	out := map[string]FilingInfo{}
	for rows.Next() {
		var f sec.Filing
		var date time.Time
		var accepted *time.Time
		var d DocumentInfo
		if err := rows.Scan(&f.Accession, &f.CIK, &f.Form, &date, &accepted, &f.Items, &d.ID, &d.Name, &d.Type); err != nil {
			return nil, fmt.Errorf("load filings: %w", err)
		}
		info, ok := out[f.Accession]
		if !ok {
			info = FilingInfo{Accession: f.Accession, Form: f.Form, FilingDate: date.Format(time.DateOnly),
				AcceptedAt: accepted, Items: f.Items, SourceURL: f.IndexURL()}
		}
		info.Documents = append(info.Documents, d)
		out[f.Accession] = info
	}
	return out, rows.Err()
}

type DocumentText struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	Form       string    `json:"form"`
	FilingDate string    `json:"filingDate"`
	Company    string    `json:"company"`
	URL        string    `json:"url"`
	SHA256     string    `json:"sha256"`
	FetchedAt  time.Time `json:"fetchedAt"`
	Text       string    `json:"text"`
}

func (s *Service) Document(ctx context.Context, id int64) (DocumentText, error) {
	var d DocumentText
	var date time.Time
	var sum []byte
	err := s.DB.QueryRow(ctx, `
		SELECT d.id, d.name, d.doc_type, f.form, f.filing_date, c.name, d.url, d.sha256, d.fetched_at, d.body_text
		FROM documents d JOIN filings f USING (accession) JOIN companies c USING (cik)
		WHERE d.id = $1`, id).
		Scan(&d.ID, &d.Name, &d.Type, &d.Form, &date, &d.Company, &d.URL, &sum, &d.FetchedAt, &d.Text)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, errNotFound
	}
	if err != nil {
		return d, fmt.Errorf("load document: %w", err)
	}
	d.FilingDate = date.Format(time.DateOnly)
	d.SHA256 = fmt.Sprintf("%x", sum)
	return d, nil
}
