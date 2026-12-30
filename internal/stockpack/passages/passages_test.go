package passages

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

const officers = `FORM 8-K

Demo Motors, Inc.

Item 5.02 Departure of Directors or Certain Officers; Election of Directors; Appointment of Certain Officers; Compensatory Arrangements of Certain Officers.

The Compensation Committee, appointed by the Board, granted the Chief Executive Officer 1,000 shares. The award vests if the Chief Executive Officer is terminated without cause. This paragraph goes on for a while about the terms of the award, the plan it was made under, and the number of shares that may be sold in each later year.

On May 1, 2026, Jane Doe resigned as Chief Financial Officer of the Company. Her last day will be June 30, 2026. The Company thanks Ms. Doe for her many years of work, and for her help in finding the person who will take over the position when she has gone.

Mr. Roe, 52, served as a director of Acme from 2015 to 2019.

Item 9.01 Financial Statements and Exhibits.

99.1 Press release

SIGNATURE

Demo Motors, Inc.`

func search(t *testing.T, text string, q Query) ([]Passage, string) {
	t.Helper()
	found, note := Search(text, q, 5)
	at := slices.Clone(found)
	slices.SortFunc(at, func(a, b Passage) int { return a.Start - b.Start })
	end := 0
	for _, p := range at {
		if p.Start < end || p.End <= p.Start || p.End > len(text) || p.End-p.Start > maxPassage || !utf8.ValidString(text[p.Start:p.End]) {
			t.Errorf("bad range %d to %d after %d", p.Start, p.End, end)
		}
		end = p.End
	}
	return found, note
}

func TestLeadershipBeforePay(t *testing.T) {
	t.Parallel()
	found, _ := search(t, officers, Query{Form: "8-K", Kind: "8-K", Items: []string{"5.02", "9.01"}, Topic: "leadership"})
	if len(found) == 0 {
		t.Fatal("found nothing")
	}
	p := found[0]
	if !strings.HasPrefix(officers[p.Start:p.End], "On May 1, 2026, Jane Doe resigned") {
		t.Errorf("first is %q", officers[p.Start:p.End])
	}
	if p.Section != "8-K Item 5.02" || p.Why != "Item 5.02; resigned, Chief Financial Officer" || p.FromTable {
		t.Errorf("got %+v", p)
	}
}

func TestLeadershipSentences(t *testing.T) {
	t.Parallel()
	// Each group should come before all of the next.
	groups := [][]string{{
		"On August 4, 2023, Vaibhav Taneja was appointed Chief Financial Officer, in addition to his role as Chief Accounting Officer.",
		"On May 1, Jane Doe notified the Company of her decision to resign as Chief Financial Officer.",
		"Jane Doe is leaving her position as CFO.",
		"Jane Doe, who was a vice president of Acme from 2015 to 2019, was appointed Chief Financial Officer.",
		"Upon the recommendation of the Nominating Committee, the Board appointed Jane Doe as Chief Executive Officer.",
		"From May 1, 2026, Jane Doe will serve as Chief Financial Officer.",
		"The Board named Jane Doe and John Roe as interim co-chief executive officers.",
		"The Board terminated John Roe as Chief Executive Officer for cause.",
	}, {
		"John Smith, a member of the Board, will not stand for re-election.",
		"On May 1, John Smith gave notice that he will resign.",
		"John Smith told the Company of his decision not to stand for reelection.",
		"He was appointed Chief Operating Officer of Acme in 2015 and President in 2017.",
	}, {
		"The award vests if the Chief Executive Officer is terminated without cause.",
		"The Compensation Committee, appointed by the Board, granted the CEO 1,000 shares.",
		"On September 3, 2025, Tesla granted Elon Musk, Tesla's Chief Executive Officer, a performance-based restricted stock award.",
		"If the Chief Executive Officer resigns for Good Reason, he will receive severance.",
		"Prior to joining, she was appointed Chief Financial Officer of Acme.",
		"Mr. Roe, 52, served as Chief Financial Officer until he retired in 2019.",
		"The Committee set the pay of the President and the other named executive officers.",
		"Each director serves until the next meeting and until a successor is elected.",
	}}
	lowest := 10.0
	for i, group := range groups {
		next := lowest
		for _, s := range group {
			level := findEvent(s, nil).level
			if level >= lowest || (level > 0) != (i < 2) {
				t.Errorf("level %v: %s", level, s)
			}
			next = min(next, level)
		}
		lowest = next
	}
}

