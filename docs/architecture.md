# How Trace fits together

```mermaid
flowchart TD
  P[A person: the web page] --> C[Caddy: the only public door]
  A[An AI agent: web API or MCP] --> C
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
   downloaded, and everyone asking for the same one waits for the same download. If it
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
| `internal/core/httpapi` | Who is asking, the public list, limits. Knows nothing about stocks. |
| `internal/core/accounts` | Optional accounts and saved questions |
| `internal/core/mcp` | The standard way for AI apps to call a tool |
| `internal/core/fetch` | Safe downloads: allowed sites only, one shared speed limit |
| `internal/core/quote` | Finds a quote in a text. Not used right now. |
| `internal/app`, `cmd/server` | Settings, startup and clean shutdown |
| `cmd/score` | Asks a running copy questions with known answers, and counts |
| `web` | The page |

## Limits

| What | Without an account | With one | Whole site |
|---|---|---|---|
| Searches | 30 a minute | 120 a minute | 4 large texts at once |
| Reading documents | 60 a minute | 240 a minute | |
| New downloads | 150 an hour | 600 an hour | 2 at once; 5,000 SEC requests and 2 GB a day |
| New accounts | 3 a day | | 500 a day |

One visitor can use at most a tenth of the site's day, or a quarter with an account.
The site's daily limits are settings (`.env.example`) and are kept in the database,
so a restart doesn't reset them. Keeping companies ready doesn't count towards them.
All downloads together stay under 5 requests a second, as the SEC asks.

## Backups

`scripts/backup.sh` saves everything except logins to one file, then reads it
back to check it. `scripts/restore.sh` loads a file into a new database beside
the current one and swaps their names only if all of it loaded. If the tables
then can't be updated, it swaps back. CI restores a backup on every pull
request. Running it on a schedule and copying files to another machine are
planned.

## From change to live site

CI runs today's checks. `scripts/deploy.sh` does the last two steps on the machine
that hosts Trace. Building the images on GitHub is planned.

```mermaid
flowchart LR
  PR[Pull request] --> CI[CI checks] --> M[John merges] --> I[Images built] --> D[John presses deploy] --> H{Healthy?}
  H -->|no| R[Previous version returns]
```

The script is given a server image and a Caddy image. It then:

1. Backs up the database.
2. Updates the tables while the old version keeps serving. If that fails, the
   old version is never touched.
3. Starts the new version and waits for both health checks. Caddy's passes only
   if it has the page and can reach the server.
4. Brings the old version back if either check fails or the script is stopped.

Going back never undoes a table change. That is safe only because every
migration must also work with the version before it.

## What comes next

Trace had an AI part that wrote answers. It was removed on purpose: see decision 11.
Its tables are still in the database and can go in a later release.

The tasks and the decisions they wait for are in [the plan](plan.md).
