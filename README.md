# Trace

What did a company report, and what did it officially announce? Trace is a free search
tool for SEC filings, for people and for AI agents. Ask in plain words, and it points at
the exact figure or passage in the exact filing.

There is no AI inside it. Rules find the place; you read the source.

    Microsoft earnings last quarter
    has Tesla changed leadership recently?
    Coca-Cola dividend this year

[Everything you can ask](docs/asking.md)

## Run it

You need Docker with Compose.

1. `make setup` asks for your contact details, which the SEC requires.
2. `docker compose up --build`
3. Open http://localhost:8080

It starts by downloading the newest filings of the 25 largest companies, which takes
some minutes. You can already ask; anything that isn't saved yet is fetched first.
`KEEP_READY` in `.env` changes how many.

To look around with invented data and no contact with the SEC, run this instead of
step 2, then ask about `DEMO`:

    docker compose -f compose.yaml -f compose.demo.yaml up --build

It uses the same address, so stop it (Ctrl+C) before starting the real one. It has
its own database.

Your data stays in a Docker volume. `docker compose down` keeps it.

## Use it from an agent

| Way in | Address |
|---|---|
| MCP, for Claude, ChatGPT and others | `/mcp` |
| Web API | `/api/find?q=...`, described in `/openapi.json` |
| Introduction for agents | `/llms.txt` |

For Claude Code: `claude mcp add --transport http trace http://localhost:8080/mcp`

## Back it up

With Trace running:

    scripts/backup.sh                              # saves a file in backups/
    scripts/restore.sh backups/trace-<date>.dump   # replaces the database with it

Restoring stops the site for a few seconds, keeps the replaced database under
another name, and means signing in again. A backup doesn't include `.env`.
Backups stay on this computer, so copy them somewhere else too.

## Put it online

On the server, after `make setup`, add these lines to `.env`:

    COMPOSE_FILE=compose.yaml:compose.live.yaml:compose.public.yaml
    SITE_ADDRESS=trace.example
    PUBLIC_ORIGIN=https://trace.example

Build the version, with a new number each time, and put it live:

    docker build --target server -t trace-server:1 .
    docker build -f web/Dockerfile -t trace-web:1 .
    scripts/deploy.sh trace-server:1 trace-web:1

If the new version isn't healthy, the old one comes back. Only ports 80 and 443 are open.

## Work on it

You also need Go 1.24 or later (it fetches the exact version itself) and Node 24.

    cd web && npm ci && cd ..
    make -j4 check    # everything CI runs
    make score        # with Trace running: how many of 36 companies' answers are right

Tests use an invented SEC and a throwaway database. They never contact the real SEC.

- [How it fits together](docs/architecture.md)
- [What comes next](docs/plan.md)
- [Why it is built this way](docs/decisions/)

MIT licensed. Not investment advice.