func TestPayAloneIsNotNews(t *testing.T) {
	t.Parallel()
	const award = "Item 5.02 Departure of Directors or Certain Officers; Election of Directors\n\nOn May 1 the Board gave the Chief Executive Officer an equity award.\n\nSIGNATURE"
	q := Query{Form: "8-K", Items: []string{"5.02"}, Topic: "leadership"}
	if found, note := search(t, award, q); len(found) != 0 || note == "" {
		t.Errorf("got %+v, %q", found, note)
	}
	q.Topic = "pay"
	if found, _ := search(t, award, q); len(found) != 1 || !strings.HasPrefix(award[found[0].Start:], "On May 1") {
		t.Errorf("got %+v", found)
	}
}

func TestMissingHeading(t *testing.T) {
	t.Parallel()
	const text = "Item 2.03 Creation of a Direct Financial Obligation\n\nThe Company signed a merger agreement with Acme.\n\nSIGNATURE"
	found, note := search(t, text, Query{Form: "8-K/A", Items: []string{"1.01", "2.03"}, Topic: "deal"})
	if len(found) != 1 || found[0].Section != "8-K Item 2.03" || !strings.Contains(note, "Item 1.01") {
		t.Errorf("got %+v, %q", found, note)
	}
	if found, _ := search(t, text, Query{Form: "8-K", Items: []string{"2.03"}, Topic: "cyber"}); len(found) != 0 {
		t.Errorf("a filing about something else gave %+v", found)
	}
}

func TestHeadingsInReports(t *testing.T) {
	t.Parallel()
	const officersName = " Departure of Directors or Certain Officers; Election of Directors; Appointment of Certain Officers; Compensatory Arrangements of Certain Officers"
	const news = "On March 3, 2025, Jane Doe was appointed as President."
	for name, tc := range map[string]struct{ text, item, topic, want string }{
		"no full stop":       {"Item 5.02" + officersName + " " + news, "5.02", "leadership", news},
		"no name":            {"Item 5.02\n\n" + news, "5.02", "leadership", news},
		"letters":            {"Item 5.02(b), (c) and (e)" + officersName + ".\n\n" + news, "5.02", "leadership", news},
		"no line break":      {"Item 8.01 Other Events On May 5, 2026, Acme agreed to a merger. It closes in June.", "8.01", "deal", "Other Events On May 5, 2026, Acme agreed to a merger. It closes in June."},
		"two share the text": {"Item 2.02 Results of Operations\nItem 7.01 Regulation FD Disclosure\n\nAcme issued a press release.", "2.02", "earnings", "Acme issued a press release."},
	} {
		found, note := search(t, tc.text, Query{Form: "8-K", Items: []string{tc.item}, Topic: tc.topic})
		if len(found) != 1 || tc.text[found[0].Start:found[0].End] != tc.want || found[0].Section != "8-K Item "+tc.item || note != "" {
			t.Errorf("%s: got %+v, %q", name, found, note)
		}
		if len(found) == 1 && strings.Contains(found[0].Why, "Departure") {
			t.Errorf("%s: the section's name was taken for news: %s", name, found[0].Why)
		}
	}
}

