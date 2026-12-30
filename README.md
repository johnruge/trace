# Trace

Trace searches what US-listed companies told the SEC. Ask in plain words, and it shows the
number or passage, with a link to the filing. It is free, and runs on your own computer.

It is made for AI agents that need facts they can check, and has a page for people too.

    Microsoft earnings last quarter
    Nvidia guidance
    Coca-Cola dividend this year

**Status:** it works, and is paused. No new features are planned for now.

## There is no AI in it

Trace is a database search. It has no language model, and it never writes an answer of its
own. It follows fixed rules, so the same question about the same filings always gets the
same answer.

1. **It reads your question.** Rules pick out the company, the topic and the dates.
2. **It looks that up** in the filings saved on your computer, and downloads missing ones
   from the SEC.
3. **It shows you the place:** the number or the company's own words, and the filing.

| It can | It can't |
|---|---|
| Find reported results: revenue, income, earnings per share and more, with the year before | Explain, summarize or compare companies. That part is for you or your agent |
| Find official news: leaders, directors, dividends, buybacks, debt, guidance and votes | Give share prices, forecasts or advice |
| Open the filing around any passage, to read on | Catch everything. It is weakest on acquisitions and lawsuits |

[Everything you can ask](docs/asking.md)

## Set it up

You need a Mac or Linux with Git and [Docker](https://docs.docker.com/get-started/get-docker/).
Windows with WSL may work, but nobody has tried it.

1. Get it: `git clone https://github.com/johnruge/trace.git && cd trace`
2. Add your name and email: `make setup`. The SEC asks who is downloading, and only the
   SEC gets them.
3. Start it: `docker compose up --build`
4. Open http://localhost:8080

The first start takes a few minutes. It also begins saving the newest filings of the 25
largest companies, but you can ask about any company straight away.

## Use it

**In your browser:** type a question at http://localhost:8080.

**From a script:** `curl "http://localhost:8080/api/find?q=microsoft+earnings+last+quarter"`

**With an AI agent,** over MCP, the standard way for agents to call a tool. In Claude Code:

    claude mcp add --scope user --transport http trace http://localhost:8080/mcp

Then ask as usual: "Use trace to find when Apple announced its new CEO." The agent gets two
tools:

| Tool | What it does |
|---|---|
| `search_filings` | Takes a question, and returns numbers and passages with links to their filings |
| `read_document` | Returns more of a saved filing, to read around a passage |

Other agents that support MCP over HTTP need only the address, `http://localhost:8080/mcp`.
So far only Claude Code has been tried. The agent must run on your computer: one on a
website, such as ChatGPT in the browser, can't reach it. Agents can read how to use Trace at
`/llms.txt`, and programs at `/openapi.json`.

## Good to know

- **Why everyone runs their own:** the SEC gives each user 10 requests a second, which a
  shared site would use up. Your own copy is also faster, and sends your questions nowhere.
- **Stop:** Ctrl+C, or `docker compose stop`. Your filings are kept until you run `docker compose down -v`.
- **Update:** `git pull --ff-only`, then step 3 again.
- **Settings,** such as how many companies to save ahead of time, are explained in
  [.env.example](.env.example).

## Something wrong, or an idea?

[Open an issue](https://github.com/johnruge/trace/issues/new/choose). Wrong answers, set-up
trouble and ways to make it nicer to use all help. Issues are public, so leave out your email
and `.env`.

## Work on it

You also need Go 1.24 or later (it fetches the exact version itself) and Node 24.

    cd web && npm ci && cd ..
    make -j4 check    # everything CI runs
    make score        # with Trace running: how many of 36 companies' answers are right

Tests use an invented SEC and a throwaway database. They never contact the real SEC.
`compose.demo.yaml` starts Trace with that invented SEC, for the start test.

- [How it fits together](docs/architecture.md)
- [What is built, and what could come next](docs/plan.md)
- [Why it is built this way](docs/decisions/)

## Licence

Open source under the [MIT licence](LICENSE). Not affiliated with the SEC. Not investment advice.
