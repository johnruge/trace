// Every call uses a relative address. The page never learns where the Go server
// really is; Caddy knows.

export type Company = { cik: number; ticker: string; name: string };
export type Suggestion = { label: string; q: string };

export type Understood = {
  company: Company | null;
  topic?: string;
  topicLabel?: string;
  figure?: string;
  figures?: string[];
  figureLabel?: string;
  form?: string;
  item?: string;
  words: string[] | null;
  period: { from?: string; to?: string; basis: string; label: string } | null;
};

export type Figure = {
  metric: string;
  label: string;
  tag: string;
  value: string; // text, so that nothing rounds it
  unit: string;
  period: { start?: string; end: string; fiscal?: string; calendar?: string };
  basis: "reported" | "calculated" | "announced";
  formula?: string;
  revised?: boolean;
  originalValue?: string;
  sources: { accession: string; form: string; filed: string; sourceUrl: string }[] | null;
  before?: { value: string; end: string; change?: string }; // a year earlier
};

// Where the company's results announcement gives a figure.
export type Place = { filed: string; sourceUrl: string; documentId: number; text: string; startByte: number; endByte: number };

export type Result = {
  kind: "passage" | "figure" | "filing";
  why?: string;
  form?: string;
  amended?: boolean;
  items?: string[];
  filed?: string;
  reportDate?: string;
  outsidePeriod?: boolean;
  documentId?: number;
  documentType?: string; // such as 8-K or EX-99.1
  sourceUrl?: string;
  text?: string;
  section?: string;
  fromTable?: boolean;
  startByte?: number; // missing means 0
  endByte?: number;
  whole?: string; // all of a short 8-K section
  figure?: Figure;
  announcement?: Place;
};

export type Searched = {
  forms: string[] | null;
  from?: string;
  to?: string;
  matching: number;
  read: number;
  failed: { form: string; filed: string; sourceUrl: string; reason: string }[] | null;
  checkedAt?: string;
  listReachesBackTo?: string;
};

export type Reply = {
  status: "complete" | "partial" | "fetching" | "unavailable" | "refused";
  code?: string;
  understood: Understood;
  results: Result[] | null;
  missing?: { figure: string; label: string; untagged?: boolean; why: string }[];
  lead?: boolean;
  searched: Searched;
  note?: string;
  suggestions: Suggestion[] | null;
  retryAfter?: number;
  demo?: boolean;
};

export type DocumentPart = {
  id: number;
  name: string;
  type: string;
  form: string;
  company: string;
  ticker: string;
  filed: string;
  reportDate: string;
  sourceUrl: string;
  filingUrl: string;
  savedAt: string;
  sha256: string;
  startByte: number;
  endByte: number;
  totalBytes: number;
  text: string;
};

export type Account = { signedIn: false } | { signedIn: true; saveQuestions: boolean };
export type SavedQuestion = { id: number; q: string; askedAt: string; pinned: boolean };

export class ApiError extends Error {
  code: string;
  status: number; // 0 if there was no reply at all
  retryAfter: number; // seconds, 0 if not told
  constructor(code: string, message: string, status = 0, retryAfter = 0) {
    super(message);
    this.code = code;
    this.status = status;
    this.retryAfter = retryAfter;
  }
}

async function call<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method,
      signal,
      headers: body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    if (signal?.aborted) throw new ApiError("cancelled", "Cancelled.");
    throw new ApiError("offline", "Can't reach Trace. Check your connection and try again.");
  }
  if (!res.ok) {
    const problem = await res.json().catch(() => null);
    throw new ApiError(
      problem?.code ?? "unavailable",
      problem?.message ?? "Something went wrong on our side. Try again.",
      res.status,
      Number(res.headers.get("Retry-After")) || 0,
    );
  }
  try {
    return (res.status === 204 ? undefined : await res.json()) as T;
  } catch {
    throw signal?.aborted
      ? new ApiError("cancelled", "Cancelled.")
      : new ApiError("unavailable", "The answer was cut off. Try again.");
  }
}

export const api = {
  understand: (q: string, signal: AbortSignal) =>
    call<{ understood: Understood }>("GET", `/api/understand?${new URLSearchParams({ q })}`, undefined, signal),
  find: (q: string, signal: AbortSignal) => call<Reply>("GET", `/api/find?${new URLSearchParams({ q })}`, undefined, signal),
  document: (id: number, start: number, max: number, signal?: AbortSignal) =>
    call<DocumentPart>("GET", `/api/documents/${id}?start=${start}&max=${max}`, undefined, signal),

  account: () => call<Account>("GET", "/api/account"),
  createAccount: () => call<{ key: string }>("POST", "/api/account"),
  setSaving: (saveQuestions: boolean) => call<void>("PATCH", "/api/account", { saveQuestions }),
  deleteAccount: () => call<void>("DELETE", "/api/account"),
  login: (key: string) => call<void>("POST", "/api/login", { key }),
  logout: () => call<void>("POST", "/api/logout"),

  questions: () => call<{ questions: SavedQuestion[] | null }>("GET", "/api/questions"),
  pin: (id: number, pinned: boolean) => call<void>("PATCH", `/api/questions/${id}`, { pinned }),
  deleteQuestion: (id: number) => call<void>("DELETE", `/api/questions/${id}`),
  deleteQuestions: () => call<void>("DELETE", "/api/questions"),
};
