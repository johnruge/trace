// The last few questions, kept only in this browser.

const place = "trace.recent";
const most = 8;

export function addRecent(list: string[], q: string): string[] {
  return [q, ...list.filter((old) => old.toLowerCase() !== q.toLowerCase())].slice(0, most);
}

// What is stored could have been changed by anything, so only text is kept.
export function parseRecent(stored: string | null): string[] {
  try {
    const list: unknown = JSON.parse(stored ?? "[]");
    return Array.isArray(list) ? list.filter((q) => typeof q === "string" && q !== "").slice(0, most) : [];
  } catch {
    return [];
  }
}

// Browsers can refuse storage, for example in private windows. Trace works without it.
export function loadRecent(): string[] {
  try {
    return parseRecent(localStorage.getItem(place));
  } catch {
    return [];
  }
}

export function rememberRecent(q: string) {
  try {
    localStorage.setItem(place, JSON.stringify(addRecent(loadRecent(), q)));
  } catch {}
}

export function clearRecent() {
  try {
    localStorage.removeItem(place);
  } catch {}
}
