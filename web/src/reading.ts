// Turns replies into the words shown on the page.
import type { Company, Reply, Searched, Understood } from "./api.ts";
import { formatDate, formatTime } from "./format.ts";

export type Row = { label: string; value: string };

// readingRows shows how a question was read. A missing company is said, because a
// search can't work without one; other missing parts are left out.
export function readingRows(u: Understood): Row[] {
  const rows = [{ label: "Company", value: u.company ? companyName(u.company) : "Not found yet" }];

  // "Cash and debt" is a figure and a topic. Earnings are both at once.
  const about = u.topicLabel && u.topic !== "earnings" ? [u.figureLabel, u.topicLabel] : [u.topicLabel || u.figureLabel];
  const subject = [...about, u.item && `Item ${u.item}`, ...(u.words ?? []).map((w) => `“${w}”`)];
  const wanted = subject.filter(Boolean).join(", ");
  if (wanted) rows.push({ label: "Looking for", value: wanted });

  if (u.period?.label) rows.push({ label: "When", value: upperFirst(u.period.label) });
  else if (u.company && wanted) rows.push({ label: "When", value: u.figure || u.figures?.length ? "Newest reported" : "Newest first" });

  if (u.form) rows.push({ label: "Form", value: u.form });
  return rows;
}

function companyName(c: Company): string {
  return c.ticker ? `${c.name} (${c.ticker})` : c.name;
}

function upperFirst(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

// searchedSummary says what was looked at. It is empty if nothing was.
export function searchedSummary({ searched: s, understood: u, results }: Reply): string {
  const parts: string[] = [];
  // With nothing to look for, only the list of filings was used, not their text.
  const listOnly = !u.topic && !u.figure && !u.item && !u.words?.length;
  const figures = results?.some((r) => r.kind === "figure");
  const passagesToo = u.topic !== "earnings" && results?.some((r) => r.kind === "passage"); // "cash and debt"
  if (figures) parts.push("Figures are from the data companies file with their 10-Q and 10-K reports, or from their results announcement where it says so.");
  if (s.matching > 0 && !listOnly && (!figures || passagesToo)) parts.push(`Read ${s.read} of ${filings(s)}.`);
  else if (!figures && s.forms?.length) parts.push(`The SEC's list shows ${filings(s)}.`);
  if (s.listReachesBackTo && (!s.from || s.from < s.listReachesBackTo)) {
    parts.push(`That list goes back to ${formatDate(s.listReachesBackTo)}; earlier filings weren't searched.`);
  }
  if (s.checkedAt) parts.push(`SEC list checked ${formatTime(s.checkedAt)}.`);
  return parts.join(" ");
}

function filings(s: Searched): string {
  const forms = (s.forms ?? []).join(", ").replace(/, ([^,]*)$/, " and $1");
  let text = `${s.matching} ${forms} ${s.matching === 1 ? "filing" : "filings"}`.replace("  ", " ");
  if (s.from && s.to) text += ` from ${formatDate(s.from)} to ${formatDate(s.to)}`;
  else if (s.from) text += ` since ${formatDate(s.from)}`;
  else if (s.to) text += ` up to ${formatDate(s.to)}`;
  return text;
}

// Used only if the server sends a code without a note.
const reasons: Record<string, string> = {
  no_company: "Which company? Add a name or ticker, such as TSLA.",
  several_companies: "Which one did you mean?",
  everyone: "Trace searches one company at a time. Add a name or ticker.",
  advice: "Trace can't give advice. It can show what a company reported.",
  price: "Trace doesn't have share prices. It can show what a company reported.",
  unsupported_form: "Trace reads only 8-K, 10-Q and 10-K filings.",
  future: "That time hasn't happened yet.",
  empty: "Ask about a company, such as: has tesla changed leadership recently?",
  too_long: "That question is too long. Try fewer words.",
  budget_used: "Trace has reached its limit for new downloads today. Saved filings still work.",
  sec_unavailable: "The SEC isn't answering Trace right now. Newer filings may be missing.",
};

// statusLine is the one line read aloud when a search changes.
export function statusLine(reply: Reply): string {
  const count = reply.results?.length ?? 0;
  const found = count === 1 ? "1 result" : `${count} results`;
  const reason = reply.note || reasons[reply.code ?? ""];

  if (reply.status === "fetching") {
    const whose = reply.understood.company ? `${reply.understood.company.name}'s` : "the";
    const wait = `Getting ${whose} filings from the SEC. This can take up to a minute.`;
    return count > 0 ? `${found} so far. ${wait}` : wait;
  }
  if (count > 0 && reply.code === "figures_missing") return `${found}. Some numbers weren't found.`;
  if (count > 0) return reply.status === "complete" ? `${found}.` : `${found}. This may be incomplete.`;
  if (reply.status === "refused") return reason || "Trace can't search for that. Try asking what a company reported.";
  if (reply.status === "unavailable") return reason || "Those filings can't be reached right now. Try again soon.";
  // An empty result is not an answer, and must never sound like one. The server's
  // note says the same with more detail.
  return reply.note || "Nothing matched in what was searched. That doesn't mean it didn't happen.";
}

// extraNote is the server's note, unless statusLine already said it. While filings
// are being fetched, the note tells programs to ask again, which this page does.
export function extraNote(reply: Reply): string {
  if (reply.status === "fetching") return "";
  const note = reply.note || (reply.status === "refused" ? "" : (reasons[reply.code ?? ""] ?? ""));
  return note === statusLine(reply) ? "" : note;
}