func TestPageHeaderDoesNotEndASection(t *testing.T) {
	t.Parallel()
	const text = "Item 1A. Risk Factors 14\nItem 2. Properties 20\n\nItem 1A. Risk Factors\n\nA long part about how lithium may run out.\n\nItem 1A. Risk Factors 15\n\nTariffs may rise.\n\nItem 2. Properties\n\nOne factory."
	found, _ := search(t, text, Query{Form: "10-K", Topic: "risks", Words: []string{"tariffs"}})
	if len(found) != 1 || found[0].Section != "10-K Item 1A" {
		t.Errorf("got %+v", found)
	}
}

func TestUnknownSectionGivesNothing(t *testing.T) {
	t.Parallel()
	if found, note := search(t, "ANNUAL REPORT\n\nItem 1. Business\n\nWe make cars.", Query{Form: "10-K", Item: "99"}); len(found) != 0 || !strings.Contains(note, "Item 99") {
		t.Errorf("got %+v, %q", found, note)
	}
}

func TestPressReleaseIsSearchedWhole(t *testing.T) {
	t.Parallel()
	const text = "Demo Motors Names New Finance Chief\n\nDemo Motors sold more cars.\n\nThe Board appointed Jane Doe as Chief Financial Officer."
	found, note := search(t, text, Query{Form: "8-K", Kind: "EX-99.1", Items: []string{"5.02"}, Topic: "leadership"})
	if len(found) != 1 || found[0].Section != "" || found[0].Why != "Exhibit 99.1; appointed, Chief Financial Officer" || note != "" {
		t.Errorf("got %+v, %q", found, note)
	}
}

func annualReport(page func(string) string) string {
	filler := strings.Repeat("Many things could harm our business and results. ", 30)
	return "Table of Contents\n" + page("PART I") + "\n" + page("Item 1. Business") + "\n" + page("Item 1A. Risk Factors") + "\n" + page("Item 3. Legal Proceedings") + "\n" + page("Items 7 and 7A. Discussion and Market Risk") +
		"\n\nPART I\n\nItem 1. Business\n\nWe make cars. " + filler +
		"\n\nItem 1A.\n\nRisk Factors\n\n" + filler + "\n\n12\n\nItem 1A.\n\nRisk Factors\n\nWe rely on a few suppliers\n\nA supply problem for battery cells could stop production.\n\nItem 1A of this report also covers tariffs, and " + filler +
		"\n\nItem 3. Legal Proceedings. See Note 9.\n\nPART II\n\nItems 7 and 7A. Discussion and Market Risk\n\n" + filler + "\n\nSIGNATURES\n\nJane Doe, supply manager"
}

func TestAnnualReport(t *testing.T) {
	t.Parallel()
	for name, page := range map[string]func(string) string{
		"page numbers": func(s string) string { return s + " 12" },
		"own lines":    func(s string) string { return s + "\n\n12\n" },
		"no numbers":   func(s string) string { return s },
	} {
		text := annualReport(page)
		found, note := search(t, text, Query{Form: "10-K", Kind: "10-K", Topic: "risks", Words: []string{"supply", "batteries", "tariffs"}})
		if len(found) != 2 || note != "" {
			t.Fatalf("%s: got %+v, %q", name, found, note)
		}
		for _, p := range found {
			if p.Section != "10-K Item 1A" {
				t.Errorf("%s: section %q", name, p.Section)
			}
		}
		if !slices.ContainsFunc(found, func(p Passage) bool {
			return strings.Contains(text[p.Start:p.End], "We rely on a few suppliers\n\nA supply problem")
		}) {
			t.Errorf("%s: the heading wasn't kept with its paragraph", name)
		}
		found, note = search(t, text, Query{Form: "10-K", Item: "3"})
		if len(found) != 1 || text[found[0].Start:found[0].End] != "See Note 9." || !strings.Contains(note, "very short") {
			t.Errorf("%s: got %+v, %q", name, found, note)
		}
		if found, _ = search(t, text, Query{Form: "10-K", Topic: "market-risk"}); len(found) == 0 || found[0].Section != "10-K Item 7A" {
			t.Errorf("%s: got %+v for a shared heading", name, found)
		}
	}
}

