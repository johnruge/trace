// Package filings is Trace's library: it saves what it downloads from the SEC, and
// answers from what is saved.
package filings

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/johnruge/trace/internal/stockpack/figures"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

var ErrNotFound = errors.New("no such document")

type Library struct {
	DB     *pgxpool.Pool
	SEC    *sec.Client
	Log    *slog.Logger
	limits Limits
	work   jobs
	names  companyIndex
}

// New makes a library whose downloads stop when ctx ends. They must outlive the
// request that asked for them, because others may be waiting for the same one.
func New(ctx context.Context, db *pgxpool.Pool, client *sec.Client, log *slog.Logger, limits Limits) *Library {
	return &Library{DB: db, SEC: client, Log: log, limits: limits, work: newJobs(ctx)}
}

// saved reads one of the SEC's lists as it was last saved. ok is false if it
// never was.
func (l *Library) saved(ctx context.Context, name string) (body []byte, checked time.Time, ok bool, err error) {
	err = l.DB.QueryRow(ctx, `SELECT body, checked_at FROM sec_lists WHERE name = $1`, name).Scan(&body, &checked)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, fmt.Errorf("load %s: %w", name, err)
	}
	return body, checked, true, nil
}

func (l *Library) save(ctx context.Context, name string, body []byte) error {
	_, err := l.DB.Exec(ctx, `INSERT INTO sec_lists (name, body) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET body = excluded.body, checked_at = now()`, name, body)
	if err != nil {
		return fmt.Errorf("save %s: %w", name, err)
	}
	return nil
}

func listName(cik int64) string    { return fmt.Sprintf("filings/%d", cik) }
func figuresName(cik int64) string { return fmt.Sprintf("figures/%d", cik) }

// List is a company's filings as last checked. checked is zero if they never were.
func (l *Library) List(ctx context.Context, cik int64) (list sec.List, checked time.Time, err error) {
	body, checked, ok, err := l.saved(ctx, listName(cik))
	if err != nil || !ok {
		return sec.List{}, time.Time{}, err
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return sec.List{}, time.Time{}, fmt.Errorf("read saved filing list: %w", err)
	}
	return list, checked, nil
}

// Figures are a company's reported figures as last checked, or nil.
func (l *Library) Figures(ctx context.Context, cik int64) (*figures.Facts, time.Time, error) {
	body, checked, ok, err := l.saved(ctx, figuresName(cik))
	if err != nil || !ok {
		return nil, time.Time{}, err
	}
	f, err := figures.Read(body)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("read saved figures: %w", err)
	}
	return f, checked, nil
}

// Document is one saved file of a filing.
type Document struct {
	ID   int64
	Type string // such as 10-K or EX-99.1
	Text string
}

// Documents returns the documents of one saved filing. They can be large, so ask
// for one filing at a time. A filing is saved whole or not at all.
func (l *Library) Documents(ctx context.Context, accession string) ([]Document, error) {
	rows, err := l.DB.Query(ctx, `SELECT id, doc_type, body_text FROM documents WHERE accession = $1 ORDER BY id`, accession)
	if err != nil {
		return nil, fmt.Errorf("load filing: %w", err)
	}
	docs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Document])
	if err != nil {
		return nil, fmt.Errorf("load filing: %w", err)
	}
	return docs, nil
}

// Saved returns which of these filings are saved, by accession number.
func (l *Library) Saved(ctx context.Context, filings []sec.Filing) (map[string]bool, error) {
	ids := make([]string, len(filings))
	for i, f := range filings {
		ids[i] = f.Accession
	}
	rows, err := l.DB.Query(ctx, `SELECT accession FROM filings WHERE accession = ANY ($1)`, ids)
	if err != nil {
		return nil, fmt.Errorf("check saved filings: %w", err)
	}
	have := map[string]bool{}
	var acc string
	if _, err := pgx.ForEachRow(rows, []any{&acc}, func() error { have[acc] = true; return nil }); err != nil {
		return nil, fmt.Errorf("check saved filings: %w", err)
	}
	return have, nil
}

// missing returns those of the filings that aren't saved.
func (l *Library) missing(ctx context.Context, filings []sec.Filing) ([]sec.Filing, error) {
	have, err := l.Saved(ctx, filings)
	if err != nil {
		return nil, err
	}
	var out []sec.Filing
	for _, f := range filings {
		if !have[f.Accession] {
			out = append(out, f)
		}
	}
	return out, nil
}

