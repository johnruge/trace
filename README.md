# Trace

What did a company report, and what did it officially announce? Trace is a free search
tool for SEC filings that you run on your own computer, for yourself and your AI agents.
Ask in plain words, and it points at the exact figure or passage in the exact filing.

There is no AI inside it. Rules find the place; you or your agent read the source.

    Microsoft earnings last quarter
    has Tesla changed leadership recently?
    Coca-Cola dividend this year

[Everything you can ask](docs/asking.md)

It is best at reported results, and at official news: leaders, directors, dividends,
buybacks, debt, guidance and votes. It can miss things, and it has no share prices,
forecasts or advice.

## Run it

You need Git and Docker with Compose, on a Mac or Linux.

1. `git clone https://github.com/johnruge/trace.git && cd trace`
2. `make setup` asks for your name and email. The SEC asks automated tools to say who is
   using them, and they are sent only there.
3. `docker compose up --build`
4. Open http://localhost:8080

Everyone runs their own copy because the SEC gives each user one allowance, 10 requests a
second. Your copy has its own, keeps filings on your disk so that answers are fast, and
sends your questions nowhere.

It starts by downloading the newest filings of the 25 largest companies, which takes
some minutes. You can already ask; anything that isn't saved yet is fetched first.
`KEEP_READY` in `.env` changes how many.

To look around with invented data and no contact with the SEC, run this instead of
step 3, then ask about `DEMO`:

    docker compose -f compose.yaml -f compose.demo.yaml up --build

It uses the same address, so stop it (Ctrl+C) before starting the real one. It has
its own database.

Your data stays in a Docker volume. `docker compose down` keeps it.

## Use it from an agent

| Way in | Address |
|---|---|
| MCP, for Claude Code and other apps | `/mcp` |
| Web API | `/api/find?q=...`, described in `/openapi.json` |
| Introduction for agents | `/llms.txt` |

For Claude Code, in all your projects:

    claude mcp add --scope user --transport http trace http://localhost:8080/mcp

The agent must run on the same computer. One on a website, such as ChatGPT in the
browser, can't reach your copy.

## If something goes wrong

[Open an issue](https://github.com/johnruge/trace/issues/new/choose). A wrong or missing
answer is the most useful thing to report. Issues are public, so leave out your email
and `.env`.

## Back it up

With Trace running:

    scripts/backup.sh                              # saves a file in backups/
    scripts/restore.sh backups/trace-<date>.dump   # replaces the database with it

Restoring stops the site for a few seconds, and keeps the replaced database under
another name. A backup doesn't include `.env`.
Backups stay on this computer, so copy them somewhere else too.

## Put it online

You only need this to share one copy with other people.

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

The demo site is in `web/demo`: static pages with saved answers, and no server.
`cd web && npm run build-demo` builds it. With Trace running, `npm run save-demo` saves
new answers.

Tests use an invented SEC and a throwaway database. They never contact the real SEC.

- [How it fits together](docs/architecture.md)
- [What comes next](docs/plan.md)
- [Why it is built this way](docs/decisions/)

MIT licensed. Not investment advice.
