// Dates arrive as YYYY-MM-DD. Parsing them as UTC and printing them as UTC keeps
// the day from shifting for people west of London.
export function formatDate(day: string): string {
  const date = new Date(`${day}T00:00:00Z`);
  if (Number.isNaN(date.getTime())) return day;
  return date.toLocaleDateString("en-US", { timeZone: "UTC", year: "numeric", month: "short", day: "numeric" });
}

// Always New York time, because that is what the SEC uses.
export function formatTime(instant: string): string {
  const date = new Date(instant);
  if (Number.isNaN(date.getTime())) return instant;
  const text = date.toLocaleString("en-US", {
    timeZone: "America/New_York",
    month: "short",
    day: "numeric",
    hour: "numeric",
    minute: "2-digit",
  });
  return `${text} ET`;
}

// What each 8-K section number means. Keep in step with Items in topics.go.
const itemNames: Record<string, string> = {
  "1.01": "Major agreement signed",
  "1.02": "Major agreement ended",
  "1.03": "Bankruptcy",
  "1.04": "Mine safety",
  "1.05": "Cybersecurity incident",
  "2.01": "Purchase or sale completed",
  "2.02": "Financial results",
  "2.03": "New debt",
  "2.04": "Debt due early",
  "2.05": "Restructuring costs",
  "2.06": "Asset write-down",
  "3.01": "Stock listing notice",
  "3.02": "Unregistered share sale",
  "3.03": "Shareholder rights changed",
  "4.01": "Auditor change",
  "4.02": "Past results unreliable",
  "5.01": "Change of control",
  "5.02": "Officers and directors",
  "5.03": "Bylaw change",
  "5.04": "Employee plan trading pause",
  "5.05": "Code of ethics",
  "5.06": "Shell company status",
  "5.07": "Shareholder vote",
  "5.08": "Director nominations",
  "7.01": "Public disclosure",
  "8.01": "Other events",
};

const formNames: Record<string, string> = {
  "8-K": "News report",
  "10-Q": "Quarterly report",
  "10-K": "Annual report",
};

// 9.01 only means "files are attached", so it is left out.
export function describe(form: string, items: string[], amended = form.endsWith("/A")): string {
  const known = items.map((i) => itemNames[i.trim()]).filter((n) => n !== undefined);
  const base = known.length > 0 ? known.join(", ") : (formNames[form.replace("/A", "")] ?? form);
  return amended ? `${base} (amended)` : base;
}

// Links in replies come from filings, so only ones to the SEC are shown.
export function secLink(url: string | undefined): string | null {
  return url?.startsWith("https://www.sec.gov/") ? url : null;
}

// formatFigure works on the digits as text and never rounds. big is easy to read;
// exact is the full number.
export function formatFigure(value: string, unit: string): { big: string; exact: string } {
  const parts = /^(-?)(\d+)(?:\.(\d+))?$/.exec(value);
  if (!parts) return { big: `${value} ${unit}`, exact: `${value} ${unit}` };
  const [, sign, digits = "", fraction = ""] = parts;

  const dress = (number: string, scale = "") => {
    if (unit === "USD") return `${sign}$${number}${scale}`;
    if (unit === "USD/shares") return `${sign}$${number}${scale} per share`;
    if (unit === "pure") return `${sign}${number}${scale}`;
    return `${sign}${number}${scale} ${unit}`;
  };
  // Dollars and cents: $4.10, not $4.1.
  const cents = unit === "USD/shares" ? fraction.padEnd(2, "0") : fraction;
  const exact = dress(commas(digits) + (cents && `.${cents}`));

  // Companies report in millions or thousands. If more digits than that would be
  // needed, the full number is clearer.
  const rest = digits.slice(-6).replace(/0+$/, "");
  if (digits.length < 7 || fraction || rest.length > 3) return { big: exact, exact };
  return { big: dress(commas(digits.slice(0, -6)) + (rest && `.${rest}`), " million"), exact };
}

function commas(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+$)/g, ",");
}
