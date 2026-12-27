package filings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/johnruge/trace/internal/core/agent"
	"github.com/johnruge/trace/internal/stockpack/sec"
)

// Together these keep each result well under what the agent loop will show.
const (
	maxListed   = 20
	maxPassages = 8
	passageSize = 1500 // bytes
	maxWords    = 20
)

// Tools lets the agent read filings that are already saved. They never download
// a filing.
func (s *Service) Tools() []agent.Tool {
	return []agent.Tool{
		{
			Name: "list_filings",
			About: "Lists a company's saved SEC filings, newest first, with the number of each document. " +
				"Input: a ticker, such as TSLA.",
			Use: s.listFilings,
		},
		{
			Name: "search_document",
			About: "Shows the parts of one saved document that best match some words. " +
				"Input: the document's number, then up to 20 words, such as: 12 revenue forecast. " +
				"A word also finds longer words that start with it, so resign finds resigned. Numbers match only whole numbers. " +
				"With only a number, it shows the start of the document. " +
				"To quote a document, use its number as the source.",
			Use: s.searchDocument,
		},
	}
}

func (s *Service) listFilings(ctx context.Context, input string) (agent.Result, error) {
	ticker, ok := sec.CleanTicker(input)
	if !ok {
		return shown("%q is not a ticker.", input)
	}
	co, err := s.SEC.Company(ctx, ticker)
	if errors.Is(err, sec.ErrUnknownTicker) {
		return shown("No company uses the ticker %s.", ticker)
	}
	if err != nil {
		return agent.Result{}, err
	}
	rows, err := s.DB.Query(ctx, `SELECT accession FROM filings WHERE cik = $1
		ORDER BY filing_date DESC, accession DESC LIMIT $2`, co.CIK, maxListed+1)
	if err != nil {
		return agent.Result{}, fmt.Errorf("list filings: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return agent.Result{}, fmt.Errorf("list filings: %w", err)
	}
	if len(ids) == 0 {
		return shown("No filings are saved for %s (%s).", co.Name, ticker)
	}
	more := len(ids) > maxListed
	ids = ids[:min(len(ids), maxListed)]
	saved, err := s.load(ctx, ids)
	if err != nil {
		return agent.Result{}, err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Saved filings of %s (%s), newest first:\n", co.Name, ticker)
	for _, id := range ids {
		f := saved[id]
		fmt.Fprintf(&b, "\n%s filed %s", f.Form, f.FilingDate)
		if len(f.Items) > 0 {
			fmt.Fprintf(&b, ", items %s", strings.Join(f.Items, ", "))
		}
		b.WriteByte('\n')
		for _, d := range f.Documents {
			fmt.Fprintf(&b, "- document %d: %s, %s\n", d.ID, d.Type, d.Name)
		}
	}
	if more {
		b.WriteString("\nOlder filings are saved too, but not listed.\n")
	}
	return agent.Result{Shown: b.String()}, nil
}

func (s *Service) searchDocument(ctx context.Context, input string) (agent.Result, error) {
	number, query, _ := strings.Cut(strings.TrimSpace(input), " ")
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil {
		return shown("The input must start with a document number from list_filings.")
	}
	d, err := s.Document(ctx, id)
	if errors.Is(err, errNotFound) {
		return shown("There is no document %d.", id)
	}
	if err != nil {
		return agent.Result{}, err
	}

	if d.Text == "" {
		return shown("Document %d has no text. It may hold only pictures.", id)
	}

	all := split(d.Text)
	var picked []int
	about := "The start of the document"
	if strings.TrimSpace(query) == "" {
		for i := range min(len(all), maxPassages) {
			picked = append(picked, i)
		}
	} else {
		var matches int
		if picked, matches = best(all, query); matches == 0 {
			return shown("Nothing in document %d matches those words. Other words may work.", id)
		}
		about = fmt.Sprintf("The best %d of %d matching parts, in the document's order", len(picked), matches)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Document %d: %s in the %s that %s filed on %s\n%s:\n", id, d.Type, d.Form, d.Company, d.FilingDate, about)
	for _, i := range picked {
		fmt.Fprintf(&b, "\n[Part %d of %d]\n%s\n", i+1, len(all), all[i])
	}
	return agent.Result{
		Shown:   b.String(),
		Sources: []agent.Source{{ID: strconv.FormatInt(id, 10), Text: d.Text}},
	}, nil
}

// shown answers the model without giving it anything to quote.
func shown(format string, args ...any) (agent.Result, error) {
	return agent.Result{Shown: fmt.Sprintf(format, args...)}, nil
}

// split cuts a text into parts of at most passageSize bytes: between lines where
// it can, otherwise between words, and never through a character.
func split(text string) []string {
	var parts []string
	for text = strings.TrimSpace(text); len(text) > passageSize; text = strings.TrimSpace(text) {
		end := strings.LastIndexByte(text[:passageSize+1], '\n')
		if end <= 0 {
			end = strings.LastIndexByte(text[:passageSize+1], ' ')
		}
		if end <= 0 {
			for end = passageSize; !utf8.RuneStart(text[end]); {
				end--
			}
		}
		parts = append(parts, strings.TrimSpace(text[:end]))
		text = text[end:]
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}

// best returns the parts that match the query best, in the document's order, and
// how many match at all. A part scores for each different word it has, and rare
// words score more, so "the" hardly counts.
func best(parts []string, query string) (picked []int, matches int) {
	var wanted []string
	for _, w := range words(possessive.ReplaceAllString(query, " ")) {
		if !slices.Contains(wanted, w) && len(wanted) < maxWords {
			wanted = append(wanted, w)
		}
	}
	has := make([][]bool, len(parts)) // has[i][j]: part i has wanted word j
	found := make([]int, len(wanted)) // how many parts have each word
	for i, p := range parts {
		has[i] = make([]bool, len(wanted))
		in := words(p)
		for j, w := range wanted {
			if slices.ContainsFunc(in, func(s string) bool { return fits(s, w) }) {
				has[i][j] = true
				found[j]++
			}
		}
	}
	scores := make([]float64, len(parts))
	for i := range parts {
		for j := range wanted {
			if has[i][j] {
				scores[i] += math.Log(1 + float64(len(parts))/float64(found[j]))
			}
		}
		if scores[i] > 0 {
			picked = append(picked, i)
		}
	}
	matches = len(picked)
	// Stable, so equal scores keep the document's order.
	slices.SortStableFunc(picked, func(a, b int) int { return cmp.Compare(scores[b], scores[a]) })
	picked = picked[:min(len(picked), maxPassages)]
	slices.Sort(picked)
	return picked, matches
}

// possessive is the end of "Tesla's". Alone, the s would match almost every part.
var possessive = regexp.MustCompile(`(?i)['’]s\b`)

// fits reports whether a document's word is, or starts with, the wanted one. A
// number must be the same: 20 is not 2025.
func fits(word, wanted string) bool {
	return word == wanted || !unicode.IsDigit(rune(wanted[0])) && strings.HasPrefix(word, wanted)
}

func words(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}
