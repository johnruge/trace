// Package moves works out which filings could explain a day's price move.
//
// It only checks timing: a filing nobody had seen yet can't have moved the
// price. Being in time doesn't prove that a filing was the reason.
package moves

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/johnruge/trace/internal/stockpack/sec"
)

var (
	ErrNoPrice    = errors.New("no price for that day")
	ErrNoPrevious = errors.New("no price for the trading day before")
)

// Day is one trading day. Close must be adjusted for splits, or a split looks
// like a crash.
type Day struct {
	Date  string // YYYY-MM-DD
	Close float64
}

// Filing is what the timing rules need to know about one.
type Filing struct {
	Accession  string     `json:"accession"`
	Form       string     `json:"form"`
	FilingDate string     `json:"filingDate"`
	AcceptedAt *time.Time `json:"acceptedAt"` // null if unknown
	Items      []string   `json:"items"`
}

type Move struct {
	From, To Day
	Percent  float64 // from one close to the next: -5 means it fell 5%
	InTime   []Candidate
	// Unknown holds filings from around that day with no accepted time, so
	// nobody can say whether they were in time.
	Unknown []Filing
}

type Candidate struct {
	Filing Filing
	// BeforeOpen is false if the filing came out during trading. It then can't
	// explain what the price did earlier that day.
	BeforeOpen bool
}

// Explain measures the move on date and picks the filings that came out after
// the previous close and before that day's close. Days must be in order, oldest
// first, with none missing: they also tell us when the market was closed.
func Explain(days []Day, date string, all []Filing) (Move, error) {
	at := -1
	for i, d := range days {
		if _, err := time.Parse(time.DateOnly, d.Date); err != nil {
			return Move{}, fmt.Errorf("price date: %w", err)
		}
		if i > 0 && d.Date <= days[i-1].Date {
			return Move{}, fmt.Errorf("prices are out of order at %s", d.Date)
		}
		if !(d.Close > 0) || math.IsInf(d.Close, 1) {
			return Move{}, fmt.Errorf("bad price on %s: %v", d.Date, d.Close)
		}
		if d.Date == date {
			at = i
		}
	}
	if at < 0 {
		return Move{}, ErrNoPrice
	}
	if at == 0 {
		return Move{}, ErrNoPrevious
	}

	from, to := days[at-1], days[at]
	m := Move{From: from, To: to, Percent: (to.Close/from.Close - 1) * 100}
	start, end := closing(from.Date), closing(to.Date)
	open := clock(to.Date, 9, 30)
	for _, f := range all {
		switch {
		case f.AcceptedAt == nil:
			if f.FilingDate >= from.Date && f.FilingDate <= to.Date {
				m.Unknown = append(m.Unknown, f)
			}
		case !f.AcceptedAt.Before(start) && f.AcceptedAt.Before(end):
			m.InTime = append(m.InTime, Candidate{Filing: f, BeforeOpen: f.AcceptedAt.Before(open)})
		}
	}
	return m, nil
}

// closing is when trading ended: 4 pm, or 1 pm on the market's three short days.
// In years when one of those days is a full holiday, it has no price, so it never
// gets here.
func closing(date string) time.Time {
	t := clock(date, 16, 0)
	_, month, day := t.Date()
	afterThanksgiving := month == time.November && t.Weekday() == time.Friday && day >= 23 && day <= 29
	if afterThanksgiving || month == time.July && day == 3 || month == time.December && day == 24 {
		return clock(date, 13, 0)
	}
	return t
}

// clock is a New York time on a date that Explain has already checked.
func clock(date string, hour, minute int) time.Time {
	d, _ := time.Parse(time.DateOnly, date)
	return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, sec.NewYork)
}
