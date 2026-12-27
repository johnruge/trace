import assert from "node:assert/strict";
import { test } from "node:test";
import { cutAtBytes, describe, documentLabel, formatDate, formatTime } from "./format.ts";

test("dates keep their day in every time zone", () => {
  for (const zone of ["America/Los_Angeles", "Asia/Tokyo"]) {
    process.env.TZ = zone;
    assert.equal(formatDate("2026-03-01"), "Mar 1, 2026");
  }
});

test("times are shown in New York time, in winter and summer", () => {
  process.env.TZ = "Asia/Tokyo";
  assert.equal(formatTime("2026-12-28T21:05:12Z"), "Dec 28, 4:05 PM ET");
  assert.equal(formatTime("2026-08-28T20:05:12Z"), "Aug 28, 4:05 PM ET");
});

test("filings are described in plain words", () => {
  assert.equal(describe("8-K", ["2.02", "9.01"]), "Financial results");
  assert.equal(describe("8-K", ["5.02", " 8.01"]), "Leadership change, Other events");
  assert.equal(describe("8-K", ["9.01"]), "News report");
  assert.equal(describe("10-K/A", []), "Annual report (amended)");
});

test("documents are labelled", () => {
  assert.equal(documentLabel("EX-99.1"), "Exhibit 99.1");
  assert.equal(documentLabel("8-K"), "Main document");
});

test("a quote is cut out by bytes", () => {
  const text = "\uFEFF“Weak” 😀 demand — fell";
  const at = (s: string) => new TextEncoder().encode(text.slice(0, text.indexOf(s))).length;
  assert.deepEqual(cutAtBytes(text, at("demand"), at(" fell")), ["\uFEFF“Weak” 😀 ", "demand —", " fell"]);
  assert.deepEqual(cutAtBytes("abc", 0, 3), ["", "abc", ""]);
});