func TestQuarterlyParts(t *testing.T) {
	t.Parallel()
	const text = "PART I. FINANCIAL INFORMATION\nItem 1. Financial Statements 3\nItem 2. Management’s Discussion 20\nPART II. OTHER INFORMATION\nItem 1. Legal Proceedings 40\n\n" +
		"Item 1. Financial Statements\n\nNumbers.\n\nItem 2. Management’s Discussion\n\nSales rose.\n\nPART II. OTHER INFORMATION\n\nItem 1.\n\nLegal Proceedings\n\nA court case.\n\nItem 1A. Risk Factors\n\nNo changes.\n\nItem 6. Exhibits"
	for topic, want := range map[string]string{"discussion": "Sales rose.", "risks": "No changes.", "legal": "A court case."} {
		found, _ := search(t, text, Query{Form: "10-Q", Topic: topic})
		if len(found) != 1 || text[found[0].Start:found[0].End] != want {
			t.Errorf("%s: got %+v", topic, found)
		}
	}
	if found, _ := search(t, text, Query{Form: "10-Q", Item: "1a"}); len(found) != 1 || found[0].Section != "10-Q Part II, Item 1A" {
		t.Errorf("got %+v", found)
	}
}

func TestReportWithoutItemNumbers(t *testing.T) {
	t.Parallel()
	const text = "Risk Factors 12\nLegal Proceedings 30\n\nRisk Factors\n\nThings may go wrong.\n\nLegal Proceedings\n\nNone."
	if found, _ := search(t, text, Query{Form: "10-K", Topic: "risks"}); len(found) != 1 || text[found[0].Start:found[0].End] != "Things may go wrong." {
		t.Errorf("got %+v", found)
	}
}

func TestWordsMatterMost(t *testing.T) {
	t.Parallel()
	q := Query{Form: "8-K", Items: []string{"5.02"}, Topic: "leadership", Words: []string{"Roe"}}
	found, _ := search(t, officers, q)
	if len(found) != 1 || !strings.Contains(officers[found[0].Start:found[0].End], "Mr. Roe") {
		t.Errorf("got %+v", found)
	}
	q.Words = []string{"zebra"}
	if found, note := search(t, officers, q); len(found) != 0 || note == "" {
		t.Errorf("got %+v, %q", found, note)
	}
}

func TestOneRareWordBeatsTwoCommonOnes(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("The cars.\n\n"+strings.Repeat("x", 990)+"\n\n", 20) + "A boat."
	if found, _ := search(t, text, Query{Kind: "EX-99.1", Words: []string{"the", "cars", "boat"}}); len(found) != 5 || text[found[0].Start:found[0].End] != "A boat." {
		t.Errorf("got %+v", found)
	}
}

func TestTermsFit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		asked, word string
		want        bool
	}{
		{"20", "2025", false}, {"2025", "2025", true}, {"Chips", "chip", true}, {"suppl", "supplier", true},
		{"ai", "aim", false}, {"EV", "evs", true}, {"Tesla's", "s", false}, {"batteries", "battery", true}, {"battery", "batteries", true},
		{"losses", "loss", true}, {"taxes", "tax", true}, {"tax", "taxes", true}, {"series", "server", false}, {"expenses", "expense", true}, {"élan", "élans", true},
	} {
		if got := hits(tc.word, newTerms([]string{tc.asked})) != 0; got != tc.want {
			t.Errorf("%s in %s: %v", tc.asked, tc.word, got)
		}
	}
}

func TestFromTable(t *testing.T) {
	t.Parallel()
	if !fromTable("Revenue $ 28,095 $ 25,182\nNet income 1,373 2,173") {
		t.Error("missed a table")
	}
	if fromTable("On May 1, 2026, the Company had 12 stores in 4 states and planned to open 3 more by the end of the year.") {
		t.Error("took a sentence for a table")
	}
}

