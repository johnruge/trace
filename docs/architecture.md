# How Trace fits together

Parts marked "planned" do not exist yet.

```mermaid
flowchart TD
  B[Your browser: React chat page] --> C[Caddy: the only public door]
  C -->|/api| S[Go server: login, chat]
  S --> P[(Postgres)]
  S --> F[Safe fetcher: allowed sites only]
  F --> E[SEC filings; prices and news planned]
```

## What happens when you enter a ticker

1. Caddy passes the request to the Go server, which checks your login.
2. The server finds the company in the SEC's list, kept in memory for a day.
3. It asks the SEC for the company's filings and picks the 10 newest 8-K, 10-Q and 10-K.
4. It downloads the ones not already saved, three at a time, sharing one rate limit.
   The time the SEC accepted each one comes from the filing's own page.
5. Each filing and its documents are saved in one transaction: all of it or none of it.
   That is why Stop, Ctrl+C or a crash never leaves half a filing.

If the SEC refuses or can't be reached, the page shows the filings saved earlier
and says that newer ones couldn't be checked. Trace remembers which tickers a
company was looked up by, so this works after a restart too.

Each document keeps the original file, its SHA-256 fingerprint and the extracted
text. A quote is checked against that saved text.

## Where the code lives

| Folder | Job |
|---|---|
| `internal/core` | Login, web API basics, safe fetching. Knows nothing about stocks. |
| `internal/core/quote` | Checks that a quote is really in a saved text. |
| `internal/stockpack` | SEC client, saved filings and their API routes and word search inside a document |
| `internal/stockpack/moves` | Which filings came out in time to explain a day's price move. Not used by the site until there are prices. [How well it does](move-report.md) on invented examples. |
| `internal/store`, `migrations` | Database connection and tables |
| `internal/app`, `cmd/server` | Settings, startup and clean shutdown |
| `web` | The chat page |

## Backups

`scripts/backup.sh` saves everything except logins to one file, then reads it
back to check it. `scripts/restore.sh` loads a file into a new database beside
the current one and swaps their names only if all of it loaded. If the tables
then can't be updated, it swaps back. CI restores a backup on every pull
request. Running it on a schedule and copying files to another machine are
planned.

## From change to live site

CI runs today's checks. `scripts/deploy.sh` does the last two steps on the machine
that hosts Trace. Building the images and the button that starts it are planned
for phase 2.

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
