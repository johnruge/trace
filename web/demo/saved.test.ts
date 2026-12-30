import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { test } from "node:test";
import type { Reply } from "../src/api.ts";

const read = (name: string) => JSON.parse(readFileSync(new URL(name, import.meta.url), "utf8"));

test("every demo question has its answer, and every filing it links to is saved", () => {
  const { answers, documents } = read("answers.json");
  for (const { q } of read("questions.json")) {
    assert.ok(answers[q]?.agent, `no answer for: ${q}. Run npm run save-demo`);
    const reply: Reply = answers[q].reply;
    for (const place of (reply.results ?? []).flatMap((r) => [r, r.announcement])) {
      if (!place?.documentId) continue;
      const file = `public/filings/${place.documentId}-${place.startByte ?? 0}-${place.endByte ?? 0}.html`;
      assert.ok(documents[place.documentId], `no details for ${file}`);
      const page = readFileSync(new URL(file, import.meta.url), "utf8");
      assert.match(page, /<mark id="passage">/, `${file} doesn't mark its passage`);
      assert.doesNotMatch(page, /<script|<iframe|<form|javascript:/i, `${file} isn't a cleaned page`);
    }
  }
  assert.ok(existsSync(new URL("public/icon.svg", import.meta.url)));
});
