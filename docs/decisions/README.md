# Decisions

Each entry says what we chose, why, what it costs, and when to reconsider.

## 1. One Go program
Serving pages and downloading filings happen in the same program. It is simpler
to run and debug. The cost: a long lookup is tied to the open page, so closing it
stops the work; what was finished stays saved.

## 2. The SEC rate limit lives in Postgres
Everything that contacts the SEC shares one limit that leaves 220 ms between
requests. At 200 ms, six could land within one second. The SEC counts all your
machines together, so the site and a separate worker must take turns. The cost:
one small database write before each request, and no downloads while the
database is down.

## 3. A refusal pauses everything
After a 403 or 429, Trace stops contacting the SEC for at least 10 minutes.
Repeated knocking is how an address gets banned. The pause is saved with the
rate limit, so restarting doesn't end it early. The cost: one odd refusal
blocks lookups for a while.

## 4. Postgres, with two limited roles
`trace_owner` changes tables; `trace_app` runs the site. The app can add
evidence but cannot edit or delete it, so a bug can't rewrite a source. The
cost: every new table needs its own GRANT.

## 5. Check addresses when dialling, not before
The fetcher allows named hosts only, and also checks the final IP address at the
moment of connecting. Checking only the name would miss a public name that
points at a private machine.

## 6. Sessions in the database, not signed tokens
Logging out really ends a session, which a self-contained token can't do without
extra bookkeeping. The cost is one small query per request. Only a hash of the
cookie is stored.

## 7. React with Vite, not Next.js
Go is already the server. A private page gains little from server rendering, and
plain files are simple for Caddy to serve.

## 8. Quotes are checked against extracted text
Filings are messy HTML. We save the original for proof and a cleaned copy for
reading and matching. The cost: an extraction bug could change what a quote is
compared with, so the original is kept and text can be rebuilt from it.

## 9. Acceptance times come from the filing's own page
Whether a filing came out before or after the 4 pm close decides which day's
price it can explain. The SEC's filing list has a time for each filing, but
[people comparing it with the SEC's own pages](https://github.com/dgunning/edgartools/issues/1501)
found it hours off for some companies, by an amount that changes. So we read
"Accepted" on the filing's page, which is in New York time. The cost: one more
request for each new 10-Q and 10-K. **Reconsider** if the SEC fixes the list.

## 10. A filing can only explain the next close after it
A day's move runs from the previous close to that day's close, so only filings
accepted between the two are considered. Trading days come from the prices
themselves, which saves keeping a holiday calendar. The closing time is a rule:
4 pm, or 1 pm on [the three short days](https://www.nyse.com/markets/hours-calendars).
The cost: an 8-K can arrive days after the news it reports, and is then matched
to a later day than the one the news moved. **Reconsider** when news with its own
times is added in phase 6, or if the exchanges change their hours.

## 11. No AI inside Trace
Trace finds passages and figures by rules, and never writes an answer itself. It
is meant to be a tool: people read the passage, and their own AI agents can use it
too. That makes it free to run, quick, the same every time, and impossible to talk
into making something up. The cost: it can't explain or combine what it finds, and
understands only wording it has rules for. An earlier version had an agent with
its own model; it is in the history up to commit 26cfb84.

## 12. Rules find the company
Matching tickers and names from the SEC's list is free and instant, and a mistake
would lead to the wrong filings. When it finds none or several, Trace asks. The
cost: nicknames that the list doesn't have, such as "Big Blue", aren't understood.
