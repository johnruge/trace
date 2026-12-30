# Decisions

Each entry says what we chose, why, what it costs, and when to reconsider.

## 1. One Go program
Answering questions and downloading filings happen in the same program. It is
simpler to run and debug. A download belongs to the server, not to the page that
asked, so closing the page doesn't stop it and others can wait for the same one.
The cost: a restart forgets what was in line, and the next question starts it again.

## 2. The SEC rate limit lives in Postgres
Everything that contacts the SEC shares one limit that leaves 220 ms between
requests. At 200 ms, six could land within one second. The SEC counts all your
machines together, so every program that uses the database takes turns. The cost:
one small database write before each request, and no downloads while the
database is down.

## 3. A refusal pauses everything
After a 403 or 429, Trace stops contacting the SEC for at least 10 minutes.
Repeated knocking is how an address gets banned. The pause is saved with the
rate limit, so restarting doesn't end it early. The cost: one odd refusal
blocks new downloads for a while.

## 4. Postgres, with two limited roles
`trace_owner` changes tables; `trace_app` is what the server uses. The app can add
evidence but cannot edit or delete it, so a bug can't rewrite a source. The
cost: every new table needs its own GRANT.

## 5. Check addresses when dialling, not before
The fetcher allows named hosts only, and also checks the final IP address at the
moment of connecting. Checking only the name would miss a public name that
points at a private machine.

## 6. Sessions in the database, not signed tokens
No longer used: there are no logins since decision 22.

## 7. React with Vite, not Next.js
Go is already the server, and plain files are simple for Caddy to serve. The cost:
a program that only downloads the page sees almost nothing, so agents get their own
ways in (decision 17).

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
to a later day than the one the news moved. **Reconsider** if Trace
ever uses news with its own times, or if the exchanges change their hours.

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

## 13. Searching needs no account
The filings are public, and a login would keep out the people and agents this is
for. Every address is on one short list in `internal/core/httpapi`, and each has a limit.
Another website can't use up your downloads through your browser: such requests are
answered from saved filings only.

## 14. An account is one private key
Undone by decision 22.

## 15. The largest companies are ready ahead of time
Downloading is the slow part, so the newest filings of the largest companies are
saved before anyone asks, and checked for new ones every hour. Downloads for a question
always go first. The cost: disk space, and an answer can miss a filing from the last
hour. Every answer says when the SEC's list was last checked.

## 16. Lists may be replaced; filings may not
The SEC's lists of companies, filings and figures change all the time, so Trace keeps
only the newest copy, cut down to what it uses. Filings are evidence and are never
changed. A figure therefore always links to the filing it came from.

## 17. Agents get the same answers as the page
The web API, the MCP address and the page call the same function, so they can't
disagree. MCP is written by hand, about one file, because the part Trace needs is
small. It supports the newest version and the two before it. The cost: when the
standard changes, we have to follow.

## 18. The filing itself is shown, in a locked frame
People need to see tables as the company laid them out. The saved file is cleaned
of scripts, images and links, and then shown in a frame where the browser allows
nothing to run or load. The cost: logos are missing. The plain text is one click
away, and is what positions are counted in.

## 19. Announced numbers are recognized by last year's
Results are announced days or weeks before the report with machine-readable figures.
The announcement's tables have no tags, and every company names its rows differently.
But they show last year's number beside the new one, and last year's is already known.
So a row with exactly that number is the right one. If two rows disagree, or a column
can't be explained, Trace says the number is missing. Once the report is out, both numbers
are known, and a row with the two side by side is the second source. The cost: some announcements
can't be read until the report is out, about one number in five.

Checked against the later reports of 173 companies. On the last 73, which the rules had
never seen, 5 of 418 numbers were wrong at first, from two mistakes that are now fixed.
So a new layout can still fool it, in perhaps 1 of 100. That is why each number comes
with its row, and is marked `announced` until the report replaces it. **Reconsider** if
that isn't rare enough: then the report should be the only source.

## 20. Two kinds of question come first
Trace was measured on 36 large companies. It does well on what a company reported, and
on news that has its own 8-K section, such as new directors and debt. It does badly on
acquisitions, which are mostly mentioned inside other announcements. So the page, the
docs and the descriptions for agents lead with the first two. Other topics still work,
but their results are marked as leads. The cost: more kinds of answer to explain.
**Reconsider** when a topic is measured and does well, or when leads turn out to mislead.

## 21. A named quarter is the company's own
"Apple Q1 earnings" used to give two quarters: Apple's own first quarter, which ends in
December, and its second, which the calendar calls Q1. That was meant to be safe, but it
looked like a mistake, and a program could pick the wrong one. Now a named quarter or
year means what the company calls it, as its reports and most news do. The answer shows
the days, and links to the calendar's one when it is different. The cost: comparing two
companies' "Q1" can compare different months, unless you say "calendar".
**Reconsider** if Trace learns to compare companies.

## 22. No accounts
An account gave 4 times the limits and kept someone's questions for 30 days. Searching
never needed one, and the page already keeps the last 8 questions in the browser. So
accounts mostly added keys and questions to protect. Now the server
stores nothing about who asks. The cost: recent questions don't follow you to another
device. Since decision 23 only one person uses each copy, so there is nobody to tell
apart.

## 23. Everyone runs their own copy
The plan was one public site. But the SEC gives each user one allowance, so all visitors
would share it, and a server costs money before anyone has shown they want one. Agents
also get faster answers from a copy on the same computer. So Trace is something to
download. For a short while there was also a demo site with saved answers. It couldn't
answer a visitor's own question, so it was removed: the README says the same with less to
keep up to date.

What only a public server needed is gone: the deploy and backup scripts, HTTPS settings,
and separate allowances for each visitor. Those held back the one person using a copy,
who got a tenth of its downloads. What came instead is a check that only the owner's
computer can reach it. The cost: trying your own question needs Docker, and agents on
websites can't connect. **Reconsider** if people ask for a hosted copy. The scripts are in
the history, up to commit c8ef37b.
