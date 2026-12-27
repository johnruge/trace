import { type FormEvent, useEffect, useRef, useState } from "react";
import { ApiError, api, type LookupResult } from "./api.ts";
import { DocumentPane } from "./DocumentPane.tsx";
import { describe, documentLabel, formatDate, formatTime } from "./format.ts";

type Turn = { id: number; question: string } & (
  | { state: "working" }
  | { state: "done"; result: LookupResult }
  | { state: "failed"; code: string; message: string }
);

export function Chat({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [turns, setTurns] = useState<Turn[]>([]);
  const [draft, setDraft] = useState("");
  const [openDoc, setOpenDoc] = useState<number | null>(null);
  const running = useRef<AbortController | null>(null);
  const latest = useRef<HTMLElement>(null);
  const busy = turns.at(-1)?.state === "working";

  useEffect(() => {
    // Show the start of the newest answer. Braces matter: newer browsers return a
    // promise here, and React would mistake it for a cleanup function.
    latest.current?.scrollIntoView({ block: "start" });
  }, [turns]);
  useEffect(() => () => running.current?.abort(), []);

  async function ask(question: string) {
    if (busy || question.trim() === "") return;
    const id = Date.now();
    const update = (t: Turn) => setTurns((all) => all.map((old) => (old.id === id ? t : old)));
    const stop = new AbortController();
    running.current = stop;
    setTurns((all) => [...all, { id, question, state: "working" }]);
    setDraft("");
    try {
      update({ id, question, state: "done", result: await api.lookup(question, stop.signal) });
    } catch (err) {
      const e = err as ApiError;
      if (e.code === "login_required") return onLoggedOut();
      update({ id, question, state: "failed", code: e.code, message: e.message });
    }
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    void ask(draft);
  }

  async function logout() {
    running.current?.abort();
    await api.logout().catch(() => undefined);
    onLoggedOut();
  }

  return (
    <div className={openDoc === null ? "app" : "app with-doc"}>
      <div className="chat">
        <header>
          <strong>Trace</strong>
          <button className="quiet" onClick={logout}>Log out</button>
        </header>

        <main className="turns">
          {turns.length === 0 && (
            <section className="welcome">
              <h1>Which company?</h1>
              <p>
                Enter a stock ticker to read its latest SEC filings. Trace can't answer questions about price moves
                yet; that comes in a later version.
              </p>
              <div className="examples">
                {["TSLA", "AAPL", "F"].map((t) => (
                  <button key={t} onClick={() => ask(t)}>{t}</button>
                ))}
              </div>
            </section>
          )}
          {turns.map((t, i) => (
            <article key={t.id} ref={i === turns.length - 1 ? latest : undefined}>
              <p className="question">{t.question}</p>
              <div aria-live="polite">
                {t.state === "working" && (
                  <p className="working">Reading filings from the SEC. The first time takes a little while.</p>
                )}
                {t.state === "failed" && (
                  <div className="problem">
                    <p>{t.message}{t.code === "stopped" && " Filings that finished downloading are saved."}</p>
                    {!["not_a_ticker", "unknown_ticker"].includes(t.code) && (
                      <button disabled={busy} onClick={() => ask(t.question)}>Try again</button>
                    )}
                  </div>
                )}
                {t.state === "done" && <Answer result={t.result} openDoc={openDoc} onOpen={setOpenDoc} />}
              </div>
            </article>
          ))}
        </main>

        <form className="composer" onSubmit={submit}>
          <input
            aria-label="Stock ticker"
            placeholder="Stock ticker, such as TSLA"
            maxLength={200}
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
          />
          {busy ? (
            <button type="button" onClick={() => running.current?.abort()}>Stop</button>
          ) : (
            <button className="primary" disabled={draft.trim() === ""}>Send</button>
          )}
        </form>
      </div>
      {openDoc !== null && <DocumentPane key={openDoc} id={openDoc} onClose={() => setOpenDoc(null)} />}
    </div>
  );
}

function Answer({ result, openDoc, onOpen }: { result: LookupResult; openDoc: number | null; onOpen: (id: number) => void }) {
  const { company, filings, failed, newCount, notChecked } = result;
  return (
    <div className="answer">
      <p>
        Looking at <strong>{company.name} ({company.ticker})</strong>.{" "}
        {filings.length === 0 && failed.length === 0
          ? "The SEC lists no recent 8-K, 10-Q or 10-K filings for it."
          : `Here are its ${filings.length} most recent saved filings${newCount > 0 ? `, ${newCount} of them new` : ""}.`}
      </p>
      {notChecked && (
        <p className="problem">{notChecked} Newer filings couldn't be checked, so some may be missing. These were saved earlier.</p>
      )}
      <ul className="filings">
        {filings.map((f) => (
          <li key={f.accession}>
            <span className="form">{f.form}</span>
            <div>
              <div className="what">{describe(f.form, f.items)}</div>
              <div className="meta">
                Filed {formatDate(f.filingDate)} ·{" "}
                {f.acceptedAt && `Accepted ${formatTime(f.acceptedAt)} · `}
                <a href={f.sourceUrl} target="_blank" rel="noreferrer">View on sec.gov</a>
              </div>
              <div className="docs">
                {f.documents.map((d) => (
                  <button key={d.id} aria-pressed={openDoc === d.id} onClick={() => onOpen(d.id)}>
                    {documentLabel(d.type)}
                  </button>
                ))}
              </div>
            </div>
          </li>
        ))}
      </ul>
      {failed.length > 0 && (
        <div className="problem">
          <p>{failed.length === 1 ? "One filing wasn't saved:" : `${failed.length} filings weren't saved:`}</p>
          <ul>
            {failed.map((f) => (
              <li key={f.sourceUrl}>
                <a href={f.sourceUrl} target="_blank" rel="noreferrer">{f.form}, {formatDate(f.filingDate)}</a>. {f.reason}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
