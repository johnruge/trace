# Trace: the plan

Trace is a free, open source search tool for SEC filings. People run their own copy,
for themselves and their AI agents. Rules read the question and point at the exact passage or figure. There is
no AI inside it, and it never answers "yes" or "no": it shows where to look.

Tick a task in the pull request that finishes it.

## Built

- [x] Read a plain question: company, topic, figure, form and dates ([what can be asked](asking.md))
- [x] Find passages in 8-K, 10-Q and 10-K filings, by section and by words
- [x] Reported figures, such as revenue, with the filing they come from
- [x] Results in one reply: the main numbers, the year before, a second source, and what is missing
- [x] An answer key for 36 companies, and `make score` to measure Trace against it
- [x] Download what is missing when someone asks, within limits
- [x] Download the largest companies' filings ahead of time, and look for new ones hourly
- [x] No accounts: everyone gets the same limits, and questions stay in the browser
- [x] For agents: a web API with a description, `/llms.txt`, and an MCP address
- [x] A plain white page, and a viewer that shows the filing itself with the passage marked

- [x] A demo site with saved answers and set-up steps, and forms for reporting problems

## Before telling people about it

- [ ] Put the demo site on Vercel, and link to it from the README (**John**)

- [ ] Compare about 20 real filings with what Trace finds in them, by eye
- [ ] Compare figures for five real companies with their filings
- [ ] Connect Claude Code and one other local agent by hand

## Only if there is a shared public copy

- [ ] Choose a server and a domain (**John**)
- [ ] Choose where copies of the backups go (**John**), then run the backup every day
- [ ] `SEC_CONTACT` is a mailbox someone reads (**John**)
- [ ] On the live server, check that two visitors get separate limits, on IPv4 and IPv6

## Later, if people want it

- [ ] Remove the tables of the old AI part (`runs`, `run_steps`, `answers`, `model_calls`)
- [ ] Remove the tables of accounts (`accounts`, `questions`, `sessions`), in the release after they stopped being used
- [ ] Acquisitions: most are only mentioned inside other announcements, so they are leads for now
- [ ] Results announcements laid out as one long line, such as Tesla's and UnitedHealth's
- [ ] Proxy statements, for pay and board questions
- [ ] Foreign companies' forms, 20-F and 6-K
- [ ] Two companies side by side
- [ ] Share prices, so "why did it fall?" can start from the right day. Needs a price source (**John**)
- [ ] Build the images on GitHub, so a deploy only downloads them

## Decisions waiting for John

| Decision | Why it matters |
|---|---|
| Server and domain | Only for a shared copy. It costs money. The size decides how many companies can be kept ready |
| Backup location | A backup on the same machine is lost with it |
| Price source | Only if "why did it move" should work from prices |
