# Trace

An open-source research agent that shows its evidence. Its first question is
"why did this stock move?"

The goal: **every claim links to a real quote you can check, and Trace tells you
how strong the evidence is.** It does not claim to prove why a price moved.

## What works today

- **Read filings.** Enter a stock ticker to see the company's 10 most recent 8-K,
  10-Q and 10-K filings, including 8-K press releases.
- **Ask a question.** An AI model that you choose searches those filings and makes
  claims. Trace removes every claim whose quote isn't really in the filing, or that
  a second check says it doesn't support. Click a quote to see it in the filing.

**Not yet:** this has only been tested with a scripted stand-in, never with a real
model. There are no share prices or news, so Trace doesn't know whether or when a
price moved. The second check is itself a model, and can be wrong.

## Run it

You need Docker with Compose.

1. `make setup` asks for your contact details (the SEC requires them) and a password.
2. `docker compose up --build`
3. Open http://localhost:8080

To look around with invented data, no SEC, no AI and no cost, run this instead of
step 2, then ask "Why did Demo Motors fall?":

    docker compose -f compose.yaml -f compose.demo.yaml up --build

Your data stays in a Docker volume. `docker compose down` keeps it.

## Answer questions

Trace only looks up tickers until you add a model to `.env`. Any server that speaks
the OpenAI chat format works, hosted or on your own computer. [.env.example](.env.example)
lists the settings. You must also say what the model costs and the most it may spend
on one question and in 24 hours; without those limits, no model is called.

Your questions and parts of the filings are sent to that model's server.

## Back it up

With Trace running:

    scripts/backup.sh                              # saves a file in backups/
    scripts/restore.sh backups/trace-<date>.dump   # replaces the database with it

Restoring stops the site for a few seconds, keeps the replaced database under
another name, and means logging in again. A backup doesn't include `.env`.
Backups stay on this computer, so copy them somewhere else too.

## Change your password

    scripts/change-password.sh

It ends every login and leaves your data and other settings alone.

## Work on it

You also need Go 1.24 or later (it fetches the exact version itself) and Node 24.

    cd web && npm ci && cd ..
    make -j4 check    # everything CI runs

Tests use an invented SEC and a throwaway database. They never contact the real SEC.

- [How it fits together](docs/architecture.md)
- [What comes next](docs/plan.md)
- [Why it is built this way](docs/decisions/)

MIT licensed. Not investment advice.
