// Package figures finds reported numbers, such as revenue, in the machine-readable
// facts that companies send with their 10-K and 10-Q.
package figures

import "time"

type Figure struct {
	Metric string `json:"metric"` // an ID, such as revenue
	Label  string `json:"label"`
	Tag    string `json:"tag"` // the SEC's own name for it
	// Value is text, so that nobody's software rounds it.
	Value         string   `json:"value"`
	Unit          string   `json:"unit"`
	Period        Span     `json:"period"`
	Basis         string   `json:"basis"`             // reported or calculated
	Formula       string   `json:"formula,omitempty"` // for a calculated figure
	Revised       bool     `json:"revised,omitempty"`
	OriginalValue string   `json:"originalValue,omitempty"`
	Sources       []Source `json:"sources"`
}

type Span struct {
	Start    string `json:"start,omitempty"` // missing for a balance on one day
	End      string `json:"end"`
	Fiscal   string `json:"fiscal,omitempty"`   // by the company's year, such as Q4 2025
	Calendar string `json:"calendar,omitempty"` // by the ordinary year
}

type Source struct {
	Accession string `json:"accession"`
	Form      string `json:"form"`
	Filed     string `json:"filed"`
	SourceURL string `json:"sourceUrl"`
}

// Wanted is the time asked about. The zero value means the newest quarter, or for
// a balance the newest date.
type Wanted struct {
	Year, YearTo, Quarter int
	Fiscal, Calendar      bool
	NewestYear            bool
}

type Answer struct {
	Figures     []Figure
	Note        string // why there is none, or what to be careful about
	Newest      string // the end of the newest reported period, YYYY-MM-DD
	NewestFiled string // when that report was filed
}

// Facts are one company's figures.
type Facts struct{}

// Trim keeps only the facts Trace can use, as JSON small enough to save.
func Trim(companyfacts []byte) ([]byte, error) { return nil, nil }

// Read loads what Trim made.
func Read(trimmed []byte) (*Facts, error) { return nil, nil }

// Answer finds one metric for one time.
func (f *Facts) Answer(metric string, w Wanted, now time.Time) Answer { return Answer{} }
