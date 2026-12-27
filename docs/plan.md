# Trace: the plan

Build a research agent that shows its proof. Its first question is "why did this
stock move?" Every claim links to a real quote, and Trace says how strong the
evidence is. It never claims to prove why a price moved.

This file is the source of truth for what gets built and in what order. Each task
is one pull request, unless it says otherwise. To change direction, edit this file.

## How to use it

- **Take the first unticked task in "Order"** whose needs are all met. A task it
  needs must be merged or in an open pull request. A decision (D1 to D7) is met
  only when it is listed under "Decided".
- Tick the task in the same pull request that finishes it, and update
  `docs/architecture.md` if the design changed.
- If a task is too big for one pull request, split it here first.
- Don't add tasks to fill time. If every task left is waiting for a decision, stop.
- Tests never use a real model, a real price source or the real SEC.

## Order

1. Finish the agent with a stand-in model: 4.9, 4.10, 4.11, 4.12, 4.13, 4.14, 4.15,
   4.16
2. Small fixes worth having before going live: 1.2, 2.3
3. Go live: 2.4, 2.5, 2.6, 2.7
4. Real prices: 3.4, 3.5, 3.6, 3.7, 3.8
5. A real model: 4.17, 4.18
6. Phases 5 to 8, in order

If the next group is waiting for a decision, go on to the one after it.

## Decisions needed

| | Question | Suggestion | Holds up |
|---|---|---|---|
| D1 | Which server and domain? | One small Linux server that runs Docker | 2.5, 2.6, 2.7 |
| D2 | Where are images stored? | GitHub's registry, free for public repositories | 2.4 |
| D3 | Where do backup copies go? | Cheap file storage at a different company from the server | 2.7 |
| D4 | Which price source? | One that allows showing prices on a public site, adjusts for splits, has no missing days and includes a market index | 3.4 |
| D5 | Also list 8-Ks filed a few days after a move? | Yes, clearly marked as later | 3.6 |
| D6 | Which model, and how much may it spend in a day? | Start with one hosted model and a low daily limit | 4.17 |
| D7 | Which news source? | One whose terms allow links and short quotes | 6.1 |

## Decided

| Question | Choice | Why |
|---|---|---|
| Who uses it? | One person, behind a login | Keeps accounts and permissions out of the way |
| Search | Tools and word search, no vector database | Company, date and form already narrow it to a few documents. Add vectors only if tests show missed evidence |
| Models | Any server that speaks the OpenAI format | Hosted, or a local model, by changing settings |
| Where long work runs | A separate worker container | A crash there can't take the site down |
| Going live | A person presses deploy | A bad change that slipped through review can't publish itself |

The reasons behind the code are in [decisions](decisions/README.md).

## Phase 1: ticker to saved filings

- [x] **1.1 Look up a ticker.** Login, chat page, safe downloads, saved filings.
- [x] **1.2 Show saved filings when the SEC can't be reached.** Save the ticker
  with the company. If the SEC refuses or is down, show what is saved and say
  plainly that newer filings couldn't be checked.
  *Done when:* a saved company still works during a pause and after a restart.

## Phase 2: live on the internet

- [x] **2.1 Backup and restore.**
- [x] **2.2 Deploy script** that goes back if the new version is unhealthy.
- [x] **2.3 Change the password.** One command that replaces only the password hash
  in `.env`. Running setup again would also replace the database passwords and
  lock Trace out of its data.
  *Done when:* the new password works, the old one doesn't, old logins end, and
  the data is still there.
- [ ] **2.4 Build images after each merge.** Once the checks on `main` pass, store
  the server and Caddy images, tagged with the commit. Pull requests never get
  permission to store images. (needs D2)
- [ ] **2.5 Set up the server.** A short guide and script: firewall with only web
  and SSH ports open, SSH by key only, automatic security updates, Docker, HTTPS.
  (needs D1) *By hand: rent the server, point the domain at it, run the script.*
- [ ] **2.6 Deploy button.** A GitHub workflow started by hand and approved by the
  owner, one at a time. Its SSH key can run only the deploy script. (needs D1, 2.4,
  2.5) *By hand: add the key to GitHub. Do one practice rollback.*
- [ ] **2.7 Scheduled backups.** Daily, keep a set number, delete older ones, and
  copy each to another place. Also remove old images. Say so if a backup fails.
  (needs D1, D3, 2.5) *By hand: restore one copy on another machine.*

## Phase 3: price moves explained by rules

- [x] **3.1 Save when the SEC accepted each filing.**
- [x] **3.2 Rules for which filings came out in time.**
- [x] **3.3 Score the rules on invented questions.**
- [ ] **3.4 Get prices.** A client for the chosen source, through
  `internal/core/fetch`, with saved prices and a check for missing days. (needs D4)
- [ ] **3.5 Show a move on the page.** Pick a company and a day; see how much it
  moved and which filings came out in time, labelled "in time", never "the cause".
  Say when older filings may not be saved. (needs 3.4)
- [ ] **3.6 List later 8-Ks.** An 8-K can arrive up to four business days after its
  news. Show those separately, marked as later. The report in `move-report.md`
  must show the effect. (needs D5)
