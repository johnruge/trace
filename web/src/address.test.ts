import assert from "node:assert/strict";
import { test } from "node:test";
import { documentAddress, findAddress, originalAddress, readAddress } from "./address.ts";

test("a question survives the trip through the address", () => {
  const q = "AT&T's 100% debt + café?";
  assert.deepEqual(readAddress("/", findAddress(q).slice(1)), { name: "find", q });
});

test("a document address keeps its passage, question and view", () => {
  const range = { start: 0, end: 40 };
  const url = new URL(documentAddress(12, range, "ceo", "text"), "https://trace.test");
  assert.deepEqual(readAddress(url.pathname, url.search), {
    name: "document", id: 12, range, badRange: false, q: "ceo", view: "text",
  });
  assert.equal(documentAddress(12, null, ""), "/documents/12");
});

test("bad document addresses are noticed, not guessed at", () => {
  for (const id of ["abc", "-1", "0", "1.5", "1/2", "9".repeat(30)]) {
    const page = readAddress(`/documents/${id}`, "");
    assert.equal(page.name === "document" && page.id, null, id);
  }
  for (const search of ["?start=5", "?end=5", "?start=9&end=5", "?start=5&end=5", "?start=-1&end=5", "?start=a&end=b", "?start=&end="]) {
    const page = readAddress("/documents/1", search);
    assert.ok(page.name === "document" && page.badRange && page.range === null, search);
  }
  const plain = readAddress("/documents/1/", "?q=x");
  assert.ok(plain.name === "document" && plain.id === 1 && !plain.badRange);
});

test("other pages", () => {
  assert.equal(readAddress("/about/", "").name, "about");
  assert.equal(readAddress("/agents", "").name, "agents");
  assert.equal(readAddress("/account", "").name, "account");
  assert.equal(readAddress("/nope", "").name, "missing");
});

test("the original opens at the passage", () => {
  assert.equal(originalAddress(3, { start: 1, end: 2 }), "/api/documents/3/original?start=1&end=2#passage");
  assert.equal(originalAddress(3, null), "/api/documents/3/original");
});
