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
   The time the SEC accepted each one comes from the filing's own page.
5. Each filing and its documents are saved in one transaction: all of it or none of it.
   That is why Stop, Ctrl+C or a crash never leaves half a filing.

If the SEC refuses or can't be reached, the page shows the filings saved earlier
and says that newer ones couldn't be checked. Trace remembers which tickers a
company was looked up by, so this works after a restart too.

Each document keeps the original file, its SHA-256 fingerprint and the extracted
text. Later, quotes will be checked against that saved text.

## Runs and saved steps (phase 4, not used by the site yet)

A run is one question for the agent. It waits in a Postgres table until a worker
takes it. The code is in `internal/core/runs`.

- Each finished step is saved with what it returned. After a crash or restart,
  the next worker reuses the saved steps and does only the rest.
- A worker holds a run for five minutes. Starting or saving a step starts that again.
  If the time runs out, another worker may take the run, and the first one can no
  longer save anything to it.
- A run that crashes its worker three times is marked as failed.
- `GET /api/runs/{id}` says how a run is going and which steps are finished.
  `POST /api/runs/{id}/stop` ends it for good. Its worker looks every two seconds,
  and drops the step it was on. Finished steps stay saved.
- At most five runs wait or work at once. A run that fails keeps a short reason
  for the page; the details go only to the log.

`internal/core/answers` joins the agent to this queue. Every model call and
lookup is a step, so a restart never pays for the same call twice. A lookup saves
which sources it found and what the model was shown, not the sources' text, which
is loaded again when needed. The answer is saved once and can't be changed: each
claim with its quotes and where they are, and each removed claim with the reason.

## Where the code lives

| Folder | Job |
|---|---|
| `internal/core` | Login, web API basics, safe fetching. Knows nothing about stocks. |
| `internal/core/quote` | Checks that a quote is really in a saved text. Not used by the site until phase 4's agent loop. |
| `internal/core/claims` | Decides which claims may be shown: checks the quotes, asks a model whether they support the claim, and allows one fix. Used by the agent loop. |
| `internal/core/agent` | The agent loop: a model looks things up, drafts claims and has them checked. Not used by the site until a model is chosen. |
| `internal/core/answers` | Runs the agent for a question in the queue, saves each step and the answer |
| `internal/core/model` | Calls the language model and enforces the spending limits |
| `internal/stockpack` | SEC client, saved filings and their API routes, and the agent's tools for listing and searching them |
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

## Talking to a model

`internal/core/model` speaks the OpenAI chat format, so a hosted or a local model
works by changing settings. It is separate from the evidence fetcher, because a
local model has a private address.

- Everything copied from a document is sent as JSON values in the user message.
  The instructions never contain it, and say that it is information only.
- Before each call, the most it could cost is set aside in Postgres. If that
  would pass the limit for the question or for the last 24 hours, the call isn't
  made. Afterwards the real cost, tokens and time are saved.
- If Trace can't tell what a call cost, the higher amount stays.
- A busy server is tried three times. A call that may have been paid for isn't
  repeated. The key never reaches the log or an error message.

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

The phases, their tasks and the decisions they wait for are in [the plan](plan.md).
