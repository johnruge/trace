// Every call uses a relative address. The page never learns where the Go server
// really is; Caddy knows.

export type DocumentInfo = { id: number; name: string; type: string };

export type Filing = {
  accession: string;
  form: string;
  filingDate: string;
  acceptedAt?: string | null; // null if saved before Trace recorded it, missing from an older server
  items: string[];
  sourceUrl: string;
  documents: DocumentInfo[];
};

export type LookupResult = {
  company: { cik: number; ticker: string; name: string };
  filings: Filing[];
  newCount: number;
  failed: { form: string; filingDate: string; sourceUrl: string; reason: string }[];
  notChecked?: string; // why newer filings couldn't be looked for
};

export type DocumentText = {
  id: number;
  name: string;
  type: string;
  form: string;
  filingDate: string;
  company: string;
  url: string;
  sha256: string;
  fetchedAt: string;
  text: string;
};

export class ApiError extends Error {
  code: string;
  constructor(code: string, message: string) {
    super(message);
    this.code = code;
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
  } catch (err) {
    if (signal?.aborted) throw new ApiError("stopped", "Stopped.");
    console.error(err);
    throw new ApiError("offline", "I can't reach the Trace server. Is it running?");
  }
  if (!res.ok) {
    const problem = await res.json().catch(() => null);
    throw new ApiError(problem?.code ?? "unavailable", problem?.message ?? "The Trace server isn't answering properly.");
  }
  try {
    return (res.status === 204 ? undefined : await res.json()) as T;
  } catch {
    throw signal?.aborted
      ? new ApiError("stopped", "Stopped.")
      : new ApiError("unavailable", "The answer was cut off. Please try again.");
  }
}

export const api = {
  session: () => call<void>("GET", "/api/session"),
  login: (password: string) => call<void>("POST", "/api/login", { password }),
  logout: () => call<void>("POST", "/api/logout"),
  lookup: (query: string, signal: AbortSignal) => call<LookupResult>("POST", "/api/filings/lookup", { query }, signal),
  document: (id: number, signal: AbortSignal) => call<DocumentText>("GET", `/api/documents/${id}`, undefined, signal),
};
