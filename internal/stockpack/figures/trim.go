package figures

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrNoFigures means the SEC has no figures for this company that Trace can use,
// as with companies that only file foreign reports.
var ErrNoFigures = errors.New("figures: no tagged figures")

// saved is the shape of the trimmed JSON. Many facts share a filing, so each
// filing is written once and facts point to it by position.
type saved struct {
	CIK     int64               `json:"cik"`
	Filings []savedFiling       `json:"filings"`
	Tags    map[string]savedTag `json:"tags"`
}

type savedFiling struct {
	Accession string `json:"accession"`
	Form      string `json:"form"`
	Filed     string `json:"filed"`
	Year      int    `json:"year,omitempty"` // the fiscal year the filing says it is about
}

type savedTag map[string][]savedFact // by unit

type savedFact struct {
	Start  string `json:"s,omitempty"` // missing for a balance on one day
	End    string `json:"e"`
	Value  string `json:"v"`
	Filing int    `json:"f"`
}

// secFact is one row as the SEC sends it. Its "fy" and "fp" describe the filing,
// not the number, and its "frame" is sometimes a wrong copy, so neither is
// trusted for dates.
type secFact struct {
	Start, End string
	Val        json.Number
	Accn       string
	FY         int
	Form       string
	Filed      string
}

var (
	accessionShape = regexp.MustCompile(`^\d{10}-\d{2}-\d{6}$`)
	// A short exponent only: 1e999999999 would fill the memory.
	numberShape = regexp.MustCompile(`^-?\d{1,30}(\.\d{1,20})?([eE][+-]?\d{1,2})?$`)
)

func usedForm(form string) bool {
	switch form {
	case "10-K", "10-K/A", "10-Q", "10-Q/A":
		return true
	}
	return false
}

// Trim keeps only the facts Trace can use, as JSON small enough to save.
func Trim(companyfacts []byte) ([]byte, error) {
	t := trimmer{
		out:     saved{Tags: map[string]savedTag{}},
		filings: map[string]int{},
		dec:     json.NewDecoder(bytes.NewReader(companyfacts)),
	}
	err := t.object(func(key string) error {
		switch key {
		case "cik":
			return t.cik()
		case "facts":
			return t.object(t.group)
		}
		return t.skip()
	})
	if err != nil {
		return nil, fmt.Errorf("figures: read SEC facts: %w", err)
	}
	if _, err := t.dec.Token(); err != io.EOF {
		return nil, errors.New("figures: read SEC facts: something follows the end")
	}
	if !t.gaap {
		return nil, ErrNoFigures
	}
	if t.out.CIK <= 0 {
		return nil, errors.New("figures: read SEC facts: no company number")
	}
	return json.Marshal(t.out)
}

// trimmer walks the file one tag at a time, so the thousands of facts that
// aren't wanted are never all in memory.
type trimmer struct {
	dec     *json.Decoder
	out     saved
	filings map[string]int // accession to position in out.Filings
	gaap    bool           // a usable us-gaap fact was seen
}

// object calls read for each key; read must consume the value. A null is empty.
func (t *trimmer) object(read func(key string) error) error {
	open, err := t.dec.Token()
	if err != nil || open == nil {
		return err
	}
	if open != json.Delim('{') {
		return errors.New("expected an object")
	}
	for t.dec.More() {
		key, err := t.dec.Token()
		if err != nil {
			return err
		}
		name, ok := key.(string)
		if !ok {
			return errors.New("expected a name")
		}
		if err := read(name); err != nil {
			return err
		}
	}
	_, err = t.dec.Token()
	return err
}

func (t *trimmer) skip() error {
	var unused json.RawMessage
	return t.dec.Decode(&unused)
}

// cik accepts a number or text, because the SEC has sent both.
func (t *trimmer) cik() error {
	var raw json.RawMessage
	if err := t.dec.Decode(&raw); err != nil {
		return err
	}
	cik, err := strconv.ParseInt(strings.Trim(string(raw), `"`), 10, 64)
	if err != nil {
		return errors.New("bad company number")
	}
	t.out.CIK = cik
	return nil
}

func (t *trimmer) group(group string) error {
	if group != "us-gaap" && group != "dei" {
		return t.skip()
	}
	return t.object(func(tag string) error {
		k, wanted := wantedTags[tag]
		if !wanted || (tag == coverShares) != (group == "dei") {
			return t.skip()
		}
		var in struct{ Units map[string][]secFact }
		if err := t.dec.Decode(&in); err != nil {
			return err
		}
		units := savedTag{}
		for unit, facts := range in.Units {
			if !k.fits(unit) {
				continue
			}
			if kept := t.keep(facts, k); len(kept) > 0 {
				units[unit] = kept
			}
		}
		if len(units) > 0 {
			t.out.Tags[tag] = units
			t.gaap = t.gaap || group == "us-gaap"
		}
		return nil
	})
}