- [ ] **3.7 Compare with the market.** Show the index's move beside the stock's, so
  a market-wide fall isn't blamed on a routine filing. (needs 3.4)
- [ ] **3.8 Real questions.** Score the rules on 50 real moves. (needs 3.4)
  *By hand: decide the true reason for each. Keep 15 of them outside the
  repository, so nobody can build towards those answers.*

## Phase 4: the agent

Done:

- [x] **4.1 Job queue and saved steps.**
- [x] **4.2 Stop a run and follow its steps.**
- [x] **4.3 One SEC rate limit for every program.**
- [x] **4.4 Check that quotes are real.**
- [x] **4.5 Keep only supported claims.**
- [x] **4.6 The agent loop.**
- [x] **4.7 Tools to list and search saved filings.**
- [x] **4.8 Tests that start the whole server.**

- [x] **4.9 Save the agent's work as steps.** Every model call and lookup goes
  through `runs.Step`. A lookup saves the source's ID and what was shown, not
  another copy of the filing.
  *Done when:* a run stopped at any step carries on and gives the same answer,
  without repeating a saved call.
- [x] **4.10 Save the answer.** Store kept claims with where each quote is, and
  removed claims with the reason. The app may add answers but never change them.
  (needs 4.9)
- [x] **4.11 The worker.** A `server worker` command and its own container, with no
  open port. It takes runs from the queue, fetches the company's newest filings as
  the first step, then runs the agent. (needs 4.10)
- [x] **4.12 Start a run.** A route behind login that adds a question to the queue,
  with a limit on how many can wait. If no model is set, it says so and adds
  nothing. (needs 4.11)
- [x] **4.13 Watch it work.** The page shows steps as they finish, has a Stop
  button, and still shows the run after a refresh. Only the demo uses the stand-in
  model, and the page says so. (needs 4.12)
- [x] **4.14 Show the answer.** Each claim with its quotes; clicking one opens the
  filing at that place. "No evidence found" is a normal answer. Causes are always
  "likely". (needs 4.13)
- [x] **4.15 The model client.** Speaks the OpenAI format, set by `MODEL_URL`,
  `MODEL_NAME` and `MODEL_KEY`. Separate from the evidence downloader, because a
  local model has a private address. Filing text is passed as information, never as
  instructions. The key never reaches logs or the page. Records tokens, time and
  cost for each call. Tested against a fake server. (needs 4.9)
- [x] **4.16 Spending limits.** A limit for each run and each day, checked before
  every call and shared by all workers. With no limit set, no model is called.
  (needs 4.15)

Then, with a real model:

- [ ] **4.17 Turn it on.** Try real questions, and improve the first prompts in
  `internal/core/model/agent.go`. (needs D6,
  4.14, 4.16) *By hand: add the key, and read the first answers closely.*
- [ ] **4.18 Score the agent.** On the questions from phase 3: the rules, the agent,
  and the same model without tools. Include moves from after the model was trained.
  Also test the support check on claims with known answers. (needs 3.8, 4.17)
  *By hand: check a sample of its judgements.*

## Phase 5: questions in plain language

- [ ] **5.1 Understand the question.** Work out the dates too, and show what was
  understood. The company is already found by rules (`internal/stockpack/sec/find.go`),
  which ask when it isn't clear; let the model help where they fail. (needs 4.17)
- [ ] **5.2 Follow-ups.** So that "what about last year?" works. Conversations are
  saved, and the agent sees the three questions before; try it with a real model.
  (needs 5.1)
- [ ] **5.3 Score 40 questions.** Including ones Trace should refuse or can't
  answer. (needs 5.1) *By hand: write or approve the questions.*
- [ ] **5.4 Compare companies.** One smaller run for each, sharing one spending
  limit. Keep it only if the scores improve. (needs 5.3)

## Phase 6: news

- [ ] **6.1 Search news.** Save links, times and short quotes, never whole articles.
  (needs D7, 4.17)
- [ ] **6.2 Trust labels.** Say whether an event is confirmed by a filing, reported,
  or only a rumour. Keep it separate from "likely cause". (needs 6.1)
- [ ] **6.3 Other explanations.** List competing events under "Not ruled out".
  (needs 6.2)

## Phase 7: for other people

- [ ] **7.1 Releases.** Version numbers and notes from merged pull requests, and
  images for Intel and ARM. Merging the release pull request publishes it.
  (needs 2.4)
- [ ] **7.2 Self-hosting guide.** From nothing to a first answer, including with a
  local model. (needs 4.17, 7.1) *By hand: follow it on a clean machine.*
- [ ] **7.3 Compare models.** One command scores a model on the same questions, three
  times each. (needs 4.18)
- [ ] **7.4 Use a cheaper model for easy work.** Only where 7.3 shows it is good
  enough. (needs 7.3)
- [ ] **7.5 README and demo.** (needs 7.2) *By hand: check the price source's terms
  before publishing a recording.*

## Phase 8: Kubernetes, for learning

- [ ] **8.1 Run it on k3s with Helm**, beside the Compose version. (needs 2.6)
- [ ] **8.2 Deploy to it from the same workflow**, and compare the two. (needs 8.1)
