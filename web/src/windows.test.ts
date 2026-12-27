import assert from "node:assert/strict";
import { test } from "node:test";
import { type Ask, type TextWindow, cutAtBytes, cutPassage, earlierWindow, firstWindow, join, laterWindow } from "./windows.ts";

const size = (s: string) => new TextEncoder().encode(s).length;

test("a quote is cut out by bytes", () => {
  const text = "\uFEFF“Weak” 😀 demand — fell";
  const at = (s: string) => size(text.slice(0, text.indexOf(s)));
  assert.deepEqual(cutAtBytes(text, at("demand"), at(" fell")), ["\uFEFF“Weak” 😀 ", "demand —", " fell"]);
  assert.deepEqual(cutAtBytes("abc", 0, 3), ["", "abc", ""]);
  assert.deepEqual(cutAtBytes("a😀b", 2, 3), ["a", "😀", "b"]); // both inside the character
});

// Cuts like the server: never inside a character.
function serve(text: string, { start, max }: Ask): TextWindow {
  assert.ok(max >= 500 && max <= 65536, `max ${max}`);
  const bytes = new TextEncoder().encode(text);
  const whole = (at: number) => {
    while (at > 0 && at < bytes.length && (bytes[at]! & 0xc0) === 0x80) at--;
    return Math.min(at, bytes.length);
  };
  const from = whole(start);
  const to = whole(from + max);
  return {
    text: new TextDecoder("utf-8", { ignoreBOM: true }).decode(bytes.subarray(from, to)),
    startByte: from, endByte: to, totalBytes: bytes.length,
  };
}

test("pieces join into the whole text without gaps or repeats", () => {
  const text = "a😀é—b ".repeat(20_000) + "PASSAGE" + "😀é— ".repeat(20_000);
  const start = size(text.slice(0, text.indexOf("PASSAGE")));
  let shown = serve(text, firstWindow(start));
  assert.equal(cutPassage(shown, start, start + 7)?.[1], "PASSAGE");
  while (shown.startByte > 0) shown = join(serve(text, earlierWindow(shown)), shown)!;
  while (shown.endByte < shown.totalBytes) shown = join(shown, serve(text, laterWindow(shown)))!;
  assert.ok(shown.text === text);
  assert.equal(cutPassage(shown, start, start + 7)?.[1], "PASSAGE");
});

test("a few bytes before the shown part still load", () => {
  const text = "é".repeat(2000);
  const shown = join(serve(text, earlierWindow(serve(text, { start: 10, max: 1000 }))), serve(text, { start: 10, max: 1000 }));
  assert.equal(shown?.text, "é".repeat(505));
});

test("a passage outside the document is refused", () => {
  const shown = serve("short text", { start: 0, max: 500 });
  assert.equal(cutPassage(shown, 50, 60), null);
  assert.equal(cutPassage(shown, 2, 60), null);
});

test("pieces that don't touch are not joined", () => {
  const piece = (startByte: number, endByte: number) => ({ text: "x".repeat(endByte - startByte), startByte, endByte, totalBytes: 100 });
  assert.equal(join(piece(0, 10), piece(20, 30)), null);
});
