package sec

import (
	"strings"
	"testing"
)

// Real names, in the SEC's own spelling and order of size.
var known = []Company{
	{1, "NVDA", "NVIDIA CORP"}, {2, "AAPL", "Apple Inc."}, {3, "GOOGL", "Alphabet Inc."}, {3, "GOOG", "Alphabet Inc."},
	{4, "AMZN", "AMAZON COM INC"}, {5, "META", "Meta Platforms, Inc."}, {6, "TSLA", "Tesla, Inc."},
	{7, "BRK-B", "BERKSHIRE HATHAWAY INC"}, {8, "JPM", "JPMORGAN CHASE & CO"}, {9, "KO", "COCA COLA CO"},
	{10, "MCD", "MCDONALDS CORP"}, {11, "T", "AT&T INC."}, {12, "GE", "GENERAL ELECTRIC CO"}, {13, "GM", "General Motors Co"},
	{14, "TGT", "TARGET CORP"}, {15, "F", "FORD MOTOR CO"}, {16, "DIS", "Walt Disney Co"}, {17, "AI", "C3.ai, Inc."},
	{18, "NOW", "ServiceNow, Inc."}, {19, "GAP", "Gap Inc"}, {20, "ON", "ON SEMICONDUCTOR CORP"}, {21, "MTAL", "Meta Metals Ltd"},
	{22, "FCF", "FIRST COMMONWEALTH FINANCIAL CORP"}, {23, "FSLR", "FIRST SOLAR, INC."}, {24, "ZZT", "Zed Corp"},
}

func TestFind(t *testing.T) {
	t.Parallel()
	for question, want := range map[string]string{
		"Why did TSLA drop yesterday?":                     "TSLA",
		"why did $tsla drop":                               "TSLA",
		"tsla":                                             "TSLA",
		"Why did Tesla's stock fall?":                      "TSLA",
		"why did tesla fall last week":                     "TSLA",
		"What did Tesla (TSLA) report?":                    "TSLA",
		"Why did BRK.B move?":                              "BRK-B",
		"Is GOOG the same as GOOGL?":                       "GOOG",
		"Why did McDonald's fall?":                         "MCD",
		"Why did AT&T rise?":                               "T",
		"Did Coca-Cola raise prices?":                      "KO",
		"Why is Amazon down?":                              "AMZN",
		"What happened at JPMorgan?":                       "JPM",
		"Why did Google fall?":                             "GOOGL",
		"Why did Meta fall?":                               "META",
		"What did disney say?":                             "DIS",
		"Why did General Motors fall?":                     "GM",
		"Why did General fall?":                            "GE GM", // not clear, so Trace asks
		"Compare Apple and NVIDIA":                         "AAPL NVDA",
		"Did the CEO of Ford Motor resign? Is AI to blame": "F",
		"Is $AI falling?":                                  "AI",
		"Did the gap to its Target widen for NVDA?":        "NVDA TGT", // not clear
		"WHY DID TESLA FALL NOW":                           "TSLA",
		"What was Tesla's FCF last quarter?":               "TSLA",
		"What was Tesla's ZZT?":                            "ZZT TSLA", // an unknown abbreviation, so Trace asks
		"What was $TSLA's ZZT?":                            "TSLA",
		"Did it miss its delivery target?":                 "",
		"Why did it fall?":                                 "",
		"What about last year?":                            "",
		"":                                                 "",
		"?!":                                               "",
	} {
		var got []string
		found, _ := Find(known, question)
		for _, co := range found {
			got = append(got, co.Ticker)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: found %v, want %s", question, got, want)
		}
	}
	// An obscure company with an ordinary word for a name needs its capital letter.
	list := make([]Company, bigEnough, bigEnough+1)
	list = append(list, Company{99, "WDGT", "Widget Corp"})
	if got, _ := Find(list, "is the widget market down"); len(got) != 0 {
		t.Errorf("found %v", got)
	}
	if got, _ := Find(list, "Is Widget down?"); len(got) != 1 {
		t.Errorf("found %v", got)
	}
}

func TestASharedFirstWordIsNotSure(t *testing.T) {
	t.Parallel()
	for question, want := range map[string]bool{
		"First quarter results?": false, "Why did General fall?": false,
		"What about JPMorgan?": true, "And Tesla?": true, "what about apple": true,
	} {
		if found, sure := Find(known, question); sure != want || len(found) == 0 {
			t.Errorf("%q: %v, sure %v", question, found, sure)
		}
	}
}
