# How Trace fits together

Parts marked "planned" do not exist yet.

```mermaid
flowchart TD
  B[Your browser: React chat page] --> C[Caddy: the only public door]
  C -->|/api| S[Go server: login, chat]
  S --> P[(Postgres)]
  S --> F[Safe fetcher: allowed sites only]
  F --> E[SEC filings; prices and news planned]
  W[Go worker: agent loop, planned] --> P
  W --> F
  W --> M[Model client, planned] --> L[Hosted or local model]
```

## What happens when you enter a ticker

1. Caddy passes the request to the Go server, which checks your login.
2. The server finds the company in the SEC's list, kept in memory for a day.
3. It asks the SEC for the company's filings and picks the 10 newest 8-K, 10-Q and 10-K.
4. It downloads the ones not already saved, three at a time, sharing one rate limit.
5. Each filing and its documents are saved in one transaction: all of it or none of it.
   That is why Stop, Ctrl+C or a crash never leaves half a filing.

Each document keeps the original file, its SHA-256 fingerprint and the extracted
text. Later, quotes will be checked against that saved text.

## Where the code lives

| Folder | Job |
|---|---|
| `internal/core` | Login, web API basics, safe fetching. Knows nothing about stocks. |
| `internal/core/quote` | Checks that a quote is really in a saved text. Not used by the site until phase 4's agent loop. |
| `internal/core/claims` | Decides which claims may be shown: checks the quotes, asks a model whether they support the claim, and allows one fix. Used by the agent loop. |
| `internal/core/agent` | The agent loop: a model looks things up, drafts claims and has them checked. Not used by the site until a model is chosen. |
| `internal/stockpack` | SEC client, saved filings and their API routes, and the agent's tools for listing and searching them |
| `internal/store`, `migrations` | Database connection and tables |
| `internal/app`, `cmd/server` | Settings, startup and clean shutdown |
| `web` | The chat page |

## Checking a claim (planned, phase 4)

```mermaid
flowchart LR
  U[Understand question] --> I[Investigate, 8 steps at most] --> D[Draft claims with quotes]
  D --> Q{Quote in saved text?}
  Q -->|yes| S{Quote supports claim?}
  S -->|yes| A[Label and answer]
  Q -->|no| X[Fix once or remove]
  S -->|no| X
```

The model may look things up 8 times and draft 10 claims. It can only quote
sources it looked up; if it found none, there is no answer to draft.

It has two tools so far: one lists a company's saved filings, the other finds the
parts of one document that best match some words, because a 10-K is too long to
show whole. Neither downloads filings.

Code answers the first question, and that part is built. Words, numbers and
capitals must match exactly; only spacing and the style of quote marks and
hyphens may differ. A quote can't start or end partway through a word or number.

A separate model call answers the second and can be wrong, so the page always
lets you open the source. It sees some text on each side of the quote, because a
"not" just before it changes the meaning. The steps around that call are built;
the model itself isn't chosen yet.

## From change to live site

CI runs today's checks. Everything after merging is planned for phase 2.

```mermaid
flowchart LR
  PR[Pull request] --> CI[CI checks] --> M[John merges] --> I[Images built] --> D[John presses deploy] --> H{Healthy?}
  H -->|no| R[Previous version returns]
```

## Phases

1. Ticker to saved filings
2. Live on the internet, backups, one-button deploy, agent workflow
3. Price moves explained by rules; test sets and eval report
4. Agent loop, job queue, saved steps, quote checker, live steps
5. Questions in plain language, follow-ups, comparisons
6. News search and trust labels
7. Easy self-hosting, automatic releases, model comparison and routing
8. k3s and Helm