func TestSplitKeepsEverything(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"empty":         "",
		"short":         "One line.",
		"lines":         strings.Repeat("A short line.\n", 500),
		"paragraphs":    strings.Repeat("A short paragraph.\n\n", 500),
		"one line":      strings.Repeat("word ", 2000),
		"no spaces":     "x" + strings.Repeat("€", maxPassage),
		"long after":    "Heading\n\n" + strings.Repeat("word ", 400) + "\nnext",
		"invalid bytes": strings.Repeat("\x80", 5000),
	} {
		var all strings.Builder
		end := 0
		for _, p := range split(text, 0, len(text)) {
			if p.start < end || p.end <= p.start || p.end-p.start > maxPassage {
				t.Errorf("%s: bad part %+v", name, p)
			}
			if utf8.ValidString(text) && !utf8.ValidString(text[p.start:p.end]) {
				t.Errorf("%s: cut inside a character", name)
			}
			end = p.end
			all.WriteString(text[p.start:p.end])
		}
		if strings.Join(strings.Fields(all.String()), "") != strings.Join(strings.Fields(text), "") {
			t.Errorf("%s: text was lost", name)
		}
	}
}

// Text and questions come from strangers. Nothing may crash or take long.
func TestHostileText(t *testing.T) {
	t.Parallel()
	words := []string{strings.Repeat("a ", 150), "\xff", "ceo"}
	for name, piece := range map[string]string{
		"headings": "Item 1A. x\n", "same heading": "Item 5.02 x\n\n", "groups": "PART I\n\n", "commas": "Item 1.01, 1.01,",
		"abbreviations": "Mr. A. B. CEO resigned. ", "stems": "appoint", "bad bytes": "\xe2\x80", "blank": "\n\n", "contents": "Item 1. a 1\n", "word": "z",
		"events": "The award to the CEO named president of the former company was appointed. ",
	} {
		text := strings.Repeat(piece, 20_000/len(piece))
		began := time.Now()
		for _, form := range []string{"8-K", "10-K", "10-Q"} {
			run := func(q Query) { q.Form = form; Search(text, q, 5) }
			run(Query{Topic: "leadership", Words: words})
			run(Query{Topic: "leadership"})
			run(Query{Item: "\n("})
		}
		// Normally well under a second, but the race detector is slow.
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	text := annualReport(func(s string) string { return s })
	text += strings.Repeat(strings.ReplaceAll(officers, "Item", "In item")+"\n\n", 1_000_000/len(officers))
	for name, q := range map[string]Query{
		"words":      {Form: "10-K", Topic: "risks", Words: []string{"supply", "battery", "tariffs"}},
		"whole":      {Kind: "EX-99.1", Words: []string{"supply", "battery", "tariffs"}},
		"leadership": {Kind: "EX-99.1", Topic: "leadership"},
	} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				Search(text, q, 5)
			}
		})
	}
}

func TestAskedJobComesFirst(t *testing.T) {
	t.Parallel()
	text := "Item 5.02 Departure of Directors or Certain Officers\n\nOn May 1, Pat Example resigned as Chief Financial Officer. " +
		strings.Repeat("Other facts about it follow here. ", 12) + "\n\nOn May 1, the Board appointed Sam Example as Chief Executive Officer. " +
		strings.Repeat("Other facts about it follow here. ", 12) +
		"\n\nSam Example does not have any family relationship with any person chosen to become a director or executive officer."
	for job, want := range map[string]string{"CEO": "appointed Sam", "CFO": "Pat Example resigned"} {
		found, _ := Search(text, Query{Form: "8-K", Items: []string{"5.02"}, Topic: "leadership", Job: job}, 5)
		if len(found) != 2 || !found[0].HasJob || !strings.Contains(text[found[0].Start:found[0].End], want) {
			t.Errorf("%s: %+v", job, found)
		}
	}
	for q, want := range map[string]string{"new Boeing CEO?": "CEO", "did the chief financial officer or CEO quit": "CFO", "leadership": ""} {
		if got := JobIn(q); got != want {
			t.Errorf("%s: %q", q, got)
		}
	}
}

