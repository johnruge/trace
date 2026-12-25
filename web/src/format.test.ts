import assert from "node:assert/strict";
import { test } from "node:test";
import { describe, documentLabel, formatDate } from "./format.ts";

test("dates keep their day in every time zone", () => {
  for (const zone of ["America/Los_Angeles", "Asia/Tokyo"]) {
    process.env.TZ = zone;
    assert.equal(formatDate("2026-03-01"), "Mar 1, 2026");
  }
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
