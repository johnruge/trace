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
}

// Lookup downloads any of the company's recent filings we don't have, then
// returns the saved ones. Each filing is saved whole or not at all, so stopping
// halfway is safe and asking again carries on from there.
func (s *Service) Lookup(ctx context.Context, ticker string) (Result, error) {
	co, err := s.SEC.Company(ctx, ticker)
	if err != nil {
		return Result{}, err
	}
	recent, err := s.SEC.Recent(ctx, co.CIK, perLookup)
	if err != nil {
		return Result{}, err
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
