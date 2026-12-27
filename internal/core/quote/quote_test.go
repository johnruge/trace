package quote

import "testing"

func TestFind(t *testing.T) {
	for name, tc := range map[string]struct{ text, quote, want string }{
		"exact":                     {"Sales fell. Costs rose.", "Costs rose.", "Costs rose."},
		"across lines and spacing":  {"Revenue\u00a0fell\n\nin May", " Revenue fell  in May\n", "Revenue\u00a0fell\n\nin May"},
		"straight for curly quotes": {"“It’s weak,” he said", `"It's weak," he said`, "“It’s weak,” he said"},
		"other hyphens":             {"a loss of −5 to –6", "a loss of -5 to -6", "a loss of −5 to –6"},
		"invisible characters":      {"The fore\u00adcast\u200b fell", "forecast fell", "fore\u00adcast\u200b fell"},
		"ends on a long character":  {"He said “no” twice", `said "no"`, "said “no”"},
		"accents":                   {"Nestlé’s café closed", "café closed", "café closed"},
		"later whole-word match":    {"unprofitable, then profitable again", "profitable", "profitable"},
		"beside an em dash":         {"Demand—which fell—matters", "which fell", "which fell"},
		"before a footnote number":  {"We cut sales.5 Costs rose", "We cut sales.", "We cut sales."},
		"in ordinary brackets":      {"Sales (5 stores) fell", "5 stores", "5 stores"},
		"loss with its brackets":    {"Net $ (5.2 ) million", "$ (5.2 ) million", "$ (5.2 ) million"},
		"starts with a minus":       {"margin −5% (-$6)", "-$6", "-$6"},
		"starts with a point":       {"rose .5%", ".5%", ".5%"},
		"loss after its label":      {"Net income (5.2)", "Net income (5.2)", "Net income (5.2)"},
		"after a spaced dash":       {"Fees - $5 million", "5 million", "5 million"},
		"whole fraction":            {"a rate of 1/2%", "1/2%", "1/2%"},
	} {
		start, end, ok := Find(tc.text, tc.quote)
		if !ok || tc.text[start:end] != tc.want {
			t.Errorf("%s: got %q, %v; want %q", name, tc.text[start:end], ok, tc.want)
		}
	}
}

func TestFindRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ text, quote string }{
		"empty":                      {"Sales fell", ""},
		"nothing visible":            {"Sales fell", " \n\u200b"},
		"changed word":               {"Sales may fall", "Sales will fall"},
		"changed number":             {"Sales fell 5%", "Sales fell 6%"},
		"changed capitals":           {"in May sales", "in may sales"},
		"words left out":             {"Sales did not fall", "Sales did fall"},
		"words left out with dots":   {"Sales did not fall", "Sales did ... fall"},
		"start of word missing":      {"an unprofitable year", "profitable year"},
		"end of word missing":        {"sales increased", "sales increase"},
		"accent missing":             {"cafe\u0301 sales", "cafe"},
		"before a hyphen missing":    {"non-recurring costs", "recurring costs"},
		"after a hyphen missing":     {"a long-term loan", "a long"},
		"n't missing":                {"We can’t pay", "We can"},
		"start of number missing":    {"rose 15%", "5%"},
		"thousands missing":          {"sold 21,000 cars", "000 cars"},
		"end of number missing":      {"sold 1,000,000", "sold 1,000"},
		"decimals missing":           {"rose 4.1%", "rose 4"},
		"decimals cut after dot":     {"rose 4.1%", "rose 4."},
		"whole part missing":         {"rose 4.5%", ".5%"},
		"decimal point missing":      {"rose .5%", "5%"},
		"minus missing":              {"margin −5%", "5%"},
		"minus before $ missing":     {"net -$5 million", "$5 million"},
		"loss brackets missing":      {"Net income (5.2)", "5.2"},
		"loss brackets in own cells": {"Net income $ ( 5.2 )", "5.2"},
		"loss brackets before $":     {"Net income ($5.2) million", "$5.2"},
		"minus and $ missing":        {"net -$5 million", "5 million"},
		"minus and spaced $ missing": {"net −$ 5 million", "5 million"},
		"minus before US$ missing":   {"net -US$5 million", "US$5 million"},
		"minus and US missing":       {"net -US$5 million", "$5 million"},
		"loss brackets before US$":   {"Net income (US$5.2)", "$5.2"},
		"top of fraction missing":    {"a rate of 1/2%", "2%"},
		"bottom of fraction missing": {"a rate of 1/2%", "a rate of 1"},
		"half missing":               {"a rate of 5½%", "a rate of 5"},
		"whole before half missing":  {"a rate of 5½%", "½%"},
		"ratio cut":                  {"a 1:10 split", "10 split"},
	} {
		if start, end, ok := Find(tc.text, tc.quote); ok {
			t.Errorf("%s: found %q", name, tc.text[start:end])
		}
	}
}
