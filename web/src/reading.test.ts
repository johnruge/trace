import assert from "node:assert/strict";
import { test } from "node:test";
import type { Reply, Searched, Understood } from "./api.ts";
import { extraNote, readingRows, searchedSummary, statusLine } from "./reading.ts";

const tesla = { cik: 1, ticker: "TSLA", name: "Tesla, Inc." };
const nothing: Understood = { company: null, words: null, period: null };
const searched: Searched = { forms: ["8-K"], from: "2026-09-28", to: "2026-12-27", matching: 6, read: 6, failed: null };
const reply = (over: Partial<Reply>): Reply => ({
  status: "complete", understood: { ...nothing, company: tesla }, results: [], searched, suggestions: null, ...over,
});

test("rows show how the words were read", () => {
  assert.deepEqual(readingRows(nothing), [{ label: "Company", value: "Not found yet" }]);
  assert.deepEqual(
    readingRows({ company: tesla, topicLabel: "Leadership changes", words: ["Austin"], form: "8-K", period: { basis: "filed", label: "filed since Sep 28, 2026" } }),
    [
      { label: "Company", value: "Tesla, Inc. (TSLA)" },
      { label: "Looking for", value: "Leadership changes, “Austin”" },
      { label: "When", value: "Filed since Sep 28, 2026" },
      { label: "Form", value: "8-K" },
    ],
  );
  assert.deepEqual(readingRows({ ...nothing, company: tesla, figure: "net_income", figureLabel: "Net income" }).slice(1), [
    { label: "Looking for", value: "Net income" },
    { label: "When", value: "Newest reported" },
  ]);
});

test("a figure and a topic asked about together are both shown", () => {
  const both: Understood = { ...nothing, company: tesla, topic: "borrowing", topicLabel: "New debt", figure: "cash", figureLabel: "Cash" };
  assert.equal(readingRows(both)[1]?.value, "Cash, New debt");
  assert.equal(readingRows({ ...both, topic: "earnings", topicLabel: "Earnings announcement" })[1]?.value, "Earnings announcement");
  const results = [{ kind: "figure" }, { kind: "passage" }] as Reply["results"];
  assert.match(searchedSummary(reply({ understood: both, results })), /^Figures are from .* Read 6 of 6 8-K filings/);
});

test("the summary says what was searched", () => {
  const summary = (s: Searched, over: Partial<Reply> = {}) =>
    searchedSummary(reply({ searched: s, understood: { ...nothing, topic: "leadership" }, ...over }));
  assert.equal(summary(searched), "Read 6 of 6 8-K filings from Sep 28, 2026 to Dec 27, 2026.");
  assert.equal(
    summary({ forms: ["10-Q", "10-K"], matching: 1, read: 0, failed: null, checkedAt: "2026-12-27T21:05:00Z", listReachesBackTo: "2024-01-05" }),
    "Read 0 of 1 10-Q and 10-K filing. That list goes back to Jan 5, 2024; earlier filings weren't searched. SEC list checked Dec 27, 4:05 PM ET.",
  );
  assert.equal(summary({ ...searched, matching: 0, read: 0 }), "The SEC's list shows 0 8-K filings from Sep 28, 2026 to Dec 27, 2026.");
  assert.equal(summary({ forms: null, matching: 0, read: 0, failed: null }), "");
  // Asking only for "tesla 8-K" uses the list; no filing's text is read.
  assert.match(summary(searched, { understood: nothing }), /^The SEC's list shows 6 8-K filings/);
  // The server counts no filings for a figure, which must not read as "0 filings".
  const figure = { kind: "figure" } as const;
  assert.doesNotMatch(summary({ forms: ["10-Q", "10-K"], matching: 0, read: 0, failed: [] }, { results: [figure] }), /\b0\b/);
});

test("an empty result never says no", () => {
  for (const status of ["complete", "partial", "fetching", "unavailable", "refused"] as const) {
    const line = statusLine(reply({ status, results: null }));
    assert.ok(line.length > 0);
    assert.doesNotMatch(line, /\bno\b/i, status);
  }
});

test("a note is shown once", () => {
  const refused = reply({ status: "refused", code: "advice", note: "Trace can't give advice." });
  assert.equal(statusLine(refused), "Trace can't give advice.");
  assert.equal(extraNote(refused), "");
  assert.equal(extraNote(reply({ results: [{ kind: "filing" }], note: "Shows changes a company reported." })), "Shows changes a company reported.");
  assert.match(statusLine(reply({ status: "refused", code: "no_company" })), /Which company/);
  const empty = reply({ note: "Nothing matched in the filings that were read. Try other words." });
  assert.equal(statusLine(empty), empty.note);
  assert.equal(extraNote(empty), "");
  assert.equal(extraNote(reply({ status: "fetching", note: "Ask again in a few seconds." })), "");
});

test("missing numbers are said first", () => {
  const some = reply({ status: "partial", code: "figures_missing", results: [{ kind: "figure" }] });
  assert.equal(statusLine(some), "1 result. Some numbers weren't found.");
});
