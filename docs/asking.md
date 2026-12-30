# What you can ask

Name one company, say what you want to know, and add a time if you like. Trace
reads the question with fixed rules, not AI, and shows how it was read.

## What Trace is good at

Two kinds of question, which are measured against an answer key with `make score`:

- **What did a company report?** `Microsoft earnings last quarter` gives revenue,
  operating income, net income and earnings per share in one reply, each with the year
  before, and what the company said about them. `Ford revenue, net income and EPS 2025`
  works too. A number that wasn't found is listed as missing. One other topic can come with
  the figures, as in `Netflix cash and debt`: then you get the numbers, and passages about the debt.
- **What did it officially announce?** Changes of officers and directors, dividends, share
  buybacks, new debt, guidance and shareholder votes.

The other topics below still work, but their results are marked as leads (`lead` in the
web API): places to start reading, which can leave out something important. That includes
acquisitions, where most of the news is outside the sections Trace can rely on.

## How to write it

Write it as you would say it: `What did Costco earn last quarter?` or `Which executives
left Tesla in the second half of 2026?`. Extra words rarely hurt. "Versus a year ago"
isn't needed, because each figure comes with the one from a year before.

Small slips are fine: `earning` means earnings, and `guidence` is read as guidance.
Trace corrects one wrong, missing or swapped letter, only in the words that decide what
a question is about, and says so. The list is in `internal/stockpack/ask/spelling.go`.

- **Company:** a name (`Tesla`), a ticker (`TSLA`), or `$NOW` when the ticker is also a word.
- **Form:** `8-K` (news), `10-Q` (quarter) or `10-K` (year). An 8-K section number such as `5.02` works too.
- **Time:** `2024`, `Q3 2024`, `fiscal 2024`, `since March`, `last quarter`, `Oct 29, 2024`, `from 2021 to 2023`,
  `second half of 2026`.
  Without one, the newest comes first. "Recently" means the last 90 days, or the newest report for figures, 10-Ks and 10-Qs.
- **Anything else** is searched for as words: `Apple 10-K supply chain risks`.

"In 2024" means *filed* in 2024 for events, such as a new CEO. For figures and
reports it means *about* 2024, even if filed in 2025.

**"Q1" is the company's own first quarter**, the one it calls that in its reports. Many
companies start their year in another month: Apple's Q1 2026 ended in December 2025.
"2025" is its own year in the same way. Without a year, "Q1" is the newest one reported.
The answer shows the exact days. If the calendar has a different Q1, it says so and
offers a link to it, or you can write `calendar Q1 2026`. Months, dates and words such
as "this year" always follow the calendar. So do events: `Apple dividend Q1 2026` looks
for news filed from January to March.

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

Only some reports have every figure. A company never says its fourth quarter's earnings
per share in the machine-readable data, so Trace reads that from the results
announcement, and only when the numbers there agree with what is already known.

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
