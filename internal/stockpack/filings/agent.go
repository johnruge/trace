package filings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/johnruge/trace/internal/core/answers"
	"github.com/johnruge/trace/internal/core/runs"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

// Guide is what a model needs to know about this subject.
const Guide = `The questions are about companies and their stock. The documents are SEC filings: 8-K for news, 10-Q for a quarter, 10-K for a year. The news in an 8-K is often in its press release, an EX-99 document.
You have no share prices. If asked why a stock moved, look for filings from just before that day, and say what the company reported and when. Never say that something made the price move: the reader is told that these are likely causes at most, not proven ones.
Never advise anyone to buy, sell or hold.`

// Prepare works out which company is meant, newest question first, and saves its
// newest filings.
func (s *Service) Prepare(ctx context.Context, questions []string) (answers.Subject, error) {
	co, err := s.which(ctx, questions)
	if err != nil {
		return answers.Subject{}, err
	}
	res, err := s.Lookup(ctx, co.Ticker)
	if err != nil {
		return answers.Subject{}, &runs.Problem{Message: "The filings of " + title(co) + " couldn't be downloaded from the SEC. Please try again later.", Err: err}
	}
	if len(res.Filings) == 0 {
		return answers.Subject{}, &runs.Problem{
			Message: "There are no saved 8-K, 10-Q or 10-K filings for " + title(co) + ", so there is nothing to quote.",
			Err:     fmt.Errorf("no filings, %d failed", len(res.Failed))}
	}
	out := answers.Subject{Title: title(co), Note: "The question is about " + title(co) + ". Its newest filings are saved."}
	if res.NotChecked != "" {
		out.Warning = res.NotChecked + " Only filings saved earlier were searched, so newer ones may be missing."
	} else if n := len(res.Failed); n > 0 {
		out.Warning = fmt.Sprintf("%d of the newest filings couldn't be downloaded, so something may be missing.", n)
	}
	return out, nil
}

func title(co sec.Company) string { return fmt.Sprintf("%s (%s)", co.Name, co.Ticker) }

func (s *Service) which(ctx context.Context, questions []string) (sec.Company, error) {
	list, err := s.companies(ctx)
	if err != nil {
		return sec.Company{}, err
	}
	var unsure []sec.Company
	for _, q := range questions {
		found, sure := sec.Find(list, q)
		if !sure {
			// A follow-up often leaves the company out, so look further back.
			if unsure == nil {
				unsure = found
			}
			continue
		}
		return one(found)
	}
	return one(unsure)
}

func one(found []sec.Company) (sec.Company, error) {
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return sec.Company{}, &runs.Problem{
			Message: "I couldn't tell which company you mean. Please ask again with its ticker, such as $TSLA.",
			Err:     errors.New("no company")}
	}
	var names []string
	for _, co := range found[:min(len(found), 4)] {
		names = append(names, title(co))
	}
	return sec.Company{}, &runs.Problem{
		Message: "Trace looks into one company at a time. Please ask again with a $ before its ticker, such as $TSLA. It found: " + strings.Join(names, ", ") + ".",
		Err:     fmt.Errorf("%d companies", len(found))}
}

// companies is the SEC's list or, when it can't be reached, those looked up before.
func (s *Service) companies(ctx context.Context) ([]sec.Company, error) {
	list, down := s.SEC.Companies(ctx)
	if down == nil || ctx.Err() != nil {
		return list, down
	}
	rows, err := s.DB.Query(ctx, `SELECT cik, unnest(tickers), name FROM companies ORDER BY cik`)
	if err != nil {
		return nil, fmt.Errorf("saved companies: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var co sec.Company
		if err := rows.Scan(&co.CIK, &co.Ticker, &co.Name); err != nil {
			return nil, fmt.Errorf("saved companies: %w", err)
		}
		list = append(list, co)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("saved companies: %w", err)
	}
	if len(list) == 0 {
		return nil, &runs.Problem{Message: "The SEC couldn't be reached, and no filings are saved yet. Please try again later.", Err: down}
	}
	return list, nil
}

// Source loads a saved document for the agent.
func (s *Service) Source(ctx context.Context, id string) (answers.Document, error) {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return answers.Document{}, errNotFound
	}
	d, err := s.Document(ctx, n)
	if err != nil {
		return answers.Document{}, err
	}
	what := d.Form
	if d.Type != d.Form {
		what += ", " + d.Type
	}
	return answers.Document{Title: fmt.Sprintf("%s: %s, filed %s", d.Company, what, d.FilingDate), URL: d.URL, Text: d.Text}, nil
}