// download gets one filing and saves all of it in one transaction, or nothing.
func (l *Library) download(ctx context.Context, co sec.Company, f sec.Filing, forVisitor bool) error {
	if err := l.roomLeft(ctx, forVisitor); err != nil {
		return err
	}
	docs, accepted, err := l.SEC.Documents(ctx, f)
	if err != nil {
		return err
	}
	date, err := time.Parse(time.DateOnly, f.FilingDate)
	if err != nil {
		return fmt.Errorf("filing date: %w", err)
	}
	items := f.Items
	if items == nil {
		items = []string{} // the column can't be null
	}
	return pgx.BeginFunc(ctx, l.DB, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO companies (cik, name) VALUES ($1, $2)
			ON CONFLICT (cik) DO UPDATE SET name = excluded.name`, co.CIK, co.Name)
		if err != nil {
			return fmt.Errorf("save company: %w", err)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO filings (accession, cik, form, filing_date, accepted_raw, accepted_at, items)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`,
			f.Accession, co.CIK, f.Form, date, f.AcceptedRaw, accepted, items)
		if err != nil {
			return fmt.Errorf("save filing: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil // another program saved it first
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

// Info describes a saved document. The JSON names are part of the public API.
type Info struct {
	ID        int64     `json:"id"`
	CIK       int64     `json:"-"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`
	Form      string    `json:"form"`
	Company   string    `json:"company"`
	Filed     string    `json:"filed"`
	Accession string    `json:"accession"`
	SourceURL string    `json:"sourceUrl"`
	FilingURL string    `json:"filingUrl"`
	SavedAt   time.Time `json:"savedAt"`
	SHA256    string    `json:"sha256"` // of the original file
}

// Text returns most bytes of a document's text from start, or a little less, so
// that no character is cut. at is where it really starts, total how long all of it
// is. Only that part is read from the database, since a whole one can be large.
func (l *Library) Text(ctx context.Context, id int64, start, most int) (i Info, text string, at, total int, err error) {
	start = min(max(start, 0), math.MaxInt32) // the most that the database can count to
	var part []byte
	i, err = l.document(ctx, id, `octet_length(d.body_text),
		substring(convert_to(d.body_text, 'UTF8') from greatest(least($2, octet_length(d.body_text)) - 3, 0) + 1 for $3 + 6)`,
		[]any{start, most}, &total, &part)
	if err != nil {
		return i, "", 0, 0, err
	}
	start = min(start, total)
	from := max(start-3, 0) // where part starts; a character has at most four bytes
	whole := func(n int) int {
		for n > 0 && n < len(part) && !utf8.RuneStart(part[n]) {
			n--
		}
		return n
	}
	a := whole(start - from)
	b := whole(min(a+most, len(part)))
	return i, string(part[a:b]), from + a, total, nil
}

// Original returns a document's file as the SEC sent it, and all of its text.
func (l *Library) Original(ctx context.Context, id int64) (i Info, text string, content []byte, err error) {
	i, err = l.document(ctx, id, `d.body_text, d.content`, nil, &text, &content)
	return i, text, content, err
}

// document reads what a document is, and these columns of it. They are never made
// from anything a visitor sent.
func (l *Library) document(ctx context.Context, id int64, columns string, args []any, into ...any) (i Info, err error) {
	var date time.Time
	var sum []byte
	var f sec.Filing
	err = l.DB.QueryRow(ctx, `SELECT d.id, d.name, d.doc_type, f.form, f.filing_date, f.accession, f.cik, c.name, d.url,
			d.sha256, d.fetched_at, `+columns+`
		FROM documents d JOIN filings f USING (accession) JOIN companies c USING (cik) WHERE d.id = $1`, append([]any{id}, args...)...).
		Scan(append([]any{&i.ID, &i.Name, &i.Type, &i.Form, &date, &f.Accession, &f.CIK, &i.Company, &i.SourceURL, &sum, &i.SavedAt}, into...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, ErrNotFound
	}
	if err != nil {
		return i, fmt.Errorf("load document: %w", err)
	}
	i.CIK, i.Filed, i.Accession, i.FilingURL = f.CIK, date.Format(time.DateOnly), f.Accession, f.IndexURL()
	i.SHA256 = fmt.Sprintf("%x", sum)
	return i, nil
}

// MainDocuments returns the number of each saved filing's main document.
func (l *Library) MainDocuments(ctx context.Context, accessions []string) (map[string]int64, error) {
	rows, err := l.DB.Query(ctx, `SELECT accession, min(id) FROM documents WHERE accession = ANY ($1) GROUP BY accession`, accessions)
	if err != nil {
		return nil, fmt.Errorf("find saved filings: %w", err)
	}
	out := map[string]int64{}
	var acc string
	var id int64
	if _, err := pgx.ForEachRow(rows, []any{&acc, &id}, func() error { out[acc] = id; return nil }); err != nil {
		return nil, fmt.Errorf("find saved filings: %w", err)
	}
	return out, nil
}
