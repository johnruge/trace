# Trace

Trace grounds your AI agents in SEC filings. Ask what a US-listed company reported or
announced, and get the exact number or passage, with a link to check it.

    Microsoft earnings last quarter
    Nvidia guidance
    Has Tesla changed leadership recently?

## How it works

1. **Reads the question:** rules pick out the company, topic and dates.
2. **Finds the filings:** it searches those saved on your computer, and downloads missing
   ones from the SEC.
3. **Returns the proof:** the number or the company's own words, and the source link.

| Good at | Doesn't do |
|---|---|
| Results: revenue, income, earnings per share, cash | Summaries or opinions |
| News: leaders, directors, dividends, buybacks, debt, guidance, votes | Share prices, forecasts or advice |

It can miss things, most often acquisitions and lawsuits. [Everything you can ask](docs/asking.md)

## Set it up

You need a Mac or Linux with Git and [Docker](https://docs.docker.com/get-started/get-docker/).

    git clone https://github.com/johnruge/trace.git && cd trace
    make setup                   # asks for your name and email, which the SEC requires
    docker compose up --build    # the first start takes a few minutes

## Use it

- **Browser:** http://localhost:8080
- **Claude Code:** `claude mcp add --scope user --transport http trace http://localhost:8080/mcp`
- **Other agents:** connect over MCP to `http://localhost:8080/mcp`. The agent must run on your computer.
- **Script:** `curl "http://localhost:8080/api/find?q=microsoft+earnings+last+quarter"`

Agents get two tools: `search_filings` finds the proof, and `read_document` reads around it.

## Good to know

- **Stop:** `docker compose stop`. Your filings are kept.
- **Update:** `git pull`, then `docker compose up --build`.
- **Settings:** see [.env.example](.env.example).
- **Problems or ideas:** [open an issue](https://github.com/johnruge/trace/issues/new/choose). Issues are public, so leave out your email.

## Work on it

You need Go 1.24 or later and Node 24.

    cd web && npm ci && cd ..
    make -j4 check    # every test and check
    make score        # with Trace running: compares answers with an answer key

[How it fits together](docs/architecture.md) · [Plan](docs/plan.md) · [Decisions](docs/decisions/)

[MIT licence](LICENSE). Not investment advice.
