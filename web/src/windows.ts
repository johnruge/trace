// A filing can be megabytes long, so its text is loaded in pieces. The server
// counts positions in UTF-8 bytes; JavaScript counts text differently, so all
// cutting is done on bytes.

export type TextWindow = { text: string; startByte: number; endByte: number; totalBytes: number };

const largest = 65536; // the most the server sends at once
const before = 16384; // how much to show ahead of a passage

export type Ask = { start: number; max: number };

export function firstWindow(passageStart: number): Ask {
  return { start: Math.max(0, passageStart - before), max: largest };
}

// The server may move a cut by up to 3 bytes to keep a character whole. Asking for
// 4 bytes too many means the pieces always overlap, and join() removes the overlap.
export function earlierWindow(shown: TextWindow): Ask {
  const start = Math.max(0, shown.startByte - (largest - 4));
  return { start, max: Math.max(500, shown.startByte - start + 4) };
}

export function laterWindow(shown: TextWindow): Ask {
  return { start: shown.endByte, max: largest };
}

// join returns null if the two pieces don't touch.
export function join(first: TextWindow, second: TextWindow): TextWindow | null {
  if (second.startByte > first.endByte || second.endByte < first.endByte) return null;
  const [, rest] = cutAtBytes(second.text, first.endByte - second.startByte, second.endByte - second.startByte);
  return { ...first, text: first.text + rest, endByte: second.endByte };
}

// cutPassage splits the shown text around a passage given in bytes of the whole
// document. It returns null if the passage isn't in the shown part.
export function cutPassage(shown: TextWindow, start: number, end: number): [string, string, string] | null {
  if (start < shown.startByte || start >= shown.endByte || end > shown.totalBytes) return null;
  return cutAtBytes(shown.text, start - shown.startByte, end - shown.startByte);
}

export function cutAtBytes(text: string, start: number, end: number): [string, string, string] {
  const bytes = new TextEncoder().encode(text);
  // A mistyped position can fall inside a character. The whole character is kept.
  while (start > 0 && isInside(bytes[start])) start--;
  while (isInside(bytes[end])) end++;
  // Without ignoreBOM, a mark at the start of a piece would silently disappear.
  const read = new TextDecoder("utf-8", { ignoreBOM: true });
  return [read.decode(bytes.subarray(0, start)), read.decode(bytes.subarray(start, end)), read.decode(bytes.subarray(end))];
}

// In UTF-8, every byte of a character after its first starts with the bits 10.
function isInside(byte: number | undefined): boolean {
  return byte !== undefined && (byte & 0xc0) === 0x80;
}