// A report's legal section is often one line that points to a note.
func TestNoteAboutTheTopicComesFirst(t *testing.T) {
	t.Parallel()
	filler := strings.Repeat("The amounts were small in every period shown here. ", 10)
	text := "Item 3. Legal Proceedings\n\nSee Note 2.\n\nItem 8. Financial Statements\n\nNote 2 - Legal Proceedings 114\n\nNote 1 – Debt\n\n" + filler +
		"A court approved the loan.\n\nAcme Corp. | 2026 Form 10-K | 5\n\nNote 2 – Legal Proceedings\n\nMany claims are open. " + filler +
		"\n\n54\n\nTable of Contents\n\nA dealer filed a lawsuit in a state court, and its complaint seeks damages. " + filler
	found, _ := Search(text, Query{Form: "10-K", Topic: "legal"}, 5)
	if len(found) == 0 || !strings.Contains(text[found[0].Start:found[0].End], "A dealer filed") {
		t.Fatalf("%+v", found)
	}
	for _, f := range found {
		if p := text[f.Start:f.End]; strings.Contains(p, "Form 10-K |") || strings.Contains(p, "Table of Contents") {
			t.Errorf("a page's footer is in %q", p)
		}
	}
}

func TestDisclaimersAreNotNews(t *testing.T) {
	t.Parallel()
	text := "EX-99.1 2 acme-20260101xex991.htm EX-99.1 Document\n\nAcme raised its guidance for the year. " + strings.Repeat("Sales were good. ", 20) +
		"\n\nForward-looking statements include our guidance, outlook and forecasts. " + strings.Repeat("Results may differ. ", 20)
	found, _ := Search(text, Query{Form: "8-K", Kind: "EX-99.1", Topic: "guidance"}, 5)
	if len(found) != 1 || !strings.HasPrefix(text[found[0].Start:], "Acme raised") {
		t.Errorf("%+v", found)
	}
}

// The words of the standard warning can also be part of an answer.
func TestAnswersWithDisclaimerWordsAreKept(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		text, want string
		q          Query
	}{
		"guidance with numbers": {
			"Demo Motors Reports Results\n\nRevenue was $4 billion.\n\nBusiness Outlook\n\nFor the fourth quarter, the company expects revenue of $5.0 billion to $5.2 billion. This outlook is a forward-looking statement and actual results may differ.\n\nAbout Demo\n\nWe make cars.",
			"$5.0 billion", Query{Form: "8-K", Kind: "EX-99.1", Items: []string{"2.02"}, Topic: "guidance"}},
		"the risks section of a 10-Q": {
			"PART II\n\nItem 1. Legal Proceedings\n\nNone to report here.\n\nItem 1A. Risk Factors\n\nThere have been no material changes to the risks and uncertainties described in our Annual Report on Form 10-K, except that new tariffs on battery cells now raise our costs.\n\nItem 6. Exhibits\n\nSee the index.",
			"new tariffs", Query{Form: "10-Q", Kind: "10-Q", Topic: "risks"}},
	} {
		found, note := Search(tc.text, tc.q, 5)
		if len(found) == 0 || !strings.Contains(tc.text[found[0].Start:found[0].End], tc.want) {
			t.Errorf("%s: %d passages, %q", name, len(found), note)
		}
	}
}

func TestAllOfALongDisclaimerComesLast(t *testing.T) {
	t.Parallel()
	const middle = "our outlook, guidance and expectations about demand; "
	for _, warning := range []string{
		"Forward-looking statements in this release include: " + strings.Repeat(middle, 60),
		"Certain statements in this release, such as " + strings.Repeat(middle, 60) + "are forward-looking statements.",
	} {
		text := "EX-99.1 Document\n\n" + warning + "\n\nOutlook\n\nAcme expects revenue of $5 billion next year."
		found, _ := Search(text, Query{Form: "8-K", Kind: "EX-99.1", Topic: "guidance"}, 5)
		if len(found) == 0 || !strings.Contains(text[found[0].Start:found[0].End], "$5 billion") {
			t.Errorf("%.30s: %+v", warning, found)
		}
	}
}

