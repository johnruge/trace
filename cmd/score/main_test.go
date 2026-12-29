package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestKeyIsWhole(t *testing.T) {
	var companies []company
	if err := json.Unmarshal(keyFile, &companies); err != nil {
		t.Fatal(err)
	}
	for _, c := range companies {
		for _, q := range c.Quarters {
			if _, err := time.Parse(time.DateOnly, q.End); err != nil || c.Ticker == "" || q.Revenue+q.NetIncome == "" {
				t.Errorf("%s: bad quarter %+v", c.Ticker, q)
			}
		}
		for _, e := range c.Events {
			if ask[e.Topic] == "" || e.Quote == "" || e.Filed == "" {
				t.Errorf("%s: bad event %+v", c.Ticker, e)
			}
		}
	}
	if len(companies) != 36 {
		t.Errorf("%d companies", len(companies))
	}
}

func TestScoring(t *testing.T) {
	got := map[string]score{}
	count := func(subject, _ string, add func(*score)) { s := got[subject]; add(&s); got[subject] = s }
	var r reply
	if err := json.Unmarshal([]byte(`{"results":[
		{"figure":{"metric":"revenue","value":"1000000000"}},{"figure":{"metric":"eps","value":"1.5"}},
		{"filed":"2026-07-01","text":"The board declared a dividend of $0.27 per share, payable soon."}]}`), &r); err != nil {
		t.Fatal(err)
	}
	checkFigures("X", quarter{Revenue: "1000400000", EPS: "1.60", NetIncome: "5"}, r, count)
	checkEvents("X", []event{
		{"dividend", "2026-07-01", "the Board declared a dividend of $0.27 per share"},
		{"dividend", "2026-07-01", "a special dividend of $1.00 per share was declared"},
		{"dividend", "2026-08-01", "the Board declared a dividend of $0.27 per share"},
	}, r, count)
	for subject, want := range map[string]score{"figure: revenue": {right: 1}, "figure: eps": {wrong: 1}, "figure: net_income": {missing: 1}, "news: dividend": {1, 1, 0, 1}} {
		if got[subject] != want {
			t.Errorf("%s: got %+v, want %+v", subject, got[subject], want)
		}
	}
}
