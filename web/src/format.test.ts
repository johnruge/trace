import assert from "node:assert/strict";
import { test } from "node:test";
import { describe, formatDate, formatFigure, formatTime, secLink } from "./format.ts";

test("dates keep their day in every time zone", () => {
  for (const zone of ["America/Los_Angeles", "Asia/Tokyo"]) {
    process.env.TZ = zone;
    assert.equal(formatDate("2026-03-01"), "Mar 1, 2026");
  }
  assert.equal(formatDate("soon"), "soon");
});

test("times are shown in New York time, in winter and summer", () => {
  process.env.TZ = "Asia/Tokyo";
  assert.equal(formatTime("2026-12-28T21:05:12Z"), "Dec 28, 4:05 PM ET");
  assert.equal(formatTime("2026-08-28T20:05:12Z"), "Aug 28, 4:05 PM ET");
});

test("filings are described in plain words", () => {
  assert.equal(describe("8-K", ["2.02", "9.01"]), "Financial results");
  assert.equal(describe("8-K", ["5.02", " 8.01"]), "Officers and directors, Other events");
  assert.equal(describe("8-K", ["9.01"]), "News report");
  assert.equal(describe("10-K/A", []), "Annual report (amended)");
  assert.equal(describe("10-K", [], true), "Annual report (amended)");
});

test("figures are never rounded", () => {
  const cases: [string, string, string, string][] = [
    ["28095000000", "USD", "$28,095 million", "$28,095,000,000"],
    ["-1500000", "USD", "-$1.5 million", "-$1,500,000"],
    ["1234567000", "USD", "$1,234.567 million", "$1,234,567,000"],
    ["1000050000", "USD", "$1,000.05 million", "$1,000,050,000"],
    ["1234567891", "USD", "$1,234,567,891", "$1,234,567,891"],
    ["950000", "USD", "$950,000", "$950,000"],
    ["0", "USD", "$0", "$0"],
    ["0.39", "USD/shares", "$0.39 per share", "$0.39 per share"],
    ["4.1", "USD/shares", "$4.10 per share", "$4.10 per share"],
    ["5", "USD/shares", "$5.00 per share", "$5.00 per share"],
    ["-1.20", "USD/shares", "-$1.20 per share", "-$1.20 per share"],
    ["3210000000", "shares", "3,210 million shares", "3,210,000,000 shares"],
    ["99999999999999999999", "EUR", "99,999,999,999,999,999,999 EUR", "99,999,999,999,999,999,999 EUR"],
    ["n/a", "USD", "n/a USD", "n/a USD"],
  ];
  for (const [value, unit, big, exact] of cases) assert.deepEqual(formatFigure(value, unit), { big, exact }, value);
});

test("only links to the SEC are used", () => {
  assert.equal(secLink("https://www.sec.gov/Archives/x.htm"), "https://www.sec.gov/Archives/x.htm");
  for (const bad of [undefined, "", "javascript:alert(1)", "https://www.sec.gov.evil.test/", "http://www.sec.gov/"]) {
    assert.equal(secLink(bad), null);
  }
});