// Revenue without the profit under it is half an answer.
func TestListsStayTogether(t *testing.T) {
	t.Parallel()
	text := "Demo Motors today announced the following results for the quarter, as compared to the same quarter of the last fiscal year:\n\n" +
		"• Revenue was $92 billion and increased 19%, or 18% without the effect of changes in currencies, helped by strong demand for vans\n\n" +
		"• Operating income was $46 billion and increased 21%, or 20% without the effect of changes in currencies\n\n" +
		"• Net income was $37 billion and increased 32%\n\n" +
		"“Demand was strong,” said the chief executive.\n\n" +
		"The results of the quarter will be discussed on a call. Earnings calls are open to everyone who wants to listen, and a recording of the call will be on the website for a year after it."
	found, _ := search(t, text, Query{Form: "8-K", Kind: "EX-99.1", Items: []string{"2.02"}, Topic: "earnings"})
	if len(found) == 0 {
		t.Fatal("found nothing")
	}
	first := text[found[0].Start:found[0].End]
	for _, want := range []string{"Revenue was", "Operating income was", "Net income was"} {
		if !strings.Contains(first, want) {
			t.Errorf("%q isn't in the first passage: %q", want, first)
		}
	}
}

func TestWholeSection(t *testing.T) {
	t.Parallel()
	q := Query{Form: "8-K", Kind: "8-K", Items: []string{"5.02", "9.01"}, Topic: "leadership"}
	found, _ := search(t, officers, q)
	whole := officers[found[0].WholeStart:found[0].WholeEnd]
	if !strings.Contains(whole, "Compensation Committee") || !strings.Contains(whole, "Mr. Roe") || strings.Contains(whole, "Press release") {
		t.Errorf("got %q", whole)
	}
	long := strings.Replace(officers, "Mr. Roe, 52,", strings.Repeat("The plan has many more terms. ", 150)+"\n\nMr. Roe, 52,", 1)
	if found, _ := search(t, long, q); found[0].WholeEnd != 0 {
		t.Error("a long section was given whole")
	}
}

// Companies rarely say "layoffs". Item 2.05 is about nothing else, so it counts
// whatever its words are, and comes before a mention in the press release.
func TestOwnSectionNeedsNoWords(t *testing.T) {
	t.Parallel()
	const filing = "FORM 8-K\n\nItem 2.05 Costs Associated with Exit or Disposal Activities\n\n" +
		"On February 27, management approved certain organizational changes, which are expected to result in charges of about $300 million, primarily associated with employee severance costs.\n\n" +
		"SIGNATURES\n\nDemo Shoes, Inc."
	const release = "Outlook\n\nAdjusted earnings per share are expected to be $1.15 to $1.35, which excludes $0.15 of restructuring expenses."
	q := Query{Form: "8-K", Kind: "8-K", Items: []string{"2.05", "9.01"}, Topic: "layoffs"}
	own, _ := search(t, filing, q)
	q.Kind = "EX-99.1"
	mention, _ := search(t, release, q)
	if len(own) == 0 || len(mention) == 0 {
		t.Fatalf("found %d in the section and %d in the release", len(own), len(mention))
	}
	if !strings.Contains(filing[own[0].Start:own[0].End], "employee severance") || !own[0].Strong {
		t.Errorf("first is %+v %q", own[0], filing[own[0].Start:own[0].End])
	}
	if mention[0].Score >= own[0].Score || mention[0].Strong {
		t.Errorf("the mention scored %v and the section %v", mention[0].Score, own[0].Score)
	}
}
