// Package ask reads a question by rules: which company, what about, and when.
package ask

import (
	"time"

	"github.com/johnruge/trace/internal/stockpack/sec"
)

// Question is what the rules made of someone's words. If Code is set, the
// question can't be searched and Message says why.
type Question struct {
	Company *sec.Company
	Topic   string // an ID from the topics package
	Figure  string // an ID from the figures package
	Form    string // 8-K, 10-Q or 10-K
	Item    string // an 8-K section number
	Words   []string
	Period  *Period // nil means the newest
	Why     bool    // asked why a price moved: show filings from around then
	Notes   []string

	Code        string
	Message     string
	Suggestions []Suggestion
}

type Period struct {
	From  string `json:"from,omitempty"` // YYYY-MM-DD
	To    string `json:"to,omitempty"`
	Basis string `json:"basis"` // filed, or covers: the time the report is about
	Label string `json:"label"` // such as "filed since 28 Sep 2026"

	// For figures, whose quarters follow the company's own year.
	Year      int  `json:"year,omitempty"`
	YearTo    int  `json:"yearTo,omitempty"` // set for a range of years
	Quarter   int  `json:"quarter,omitempty"`
	Fiscal    bool `json:"fiscal,omitempty"`    // "fiscal" or "FY" was typed
	Calendar  bool `json:"calendar,omitempty"`  // "calendar" was typed
	Newest    bool `json:"newest,omitempty"`    // the newest reported quarter or year, not fixed dates
	WholeYear bool `json:"wholeYear,omitempty"` // with Newest: a year, not a quarter
	Recent    bool `json:"recent,omitempty"`    // came from a loose word such as "recently"
}

type Suggestion struct {
	Label string `json:"label"`
	Q     string `json:"q"`
}

// Given are filters sent separately. They win over what the question says.
type Given struct{ Company, Form, From, To string }

// Read never repeats the question in its messages, so a link can't put words in
// Trace's mouth.
func Read(ix *sec.Index, question string, given Given, now time.Time) Question {
	return Question{}
}
