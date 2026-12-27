import assert from "node:assert/strict";
import { test } from "node:test";
import { addRecent, parseRecent } from "./recent.ts";

test("the newest question comes first, once, and only eight are kept", () => {
  assert.deepEqual(addRecent(["a", "Tesla CEO", "b"], "tesla ceo"), ["tesla ceo", "a", "b"]);
  assert.equal(addRecent(["1", "2", "3", "4", "5", "6", "7", "8"], "9").length, 8);
});

test("damaged storage is ignored", () => {
  for (const bad of [null, "", "{", "{}", "null", "3"]) assert.deepEqual(parseRecent(bad), []);
  assert.deepEqual(parseRecent('["a",1,null,""]'), ["a"]);
});
