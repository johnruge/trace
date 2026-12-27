package sec

import (
	"fmt"
	"strings"
	"testing"
)

// Real names, in the SEC's own spelling and roughly by size.
var known = []Company{
	{1, "NVDA", "NVIDIA CORP"}, {2, "AAPL", "Apple Inc."}, {3, "GOOGL", "Alphabet Inc."}, {3, "GOOG", "Alphabet Inc."},
	{4, "AMZN", "AMAZON COM INC"}, {5, "META", "Meta Platforms, Inc."}, {6, "TSLA", "Tesla, Inc."},
	{7, "BRK-B", "BERKSHIRE HATHAWAY INC"}, {8, "JPM", "JPMORGAN CHASE & CO"}, {9, "KO", "COCA COLA CO"},
	{10, "MCD", "MCDONALDS CORP"}, {11, "T", "AT&T INC."}, {12, "GE", "GENERAL ELECTRIC CO"}, {13, "GM", "General Motors Co"},
	{14, "TGT", "TARGET CORP"}, {15, "F", "FORD MOTOR CO"}, {16, "DIS", "Walt Disney Co"}, {17, "AI", "C3.ai, Inc."},
	{18, "NOW", "ServiceNow, Inc."}, {19, "GAP", "Gap Inc"}, {20, "ON", "ON SEMICONDUCTOR CORP"}, {21, "MTAL", "Meta Metals Ltd"},
	{22, "FCF", "FIRST COMMONWEALTH FINANCIAL CORP"}, {23, "FSLR", "FIRST SOLAR, INC."}, {24, "ZZT", "Zed Corp"},
	{28, "GEHC", "GE HealthCare Technologies Inc."}, {29, "TMUS", "T-Mobile US, Inc."}, {30, "MSTR", "Strategy Inc"},
	{25, "COF", "CAPITAL ONE FINANCIAL CORP"}, {26, "COST", "COSTCO WHOLESALE CORP /NEW"}, {27, "C", "CITIGROUP INC"},
}

// companies lists each one found once.
func companies(found []Match) string {
	var out []string
	seen := map[int64]bool{}
	for _, m := range found {
		if !seen[m.CIK] {
			seen[m.CIK] = true
			out = append(out, m.Ticker)
		}
	}
	return strings.Join(out, " ")
}

func TestStrong(t *testing.T) {
	t.Parallel()
	ix := NewIndex(known)
	for question, want := range map[string]string{
		"Why did TSLA drop yesterday?":                     "TSLA",
		"why did $tsla drop":                               "TSLA",
		"Why did Tesla's stock fall?":                      "TSLA",
		"why did tesla fall last week":                     "TSLA",
		"did tesla change its CEO in March":                "TSLA",
		"What did Tesla (TSLA) report?":                    "TSLA",
		"Why did BRK.B move?":                              "BRK-B",
		"Is GOOG the same as GOOGL?":                       "GOOG",
		"Why did McDonald's fall?":                         "MCD",
		"Why did AT&T rise?":                               "T",
		"Did Coca-Cola raise prices?":                      "KO",
		"Why is Amazon down?":                              "AMZN",
		"Why did Google fall?":                             "GOOGL",
		"Why did Meta fall?":                               "META",
		"What did disney say?":                             "DIS",
		"Why did General Motors fall?":                     "GM",
		"Compare Apple and NVIDIA":                         "AAPL NVDA",
		"Did the CEO of Ford Motor resign? Is AI to blame": "F",
		"Is $AI falling?":                                  "AI",
		"Did the gap to its Target widen for NVDA?":        "TGT NVDA", // not clear
		"Target revenue":                                   "TGT",
		"WHY DID TESLA FALL NOW":                           "TSLA",
		"What was Tesla's FCF last quarter?":               "TSLA",
		"What was Tesla's ZZT?":                            "TSLA ZZT", // an unknown abbreviation, so Trace asks
		"What was Tesla's (TSLA) ZZT?":                     "TSLA",
		"What was $TSLA's ZZT?":                            "TSLA",
		"GE HealthCare revenue":                            "GEHC", // not GE
		"GE and GE HealthCare":                             "GE GEHC",
		"Tesla strategy":                                   "TSLA",
		"what were nvidias losses":                         "NVDA",
		"Did it miss its delivery target?":                 "",
		"NVDA 8-K":                                         "", // no small letters, so NVDA could be a word
		"costco earnings":                                  "",
		"What about last year?":                            "",
		"":                                                 "",
		"?!":                                               "",
	} {
		if got := companies(ix.Strong(question)); got != want {
			t.Errorf("%q: found %q, want %q", question, got, want)
		}
	}

	// A small company with an ordinary word for a name needs its capital letter.
	list := make([]Company, bigEnough)
	for i := range list {
		list[i] = Company{CIK: int64(1000 + i), Ticker: fmt.Sprintf("Q%d", i), Name: fmt.Sprintf("Quux%d Corp", i)}
	}
	ix = NewIndex(append(list, Company{99, "WDGT", "Widget Corp"}))
	if got := companies(ix.Strong("is the widget market down")); got != "" {
		t.Errorf("found %s", got)
	}
	// Its longer name counts in small letters, but not next to a clear one.
	ix = NewIndex(append(list, Company{99, "WDGT", "Widget Corp"}, Company{98, "SUPP", "Supply Chain Holdings"}))
	if got := companies(ix.Strong("Quux1 supply chain")); got != "Q1" {
		t.Errorf("found %q", got)
	}
	if got := companies(ix.Strong("supply chain holdings")); got != "SUPP" {
		t.Errorf("found %q", got)
	}
	if got := companies(ix.Strong("Is Widget down?")); got != "WDGT" {
		t.Errorf("found %q", got)
	}
}

