import { type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { ApiError, type EarlierRun, type LookupResult, type Origin, type RunStatus, api, isOver } from "./api.ts";
import { DocumentPane } from "./DocumentPane.tsx";
import { describe, documentLabel, formatDate, formatTime, isTicker } from "./format.ts";
import { RunView } from "./RunView.tsx";

// A ticker is looked up right away. A question becomes a run, which the server
// works on and keeps.
type Turn = { id: number; question: string } & (
  | { state: "run"; run: number; status: RunStatus; from: Origin }
  | { state: "working" }
  | { state: "done"; result: LookupResult }
  | { state: "failed"; code: string; message: string }
);

// The newest run is kept in the address, so a refresh or a bookmark shows it again.
const runInAddress = () => Number(/^#run\/(\d+)$/.exec(window.location.hash)?.[1] ?? 0);
const setAddress = (run: number) => window.history.replaceState(null, "", run ? `#run/${run}` : window.location.pathname);

// loadConversation finds a run and the ones it follows, oldest first.
async function loadConversation(run: number): Promise<Turn[]> {
  const turns: Turn[] = [];
  for (let id: number | null = run; id !== null && turns.length < 20; ) {
    const p = await api.run(id);
    turns.unshift({ id: -p.id, question: p.question, state: "run", run: p.id, status: p.status, from: { follows: p.follows, about: p.about } });
    id = p.follows;
  }
  return turns;
}

// originOf is what a new question refers to: the filings just looked up, or the
// last answer.
function originOf(turns: Turn[]): Origin {
  const t = turns.findLast((t) => t.state === "done" || (t.state === "run" && t.status === "done"));
  if (t?.state === "done") return { follows: null, about: `$${t.result.company.ticker}` };
  return { follows: t?.state === "run" ? t.run : null, about: null };
}

type Open = { id: number; start?: number; end?: number };

export function Chat({ onLoggedOut }: { onLoggedOut: () => void }) {
  const [turns, setTurns] = useState<Turn[]>([]);
  const [draft, setDraft] = useState("");
  const [openDoc, setOpenDoc] = useState<Open | null>(null);
  const [model, setModel] = useState<{ name: string; standIn: boolean } | null>(null);
  const [earlier, setEarlier] = useState<EarlierRun[]>([]);
  const running = useRef<AbortController | null>(null);
  const latest = useRef<HTMLElement>(null);
  const last = turns.at(-1);
  const [loading, setLoading] = useState(false);
  const [trouble, setTrouble] = useState<{ run: number; message: string } | null>(null);
  const busy = loading || last?.state === "working" || (last?.state === "run" && !isOver(last.status));

  useEffect(() => {
    // Show the start of the newest answer. Braces matter: newer browsers return a
    // promise here, and React would mistake it for a cleanup function.
    latest.current?.scrollIntoView({ block: "start" });
  }, [turns.length]);
  useEffect(() => () => running.current?.abort(), []);
  useEffect(() => {
    // Without these the page still works, so a failure is only noted.
    api.model().then(setModel, console.error);
    if (runInAddress()) void open(runInAddress());
  }, []);
  useEffect(() => {
    if (turns.length === 0) api.runs().then((r) => setEarlier(r.runs), console.error);
  }, [turns.length]);

  async function open(run: number) {
    setLoading(true); // nothing can be asked meanwhile, or it would be replaced
    setTrouble(null);
    try {
      setTurns(await loadConversation(run));
      setAddress(run);
    } catch (err) {
      const e = err as ApiError;
      if (e.code === "login_required") return onLoggedOut();
      if (e.code === "not_found") setAddress(0);
      else setTrouble({ run, message: e.message });
    } finally {
      setLoading(false);
    }
  }

  function startOver() {
    running.current?.abort();
    setTurns([]);
    setOpenDoc(null);
    setTrouble(null);
    setAddress(0);
  }

  async function stopWork() {
    if (last?.state !== "run") return running.current?.abort();
    // The page then sees that the run has stopped. If this fails, Stop is still there.
    await api.stop(last.run).catch(console.error);
  }

  async function ask(question: string, from: Origin = originOf(turns)) {
    if (busy || question.trim() === "") return;
    const id = Date.now();
    const update = (t: Turn) => setTurns((all) => all.map((old) => (old.id === id ? t : old)));
    const stop = new AbortController();
    running.current = stop;
    setTrouble(null);
    setTurns((all) => [...all, { id, question, state: "working" }]);
    setDraft("");
    try {
      if (!isTicker(question)) {
        const run = (await api.ask(question, from)).id;
        update({ id, question, state: "run", run, status: "queued", from });
        return setAddress(run);
      }
      update({ id, question, state: "done", result: await api.lookup(question, stop.signal) });
    } catch (err) {
      const e = err as ApiError;
      if (e.code === "login_required") return onLoggedOut();
      update({ id, question, state: "failed", code: e.code, message: e.message });
    }
  }

  const closeDoc = useCallback(() => setOpenDoc(null), []);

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
          <div>
            {turns.length > 0 && <button className="quiet" onClick={startOver}>New question</button>}
            <button className="quiet" onClick={logout}>Log out</button>
          </div>
        </header>

        <main className="turns">
          {model?.standIn && (
            <p className="notice">
              This is the demo. The company and its filings are invented, and a script answers instead of an AI model.
            </p>
          )}
          {trouble && (
            <div className="problem">
              <p>{trouble.message}</p>
              <button onClick={() => open(trouble.run)}>Try again</button>
            </div>
          )}
          {loading && <p className="working">Opening…</p>}
          {turns.length === 0 && !loading && !trouble && (
            <section className="welcome">
              <h1>What do you want to know?</h1>
              <p>
                {model?.name === ""
                  ? "Enter a stock ticker to read its latest SEC filings. To ask questions, first set up a model in the server's settings."
                  : "Ask about a company, and Trace answers with quotes from its SEC filings. Or enter a ticker to read them yourself."}
              </p>
              <div className="examples">
                {examples(model).map((t) => (
                  <button key={t} onClick={() => ask(t)}>{t}</button>
                ))}
              </div>
              {earlier.length > 0 && (
                <>
                  <h2>Earlier questions</h2>
                  <ul className="earlier">
                    {earlier.slice(0, 10).map((r) => (
                      <li key={r.id}><button className="quiet" onClick={() => open(r.id)}>{r.question}</button></li>
                    ))}
                  </ul>
                </>
              )}
            </section>
          )}
          {turns.map((t, i) => (
            <article key={t.id} ref={i === turns.length - 1 ? latest : undefined}>
              <p className="question">{t.question}</p>
              <div aria-live="polite">
                {t.state === "run" && (
                  <RunView
                    id={t.run}
                    openPlace={openDoc?.start !== undefined && openDoc.end !== undefined ? { id: openDoc.id, start: openDoc.start, end: openDoc.end } : null}
                    onOpen={setOpenDoc}
                    onEnd={(status) => setTurns((all) => all.map((o) => (o.id === t.id && o.state === "run" ? { ...o, status } : o)))}
                    onAgain={busy ? undefined : () => ask(t.question, t.from)}
                    onLoggedOut={onLoggedOut}
                  />
                )}
                {t.state === "working" && !isTicker(t.question) && <p className="working">Sending…</p>}
                {t.state === "working" && isTicker(t.question) && (
                  <p className="working">Reading filings from the SEC. The first time takes a little while.</p>
                )}
                {t.state === "failed" && (
                  <div className="problem">
                    <p>{t.message}{t.code === "stopped" && " Filings that finished downloading are saved."}</p>
                    {!["not_a_ticker", "unknown_ticker", "no_model", "bad_question"].includes(t.code) && (
                      <button disabled={busy} onClick={() => ask(t.question)}>Try again</button>
                    )}
                  </div>
                )}
                {t.state === "done" && <Answer result={t.result} openDoc={openDoc?.id ?? null} onOpen={(id) => setOpenDoc({ id })} />}
              </div>
            </article>
          ))}
        </main>

        <form className="composer" onSubmit={submit}>
          <input
            aria-label="Question or stock ticker"
            placeholder={turns.length === 0 ? "A question, or a ticker such as TSLA" : "Ask a follow-up, or enter a ticker"}
            maxLength={500}
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
          />
          {busy && !loading ? (
            <button type="button" onClick={stopWork}>Stop</button>
          ) : (
            <button className="primary" disabled={loading || draft.trim() === ""}>Send</button>
          )}
        </form>
      </div>
      {openDoc !== null && (
        <DocumentPane
          key={openDoc.id}
          id={openDoc.id}
          quote={openDoc.start !== undefined && openDoc.end !== undefined ? { start: openDoc.start, end: openDoc.end } : undefined}
          onClose={closeDoc}
        />
      )}
    </div>
  );
}

function examples(model: { name: string; standIn: boolean } | null): string[] {
  if (model?.standIn) return ["Why did Demo Motors fall?", "Is there a lawsuit against DEMO?", "DEMO"];
  if (model?.name) return ["Why did TSLA fall?", "What did Apple report last quarter?", "F"];
  return ["TSLA", "AAPL", "F"];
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
