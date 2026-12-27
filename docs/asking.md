# What you can ask

Name one company, say what you want to know, and add a time if you like. Trace
reads the question with fixed rules, not AI, and shows how it was read.

- **Company:** a name (`Tesla`), a ticker (`TSLA`), or `$NOW` when the ticker is also a word.
- **Form:** `8-K` (news), `10-Q` (quarter) or `10-K` (year). An 8-K section number such as `5.02` works too.
- **Time:** `2024`, `Q3 2024`, `fiscal 2024`, `since March`, `last quarter`, `Oct 29, 2024`, `from 2021 to 2023`.
  Without one, the newest comes first. "Recently" means the last 90 days, or the newest report for figures, 10-Ks and 10-Qs.
- **Anything else** is searched for as words: `Apple 10-K supply chain risks`.

"In 2024" means *filed* in 2024 for events, such as a new CEO. For figures and
reports it means *about* 2024, even if filed in 2025.
"Quarter ended June 30, 2024" means the report about that quarter. Figures are always
looked up by the time they cover, never by when they were filed.

## Topics

| ID | Topic | Example |
|---|---|---|
| leadership | Leadership changes | `has Tesla changed leadership recently?` |
| board | Board of directors | `JPMorgan board of directors changes this year` |
| pay | Executive pay | `Tesla executive pay 2025` |
| earnings | Earnings announcement | `Costco earnings` |
| guidance | Guidance | `Moderna guidance for next year` |
| deal | Mergers and acquisitions | `Microsoft acquisition of Activision` |
| agreement | Major agreements | `Palantir government contracts` |
| bankruptcy | Bankruptcy | `GameStop bankruptcy` |
| cyber | Cybersecurity incident | `Did Microsoft report a data breach?` |
| borrowing | New debt | `Pfizer total debt` |
| default | Default on debt | `Opendoor covenant breach` |
| layoffs | Layoffs and restructuring | `Intel layoffs in the past 6 months` |
| impairment | Write-downs | `Intel write-downs 2024` |
| delisting | Stock listing | `GameStop delisting` |
| offering | Share sales | `GameStop stock offering` |
| auditor | Auditor | `Has SMCI changed its auditor?` |
| restatement | Restated accounts | `Super Micro restated results` |
| control | Change of control | `Snap change of control` |
| bylaws | Bylaws and charter | `Disney bylaws` |
| split | Stock split | `Nvidia stock split` |
| vote | Shareholder votes | `Tesla annual meeting 2025` |
| ethics | Code of ethics | `Boeing code of ethics` |
| buyback | Share buybacks | `Apple buyback 2025` |
| dividend | Dividends | `Bank of America dividend last 3 years` |
| legal | Legal proceedings | `Google antitrust since August` |
| risks | Risk factors | `Exxon risk factors climate` |
| business | What the company does | `what does Uber do?` |
| properties | Properties | `Tesla factories` |
| discussion | Management's discussion | `Tesla gross margin 2024` |
| market-risk | Interest and currency risk | `Coca-Cola currency risk` |
| controls | Internal controls | `Boeing material weakness` |
| accounting | Accounting policies | `Apple revenue recognition` |

## Figures

| ID | Figure | Example |
|---|---|---|
| revenue | Revenue | `Tesla revenue last quarter` |
| net_income | Net income | `What was Apple's net income in 2023?` |
| eps | Earnings per share | `Walmart eps latest` |
| operating_income | Operating income | `Amazon operating income Q3 2024` |
| gross_profit | Gross profit | `Nike gross profit last year` |
| rnd | Research and development | `How much does Meta spend on R&D?` |
| operating_cash | Operating cash flow | `Netflix operating cash flow 2024` |
| capex | Capital expenditures | `Microsoft capex fy24` |
| cash | Cash | `Tesla cash on hand` |
| assets | Total assets | `Citigroup total assets` |
| liabilities | Total liabilities | `Ford liabilities 2023` |
| equity | Shareholders' equity | `Tesla shareholders' equity` |
| inventory | Inventory | `Target inventory` |
| shares | Shares outstanding | `Apple shares outstanding` |

`Tesla energy storage revenue` shows passages, not a figure: the reported total is for the whole company.

## What you can't ask

- **Several companies, or all of them.** Trace looks into one at a time.
- **Share prices, or why a price moved.** Filings don't say. For "why", you get the filings from around that time.
- **What to buy or sell.** Trace only shows what companies wrote.
- **Proxy statements, insider trades, call transcripts, S-1s and foreign reports (20-F, 6-K).** Trace reads only forms 8-K, 10-Q and 10-K.
- **Private companies.** They aren't on the SEC's list.
- **To leave something out.** "Excluding earnings" is ignored, and the answer says so.
- **Other languages.** Filings are in English, so other words find nothing.

## Adding a topic

1. Add an entry to `internal/stockpack/topics/topics.go`: the words people use (`Say`) and where in the filings to look.
2. Add an example to the table above. A test checks that it works.
3. Add a few questions to `internal/stockpack/ask/testdata/corpus.txt`, then run
   `go test ./internal/stockpack/ask -run TestCorpus -write` and check each changed line.

A figure also needs an entry in `figureWords` (`internal/stockpack/ask/vocabulary.go`) and one in the `figures` package.
