// Package topics is the list of things people can ask about, the words they use
// for each, and where in a filing the answer would be. To teach Trace a new
// topic, add an entry here and an example in docs/asking.md.
package topics

// Topic links everyday words to places in filings.
type Topic struct {
	ID    string
	Label string // shown to people
	// Say is how people name it. The longest phrase wins; a final * allows any ending.
	Say []string
	// Items are 8-K section numbers. An 8-K is listed with these, so matching
	// filings are known before any is downloaded.
	Items []string
	// Own is the 8-K section that is only ever about this topic. Being in it is
	// enough, whatever words the company chose, and it comes before a mention.
	Own string
	// Annual and Quarterly are 10-K and 10-Q sections. A 10-Q repeats its numbers
	// in two parts, so those start with the part: II-1A.
	Annual, Quarterly []string
	// Event topics happen on a day, so "in 2024" means filed in 2024. For others it
	// means the report about 2024.
	Event bool
	// InReports means that 10-Ks and 10-Qs say more about it than 8-Ks do.
	InReports bool
	// Shared means its 8-K sections hold all kinds of news. Then an 8-K without a
	// matching passage has nothing to do with the topic, and isn't shown.
	Shared bool
	// Confirm are beginnings of words, one of which must be in a passage before it
	// counts as being about the topic. Empty means the section alone is enough.
	Confirm []string
	// Core are the topic's main numbers. A passage with amounts and several of these
	// comes before one that only uses the topic's words.
	Core []string
	// Measured means that `make score` checks it against an answer key, and that it
	// does well. The results of other topics are marked as leads.
	Measured bool
	// Note warns about what the filings can't show.
	Note string
}

