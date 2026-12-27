# Decisions

Each entry says what we chose, why, what it costs, and when to reconsider.

## 1. One Go program, run two ways
The site and the worker that answers questions are the same program and image,
started with different commands in separate containers. A crash or a slow answer
in one doesn't stop the other. Looking up a ticker still happens in the site, so
closing the page stops that work; what was finished stays saved.

The queue for the worker is a Postgres table, not a separate queue program: one
less thing to run, back up and secure. The cost: workers ask for work every two
seconds instead of being told. **Reconsider** if many workers share the queue.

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

## 11. Money is set aside before each model call
A call's cost is known only afterwards, so checking what was already spent could
let the last call go far over a limit. Trace first records the most the call could
cost, and corrects it later. A crash leaves the higher number. The day is the last
24 hours, so the limit can't be spent twice around midnight. The cost: Trace can
stop a little before the limit is really reached.

## 12. The model answers in plain JSON, not with built-in tool calls
Many servers support tool calls or fixed answer formats, but each a little
differently, and local models often don't. Asking for one JSON object works
everywhere. The cost: a weak model sometimes answers with something else, so Trace
asks a second time and then gives up. **Reconsider** if that happens often.

## 13. Rules find the company, not the model
Matching tickers and names from the SEC's list is free, instant and the same every
time, and a mistake here would send the agent to the wrong filings. When it finds
none or several, Trace asks. The cost: nicknames that the list doesn't have, such
as "Big Blue", aren't understood. **Reconsider** with real questions in phase 5.
