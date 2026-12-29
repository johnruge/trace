// Which page an address means. Addresses can be typed or shared, so every part of
// one may be wrong.

export type Range = { start: number; end: number }; // bytes in the document's text

export type Page =
  | { name: "find"; q: string }
  | { name: "document"; id: number | null; range: Range | null; badRange: boolean; q: string; view: "filing" | "text" }
  | { name: "account" }
  | { name: "about" }
  | { name: "agents" }
  | { name: "missing" };

export function readAddress(path: string, search: string): Page {
  const params = new URLSearchParams(search);
  const q = (params.get("q") ?? "").trim();
  const clean = path.replace(/\/+$/, "") || "/";
  if (clean === "/") return { name: "find", q };
  if (clean === "/account") return { name: "account" };
  if (clean === "/about") return { name: "about" };
  if (clean === "/agents") return { name: "agents" };
  if (clean.startsWith("/documents/")) {
    const id = wholeNumber(clean.slice("/documents/".length));
    const start = wholeNumber(params.get("start"));
    const end = wholeNumber(params.get("end"));
    const range = start !== null && end !== null && start < end ? { start, end } : null;
    const asked = params.has("start") || params.has("end");
    const view = params.get("view") === "text" ? "text" : "filing";
    return { name: "document", id: id || null, range, badRange: asked && !range, q, view };
  }
  return { name: "missing" };
}

function wholeNumber(text: string | null): number | null {
  if (text === null || !/^\d{1,15}$/.test(text)) return null;
  return Number(text);
}

export function findAddress(q: string): string {
  return `/?${new URLSearchParams({ q })}`;
}

export function documentAddress(id: number, range: Range | null, q: string, view: "filing" | "text" = "filing"): string {
  const params = new URLSearchParams();
  if (range) {
    params.set("start", String(range.start));
    params.set("end", String(range.end));
  }
  if (q) params.set("q", q);
  if (view === "text") params.set("view", view);
  return params.size > 0 ? `/documents/${id}?${params}` : `/documents/${id}`;
}

export function originalAddress(id: number, range: Range | null): string {
  const base = `/api/documents/${id}/original`;
  return range ? `${base}?start=${range.start}&end=${range.end}#passage` : base;
}