// All is in no particular order.
var All = []Topic{
	{
		ID: "leadership", Label: "Leadership changes", Measured: true, Event: true,
		Say: []string{"leadership", "leader", "leadership change", "change leadership", "changed leadership", "management change",
			"ceo", "cfo", "coo", "cto", "chief executive", "chief financial officer", "chief operating officer", "president",
			"executive", "officer", "resign*", "step down", "stepped down", "stepping down", "retire*", "retiring", "who is leaving", "who's leaving", "successor", "appoint*",
			"new boss", "ousted", "fired", "chief", "succession", "general counsel", "who runs", "who left", "departure", "depart*", "quit", "ceo leave", "ceo left", "ceo leaving", "cfo leave",
			"cfo left", "cfo leaving"},
		Items:   []string{"5.02"},
		Confirm: []string{"resign", "retir", "step", "depart", "terminat", "remov", "cease", "appoint", "named", "promot", "elect", "succe", "join", "hire", "transition"},
		Note:    "Shows changes a company reported, not who holds a job today. Item 5.02 also covers pay and new directors.",
	},
	{
		ID: "board", Label: "Board of directors", Measured: true, Event: true,
		Say:   []string{"board of directors", "board member", "board", "director", "chairman", "chairwoman", "chairperson"},
		Items: []string{"5.02", "5.07"}, Annual: []string{"10"}, Confirm: []string{"director", "board", "chair"},
	},
	{
		ID: "pay", Label: "Executive pay", Event: true,
		Say: []string{"executive pay", "executive compensation", "ceo pay", "cfo pay", "ceo compensation", "compensation", "bonus", "bonuses", "salary",
			"stock award", "pay package", "severance"},
		Items: []string{"5.02", "5.07"}, Annual: []string{"11"},
		Confirm: []string{"compensat", "award", "grant", "salary", "bonus", "severance"},
		Note:    "Full pay tables are in the proxy statement, which Trace doesn't read.",
	},
	{
		ID: "earnings", Label: "Earnings announcement", Measured: true,
		Say:   []string{"earnings", "earnings report", "earnings release", "quarterly results", "financial results", "results"},
		Items: []string{"2.02"},
		Core:  []string{"revenue", "net sales", "total sales", "net income", "net earnings", "net loss", "operating income", "per share", "eps"},
	},
	{
		ID: "guidance", Label: "Guidance", Measured: true, Shared: true,
		Say:   []string{"guidance", "outlook", "forecast", "earnings guidance", "revenue guidance", "profit warning"},
		Items: []string{"2.02", "7.01"}, Confirm: []string{"guidance", "outlook", "expect", "forecast"},
		Core: []string{"revenue", "sales", "per share", "margin", "range", "full year", "fiscal", "quarter", "expected to be", "plus or minus"},
	},
	{
		ID: "deal", Label: "Mergers and acquisitions", Event: true,
		Say: []string{"acquisition", "acquire*", "acquiring", "deal", "merger", "merge", "merged", "merging", "buyout", "takeover", "divest*", "spin off", "spinoff", "spun off", "merges",
			"m&a", "sold its", "bought", "buy", "buys", "buying", "buy a company", "buy any companies"},
		Items: []string{"2.01", "1.01", "1.02", "7.01", "8.01", "3.02"}, Confirm: []string{"merger", "acqui", "purchase agreement", "divest", "spin", "combination"},
	},
	{
		ID: "agreement", Label: "Major agreements", Event: true,
		Say:   []string{"material agreement", "agreement", "partnership", "partnered", "partnering", "contract", "supply agreement"},
		Items: []string{"1.01", "1.02", "8.01"}, Confirm: []string{"agreement", "contract", "partner"},
	},
	{
		ID: "bankruptcy", Label: "Bankruptcy", Event: true,
		Say:   []string{"bankruptcy", "bankrupt", "chapter 11", "chapter 7", "receivership", "insolven*"},
		Items: []string{"1.03", "2.04"},
	},
	{
		ID: "cyber", Label: "Cybersecurity incident", Event: true,
		Say: []string{"cybersecurity", "cyber attack", "cyberattack", "cyber incident", "cyber", "hack", "hacked", "hacker", "hacking", "data breach", "breach", "breached",
			"ransomware", "security incident"},
		Items: []string{"1.05", "8.01", "7.01"}, Annual: []string{"1C"}, Confirm: []string{"cyber", "unauthori", "ransomware", "threat actor"},
	},
	{
		ID: "borrowing", Label: "New debt", Measured: true, Event: true,
		Say:   []string{"debt", "indebtedness", "total debt", "long term debt", "credit facility", "new loan", "loan", "borrow*", "bond", "bond offering", "notes offering", "senior notes", "retire debt", "retiring debt"},
		Items: []string{"2.03", "1.01", "8.01"}, Annual: []string{"7", "8"}, Quarterly: []string{"I-2", "I-1"},
		Confirm: []string{"notes", "credit agreement", "loan", "indenture", "borrow", "debt"},
		Core:    []string{"principal amount", "offering of", "entered into", "completed", "issued", "sale of", "due 20", "commitment"},
	},
	{
		ID: "default", Label: "Default on debt", Event: true,
		Say: []string{"default", "covenant breach"}, Items: []string{"2.04"},
	},
	{
		ID: "layoffs", Label: "Layoffs and restructuring", Event: true,
		Say: []string{"layoff", "laid off", "laying off", "lay off", "job cut", "cut jobs", "cutting jobs", "workforce reduction", "restructur*", "closure", "plant closure", "plant closing",
			"store closure", "store closing", "close store", "closing store", "close plant", "closing plant", "close factory", "closing factory"},
		Items: []string{"2.05", "8.01", "7.01"}, Own: "2.05", Confirm: []string{"workforce", "restructur", "headcount", "layoff", "reduction in force", "closure", "exit or disposal"},
	},
	{
		ID: "impairment", Label: "Write-downs", Event: true,
		Say:   []string{"impairment", "write down", "writedown", "write off", "writeoff", "impaired", "wrote down", "wrote off", "written down", "written off"},
		Items: []string{"2.06", "2.02"}, Own: "2.06", Confirm: []string{"impair", "write"},
	},
	{
		ID: "delisting", Label: "Stock listing", Event: true,
		Say: []string{"delist", "delisted", "delisting", "minimum bid", "listing transfer"}, Items: []string{"3.01"},
	},
	{
		ID: "offering", Label: "Share sales", Event: true,
		Say:   []string{"private placement", "dilution", "share offering", "stock offering", "public offering"},
		Items: []string{"3.02", "1.01", "8.01"}, Confirm: []string{"offering", "placement", "shares"},
	},
	{
		ID: "auditor", Label: "Auditor", Event: true,
		Say: []string{"auditor", "auditor change", "change of auditor", "changed its auditor", "who audits", "accounting firm", "audit firm", "auditing firm"}, Items: []string{"4.01"},
	},
	{
		ID: "restatement", Label: "Restated accounts", Event: true,
		Say: []string{"restatement", "restate*", "non reliance", "accounting error"}, Items: []string{"4.02"},
	},
	{
		ID: "control", Label: "Change of control", Event: true,
		Say: []string{"change of control", "change in control", "new owner", "controlling shareholder"}, Items: []string{"5.01"},
	},
	{
		ID: "bylaws", Label: "Bylaws and charter", Event: true,
		Say:   []string{"bylaws", "bylaw", "corporate charter", "charter amendment", "articles of incorporation", "fiscal year change"},
		Items: []string{"5.03"},
	},
	{
		ID: "split", Label: "Stock split", Event: true, Shared: true,
		Say: []string{"stock split", "share split", "reverse split", "split"}, Items: []string{"5.03", "8.01", "7.01", "3.03"}, Confirm: []string{"split"},
	},
	{
		ID: "vote", Label: "Shareholder votes", Measured: true, Event: true,
		Say: []string{"shareholder vote", "stockholder vote", "annual meeting", "vote results", "say on pay", "proxy vote"}, Items: []string{"5.07"},
	},
	{
		ID: "ethics", Label: "Code of ethics", Event: true,
		Say: []string{"code of ethics", "ethics waiver", "code of conduct"}, Items: []string{"5.05"},
	},
	{
		ID: "buyback", Label: "Share buybacks", Measured: true, Event: true, Shared: true,
		Say:   []string{"buyback", "buy back", "bought back", "buying back", "share repurchase", "stock repurchase", "repurchas*"},
		Items: []string{"8.01", "7.01", "2.02"}, Annual: []string{"5"}, Quarterly: []string{"II-2"}, Confirm: []string{"repurchase", "buyback"},
		Core: []string{"authoriz", "program", "up to", "remaining", "during the", "shares of"},
	},
	{
		ID: "dividend", Label: "Dividends", Measured: true, Event: true, Shared: true,
		Say: []string{"dividend", "cash dividend", "pay a dividend", "pay dividend", "paid a dividend", "paid dividend"}, Items: []string{"8.01", "7.01", "2.02"}, Annual: []string{"5"}, Confirm: []string{"dividend"},
		Core: []string{"declar", "per share", "payable", "of record", "increase"},
	},
	{
		ID: "legal", Label: "Legal proceedings", Event: true, InReports: true, Shared: true,
		Say: []string{"lawsuit", "litigation", "sued", "suing", "sues", "legal proceeding", "investigation", "subpoena", "settlement", "antitrust", "legal"},
		// These sections often only point to a note in the accounts, so those are searched too.
		Annual: []string{"3", "8"}, Quarterly: []string{"II-1", "I-1"}, Items: []string{"8.01"},
		Confirm: []string{"legal proceeding", "legal matter", "litigat", "lawsuit", "court", "complaint", "plaintiff", "defendant", "class action", "investigation", "subpoena", "antitrust", "allege"},
	},
	{
		ID: "risks", Label: "Risk factors",
		Say: []string{"risk factors", "risk factor", "risk", "threat"}, Annual: []string{"1A"}, Quarterly: []string{"II-1A"},
		Note: "A 10-Q lists only important changes to the risks since the last 10-K.",
	},
	{
		ID: "business", Label: "What the company does",
		Say:    []string{"what does it do", "business model", "business overview", "products", "customers", "competitor", "competitors", "competition", "employees", "headcount"},
		Annual: []string{"1"},
	},
	{
		ID: "properties", Label: "Properties",
		Say: []string{"properties", "factory", "factories", "offices", "real estate"}, Annual: []string{"2"},
	},
	{
		ID: "discussion", Label: "Management's discussion",
		Say: []string{"md&a", "management discussion", "management's discussion", "liquidity", "margin", "gross margin", "operating margin", "profit margin", "net margin",
			"working capital", "cash burn", "cash flow", "free cash flow"},
		Annual: []string{"7"}, Quarterly: []string{"I-2"},
	},
	{
		ID: "market-risk", Label: "Interest and currency risk",
		Say: []string{"interest rate risk", "currency risk", "exchange rate risk", "commodity risk", "market risk"}, Annual: []string{"7A"}, Quarterly: []string{"I-3"},
	},
	{
		ID: "controls", Label: "Internal controls",
		Say: []string{"internal control", "material weakness", "disclosure controls"}, Annual: []string{"9A"}, Quarterly: []string{"I-4"},
	},
	{
		ID: "accounting", Label: "Accounting policies",
		Say:    []string{"revenue recognition", "accounting policy", "accounting policies", "deferred revenue", "cost of revenue", "cost of sales", "cost of goods sold"},
		Annual: []string{"8", "7"}, Quarterly: []string{"I-1", "I-2"},
	},
}

// Find returns the topic with this ID.
func Find(id string) (Topic, bool) {
	for _, t := range All {
		if t.ID == id {
			return t, true
		}
	}
	return Topic{}, false
}

// Items are the 8-K section names people see.
var Items = map[string]string{
	"1.01": "Major agreement signed", "1.02": "Major agreement ended", "1.03": "Bankruptcy", "1.04": "Mine safety",
	"1.05": "Cybersecurity incident", "2.01": "Purchase or sale completed", "2.02": "Financial results", "2.03": "New debt",
	"2.04": "Debt due early", "2.05": "Restructuring costs", "2.06": "Asset write-down", "3.01": "Stock listing notice",
	"3.02": "Unregistered share sale", "3.03": "Shareholder rights changed", "4.01": "Auditor change",
	"4.02": "Past results unreliable", "5.01": "Change of control", "5.02": "Officers and directors", "5.03": "Bylaw change",
	"5.04": "Employee plan trading pause", "5.05": "Code of ethics", "5.06": "Shell company status", "5.07": "Shareholder vote",
	"5.08": "Director nominations", "7.01": "Public disclosure", "8.01": "Other events", "9.01": "Attached files",
}
