# How Trace fits together

```mermaid
flowchart TD
  P[You: the web page] --> C[Caddy: the only way in]
  A[Your AI agent: MCP or web API] --> C
  C --> S[Go server]
  S --> R[Reads the question by rules]
  R --> L[Library: saved filings, lists and figures]
  L --> D[(Postgres)]
  L -->|only what is missing, within limits| E[SEC]
  K[Keeps the largest companies ready] --> L
```

## What happens when someone asks a question

"Has Tesla changed leadership recently?"

1. **Read it** (`ask`). Rules find the company (Tesla), the topic (leadership) and the
   time (filed in the last 90 days). The page shows this reading, so a wrong one is
   easy to spot. Questions Trace can't answer stop here, with the reason.
2. **Pick the filings** (`find/choose.go`). The SEC's list of a company's filings
   already says each one's form, date and 8-K sections. Leadership changes are in
   section 5.02, so nothing else needs to be opened.
3. **Get what is missing** (`filings`). Most are already saved. Otherwise they are
   downloaded, and every question about the same one waits for the same download. If it
   takes too long, the reply says "fetching" and the page asks again.
4. **Find the passage** (`passages`). It finds the section inside the text, cuts it into
   paragraphs, and ranks them by the words that matter for the topic.
5. **Say what was searched.** An empty answer lists the filings and dates that were
   read. It never says "no".

A question about numbers, such as "Tesla earnings last quarter", goes another way:

1. Look in the figures that companies send in machine-readable form with their 10-Q and
   10-K (`figures`). Each comes with the same time a year earlier.
2. Open the results announcement for that quarter (an 8-K, section 2.02) and look for
   the same numbers in its tables: a second source. If it is newer than the last report,
   it is the only source, and the reply says so.
3. Quote what the company said about its results and what it expects next.
4. List every figure that was asked for and not found.

A table in an announcement has no tags. Trace recognizes the row by last year's number,
which it already knows, and refuses when anything is unclear
([decision 19](decisions/README.md)).

## Where the code lives

| Folder | Job |
|---|---|
| `internal/stockpack/topics` | What can be asked about, and where in a filing it is. Start here to add a topic. |
| `internal/stockpack/ask` | Reads the question |
| `internal/stockpack/find` | Puts it all together; web API and agent tools |
| `internal/stockpack/passages` | Finds sections and passages in a text |
| `internal/stockpack/figures` | Finds reported numbers, and the company's own quarters. `release.go` reads announcements. |
| `internal/stockpack/filings` | The library: what is saved, downloads and their limits |
| `internal/stockpack/sec` | Talks to the SEC, finds companies by name, cleans filings |
| `internal/stockpack/moves` | Which filings came out in time to explain a day's price move. Not used until there are prices. [How well it does](move-report.md) on invented examples. |
| `internal/core/httpapi` | The list of addresses, and limits. Knows nothing about stocks. |
| `internal/core/mcp` | The standard way for AI apps to call a tool |
| `internal/core/fetch` | Safe downloads: allowed sites only, one shared speed limit |
| `internal/core/quote` | Finds a quote in a text. Not used right now. |
| `internal/app`, `cmd/server` | Settings, startup and clean shutdown |
| `cmd/score` | Asks a running copy questions with known answers, and counts |
| `web` | The page |
| `web/demo` | The public demo site: the same results view with saved answers, and no server |

## Only this computer

Trace is for one person and their agents, on the computer it runs on.

- Caddy's port is open to that computer only. The Go server and the database have none.
- Caddy answers only to `localhost` and its other local names. Otherwise a website could
  point its own name at your computer and use Trace through your browser.
- A page on another website can't make Trace download anything: such requests are
  answered from saved filings.
- `make test-start` checks the first two on every pull request, by following the README.

## Limits

They stop an agent that is stuck in a loop from bothering the SEC or filling the disk.

| What | Limit |
|---|---|
| Searches | 120 a minute, with 4 large texts at once |
| Reading documents | 120 a minute |
| New downloads | 2 at once; 5,000 SEC requests and 2 GB a day |
| Requests to the SEC | under 5 a second; the SEC allows 10 |

The daily limits are settings (`.env.example`) and are kept in the database, so a restart
doesn't reset them. Keeping companies ready doesn't count towards them.

## The demo site

[trace-filings.vercel.app](https://trace-filings.vercel.app) is built from `web/demo`:
static files, with answers saved from a real copy by `web/demo/save.mjs`. It has no server
and can't answer anything else. Vercel rebuilds it whenever `main` changes, and its
security headers are in `web/vercel.json`.

## Updating a copy

`git pull` and a rebuild. The `migrate` step updates the tables before the server starts.
Every migration must also work with the version before it, so that going back to an older
commit works.

## What comes next

Trace had an AI part that wrote answers. It was removed on purpose: see decision 11.
Accounts were removed too: see decision 22. The tables of both are still in the
database and can go in a later release.

The tasks and the decisions they wait for are in [the plan](plan.md).