func TestWeakAndGuess(t *testing.T) {
	t.Parallel()
	ix := NewIndex(known)
	for left, want := range map[string][2]string{ // what Weak finds, and what Guess offers
		"tsla":                    {"TSLA", ""},
		"NVDA":                    {"NVDA", "NVDA"},
		"F":                       {"F", "F"},
		"vitamin C trials":        {"", "C"},
		"costco and wages":        {"COST", "COST"},
		"cost trends":             {"", ""},
		"T-Mobile layoffs":        {"TMUS", "TMUS"},
		"ge healthcare":           {"GEHC", "GEHC"},
		"T. Boone Pickens":        {"", "T"},
		"What about JPMorgan?":    {"JPM", "JPM"},
		"General risks":           {"GE GM", ""},
		"capital one losses":      {"COF", "COF"},
		"capital structure":       {"", "COF"}, // one shared word isn't enough to be sure
		"telsa":                   {"", "TSLA"},
		"nividia":                 {"", "NVDA"},
		"gap":                     {"", "GAP"},
		"NOW margins":             {"", "NOW"},
		"asdfghjkl hello battery": {"", ""},
	} {
		if got := companies(ix.Weak(left)); got != want[0] {
			t.Errorf("Weak(%q) = %q, want %q", left, got, want[0])
		}
		if got := companies(ix.Guess(left, left)); got != want[1] {
			t.Errorf("Guess(%q) = %q, want %q", left, got, want[1])
		}
	}
}

func TestPositionsCoverTheWholeName(t *testing.T) {
	t.Parallel()
	ix := NewIndex(known)
	for q, want := range map[string]string{
		"news from Tesla, Inc. today":     "Tesla, Inc",
		"did “$BRK.B” move":               "$BRK.B",
		"what about NVIDIA Corporation":   "NVIDIA Corporation",
		"how is McDonald’s doing in 2024": "McDonald’s",
		"Google's plans":                  "Google's",
	} {
		found := ix.Strong(q)
		if len(found) != 1 || q[found[0].Start:found[0].End] != want {
			t.Errorf("%q: %+v, want %q", q, found, want)
		}
	}
	if m := ix.Strong("news about YouTube"); len(m) != 1 || m[0].Ticker != "GOOGL" || !m[0].Brand {
		t.Errorf("brand: %+v", m)
	}
}

func TestLookUp(t *testing.T) {
	t.Parallel()
	ix := NewIndex(known)
	if co, ok := ix.Ticker(" $brk.b"); !ok || co.CIK != 7 {
		t.Errorf("Ticker: %v, %v", co, ok)
	}
	if co, ok := ix.Company(3); !ok || co.Ticker != "GOOGL" { // the main one of two
		t.Errorf("Company: %v, %v", co, ok)
	}
	if _, ok := ix.Ticker("NOPE"); ok {
		t.Error("found a ticker nobody has")
	}
	if _, ok := NewIndex(nil).Company(1); ok {
		t.Error("found a company in an empty list")
	}
}

func BenchmarkNewIndex(b *testing.B) {
	list := make([]Company, 10_000)
	for i := range list {
		list[i] = Company{CIK: int64(i), Ticker: fmt.Sprintf("Z%d", i), Name: fmt.Sprintf("Zed%d Global Holdings, Inc.", i%3000)}
	}
	for b.Loop() {
		NewIndex(list)
	}
}
