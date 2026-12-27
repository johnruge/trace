// Dates arrive as YYYY-MM-DD. Parsing them as UTC and printing them as UTC keeps
// the day from shifting for people west of London.
export function formatDate(day: string): string {
  return new Date(`${day}T00:00:00Z`).toLocaleDateString("en-US", {
    timeZone: "UTC",
    year: "numeric",
    month: "short",
    day: "numeric",
  });
}

// Always New York time, because that is what stock trading hours use.
export function formatTime(instant: string): string {
  const text = new Date(instant).toLocaleString("en-US", {
    timeZone: "America/New_York",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
  return `${text} ET`;
}

// What each 8-K section number means, from the SEC's Form 8-K.
const itemNames: Record<string, string> = {
  "1.01": "Major agreement signed",
  "1.02": "Major agreement ended",
  "1.03": "Bankruptcy",
  "1.05": "Cybersecurity incident",
  "2.01": "Purchase or sale completed",
  "2.02": "Financial results",
  "2.03": "New debt",
  "2.05": "Restructuring costs",
  "2.06": "Asset write-down",
  "3.01": "Stock listing notice",
  "3.02": "Unregistered share sale",
  "4.01": "Auditor change",
  "4.02": "Past results unreliable",
  "5.01": "Change of control",
  "5.02": "Leadership change",
  "5.03": "Bylaw change",
  "5.07": "Shareholder vote",
  "7.01": "Public disclosure",
  "8.01": "Other events",
};

const formNames: Record<string, string> = {
  "8-K": "News report",
  "10-Q": "Quarterly report",
  "10-K": "Annual report",
};

// 9.01 only means "files are attached", so it is left out.
export function describe(form: string, items: string[]): string {
  const amended = form.endsWith("/A");
  const known = items.map((i) => itemNames[i.trim()]).filter((n) => n !== undefined);
  const base = known.length > 0 ? known.join(", ") : (formNames[form.replace("/A", "")] ?? form);
  return amended ? `${base} (amended)` : base;
}

export function documentLabel(type: string): string {
  return type.startsWith("EX-99") ? `Exhibit ${type.slice(3)}` : `Main document`;
}

// A ticker is looked up; anything else is a question.
export function isTicker(text: string): boolean {
  return /^\$?[a-z][a-z0-9]{0,5}([.-][a-z0-9]{1,3})?$/i.test(text.trim());
}

// What a finished step did, or null for steps that say little on their own.
export function describeStep(name: string): string | null {
  const [, tool, input = ""] = /^Look up \(\d+\): (\S+) ?(.*)$/.exec(name) ?? [];
  if (tool === "list_filings") return `Listed the saved filings of ${input}`;
  if (tool === "search_document") {
    const [, id, words] = /^(\S+) ?(.*)$/.exec(input) ?? [];
    return words ? `Searched document ${id} for “${words}”` : `Read the start of document ${id}`;
  }
  if (tool) return `Looked up ${input}`;
  switch (name.replace(/ \(\d+\)$/, "")) {
    case "Get the newest filings": return "Got the newest filings";
    case "Draft the claims": return "Drafted claims with quotes";
    case "Check that quotes support a claim": return "Checked that the quotes support a claim";
    case "Fix a claim": return "Tried to fix a claim";
    case "Decide what to look up":
    case "Save the answer": return null;
  }
  return name;
}

// The server counts bytes, but JavaScript counts text differently, so the text is
// cut as bytes.
export function cutAtBytes(text: string, start: number, end: number): [string, string, string] {
  const bytes = new TextEncoder().encode(text);
  // Without ignoreBOM, a mark at the start of a piece would silently disappear.
  const read = new TextDecoder("utf-8", { ignoreBOM: true });
  return [read.decode(bytes.subarray(0, start)), read.decode(bytes.subarray(start, end)), read.decode(bytes.subarray(end))];
}