// keep drops rows Trace can't use, and copies that only repeat an earlier value:
// each report repeats last year's numbers, and the first report is the best source.
func (t *trimmer) keep(facts []secFact, k kind) []savedFact {
	facts = slices.DeleteFunc(facts, func(f secFact) bool { return !usable(f, k) })
	for i := range facts {
		facts[i].Val = json.Number(plain(string(facts[i].Val)))
	}
	slices.SortFunc(facts, func(a, b secFact) int {
		return cmp.Or(
			cmp.Compare(a.End, b.End), cmp.Compare(a.Start, b.Start),
			cmp.Compare(a.Filed, b.Filed), cmp.Compare(a.Accn, b.Accn),
			// One filing may give 28,095 in a table and 28,100 in a sentence.
			// The exact one goes last, and the last one is kept.
			cmp.Compare(zeros(b.Val), zeros(a.Val)), cmp.Compare(a.Val, b.Val))
	})
	var kept []savedFact
	for i, f := range facts {
		if i+1 < len(facts) {
			next := facts[i+1]
			if next.Accn == f.Accn && next.Start == f.Start && next.End == f.End && next.Filed == f.Filed {
				continue
			}
		}
		if n := len(kept); n > 0 {
			last := kept[n-1]
			if last.Start == f.Start && last.End == f.End && (last.Value == string(f.Val) || rounds(string(f.Val), last.Value)) {
				continue
			}
		}
		kept = append(kept, savedFact{f.Start, f.End, string(f.Val), t.filing(f)})
	}
	return kept
}

func usable(f secFact, k kind) bool {
	if !usedForm(f.Form) || !accessionShape.MatchString(f.Accn) || !numberShape.MatchString(string(f.Val)) {
		return false
	}
	end, ok := parseDay(f.End)
	filed, ok2 := parseDay(f.Filed)
	if !ok || !ok2 || end > filed { // a report can't know the future
		return false
	}
	if k == balance || k == count {
		return f.Start == ""
	}
	start, ok := parseDay(f.Start)
	return ok && start <= end
}

func (t *trimmer) filing(f secFact) int {
	at, ok := t.filings[f.Accn]
	if !ok {
		at = len(t.out.Filings)
		t.filings[f.Accn] = at
		t.out.Filings = append(t.out.Filings, savedFiling{f.Accn, f.Form, f.Filed, f.FY})
	}
	return at
}

// rounds reports whether a is b in whole thousands, millions or billions, as when
// a company starts to report in millions. That isn't a revision. The difference
// must also be tiny, so that a small company's real correction still counts.
func rounds(a, b string) bool {
	places := zeros(json.Number(a)) / 3 * 3
	x, ok := new(big.Rat).SetString(a)
	y, ok2 := new(big.Rat).SetString(b)
	if places == 0 || strings.Contains(a, ".") || !ok || !ok2 {
		return false
	}
	gap := x.Sub(x, y)
	gap.Abs(gap)
	half, _ := new(big.Rat).SetString("5e" + strconv.Itoa(places-1))
	return gap.Cmp(half) <= 0 && gap.Cmp(y.Abs(y).Mul(y, big.NewRat(1, 1000))) <= 0
}

func zeros(n json.Number) int {
	return len(n) - len(strings.TrimRight(string(n), "0"))
}

// plain writes a number that fits numberShape without an exponent or spare zeros.
func plain(number string) string {
	r, ok := new(big.Rat).SetString(number)
	if !ok {
		return number
	}
	return decimal(r)
}

func decimal(r *big.Rat) string {
	digits, _ := r.FloatPrec() // exact, because every value began as a decimal
	return r.FloatString(digits)
}

// day counts days since 1970, which makes the length of a period a subtraction.
type day int

const noDay day = 0

const dayLayout = "2006-01-02"

// parseDay refuses years that can only be typing mistakes.
func parseDay(s string) (day, bool) {
	t, err := time.Parse(dayLayout, s)
	if err != nil || t.Year() < 1980 || t.Year() > 2100 {
		return noDay, false
	}
	return dayOf(t), true
}

func dayOf(t time.Time) day {
	y, m, d := t.Date()
	return day(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
}

func (d day) time() time.Time { return time.Unix(int64(d)*86400, 0).UTC() }
func (d day) String() string  { return d.time().Format(dayLayout) }
func (d day) words() string   { return d.time().Format("2 Jan 2006") }
