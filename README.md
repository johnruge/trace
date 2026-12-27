# Trace

An open-source tool for finding things in SEC filings, for people and for AI
agents. There is no AI inside it: rules find the filing, and you read the source.

## What works today

Enter a stock ticker to see the company's 10 most recent 8-K, 10-Q and 10-K
filings, including 8-K press releases, and read their text.

Being built next: plain questions, such as "has Tesla changed leadership
recently?", that lead straight to the passage. See [the plan](docs/plan.md).

## Run it

You need Docker with Compose.

1. `make setup` asks for your contact details (the SEC requires them) and a password.
2. `docker compose up --build`
3. Open http://localhost:8080

To look around with invented data and no contact with the SEC, run this instead of
step 2, then look up `DEMO`:

    docker compose -f compose.yaml -f compose.demo.yaml up --build

Your data stays in a Docker volume. `docker compose down` keeps it.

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
