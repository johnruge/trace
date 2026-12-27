import { useEffect, useRef, useState } from "react";
import { ApiError, type Answer, type Progress, api, isOver } from "./api.ts";
import { describeStep } from "./format.ts";

export type Place = { id: number; start: number; end: number };

const pollEach = 1500;
const slowStart = 15_000;

// RunView follows one question until it is answered. The work happens on the
// server, so closing or refreshing the page doesn't stop it.
export function RunView({ id, openPlace, onOpen, onEnd, onAgain, onLoggedOut }: {
  id: number;
  openPlace: Place | null;
  onOpen: (p: Place) => void;
  onEnd: (status: Progress["status"]) => void;
  onAgain?: () => void;
  onLoggedOut: () => void;
}) {
  const [run, setRun] = useState<Progress | null>(null);
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [trouble, setTrouble] = useState("");
  const [slow, setSlow] = useState(false);
  // The newest version of each callback, so that a new one doesn't restart the polling.
  const calls = useRef({ onEnd, onLoggedOut });
  calls.current = { onEnd, onLoggedOut };

  useEffect(() => {
    const stop = new AbortController();
    const began = Date.now();
    let timer: ReturnType<typeof setTimeout> | undefined;
    async function look() {
      try {
        const now = await api.run(id, stop.signal);
        if (now.status === "done") setAnswer(await api.answer(id, stop.signal));
        setRun(now);
        setTrouble("");
        setSlow(now.status === "queued" && Date.now() - began > slowStart);
        if (isOver(now.status)) return calls.current.onEnd(now.status);
      } catch (err) {
        const e = err as ApiError;
        if (e.code === "stopped") return;
        if (e.code === "login_required") return calls.current.onLoggedOut();
        setTrouble(e.message);
        if (e.code === "not_found") return calls.current.onEnd("failed");
      }
      timer = setTimeout(look, pollEach);
    }
    void look();
    return () => {
      stop.abort();
      clearTimeout(timer);
    };
  }, [id]);

  const steps = (run?.steps ?? []).map((s) => describeStep(s.name)).filter((s) => s !== null);
  const list = <ol className="steps">{steps.map((s, i) => <li key={i}>{s}</li>)}</ol>;
  const again = onAgain && <button onClick={onAgain}>Ask again</button>;

  return (
    <div className="answer">
      {trouble && <p className="problem">{trouble}</p>}
      {(!run || !isOver(run.status)) && (
        <>
          {list}
          {!trouble && (
            <p className="working">
              {run?.status !== "running" ? "Waiting to start…"
                : run.steps.length > 0 ? "Working on it…"
                : "Getting the newest filings from the SEC. The first time takes a little while."}
              {slow && " This is taking longer than it should. Is the worker running?"}
            </p>
          )}
        </>
      )}
      {run?.status === "failed" && (
        <div className="problem"><p>{run.problem ?? "Something went wrong while working on this."}</p>{again}</div>
      )}
      {run?.status === "stopped" && <div className="problem"><p>Stopped.</p>{again}</div>}
      {answer && <AnswerView answer={answer} openPlace={openPlace} onOpen={onOpen} />}
      {run && isOver(run.status) && steps.length > 0 && (
        <details><summary>What Trace did</summary>{list}</details>
      )}
    </div>
  );
}

function AnswerView({ answer, openPlace, onOpen }: { answer: Answer; openPlace: Place | null; onOpen: (p: Place) => void }) {
  const { about, warning, claims, removed } = answer;
  return (
    <>
      <p>From the SEC filings of <strong>{about}</strong>:</p>
      {warning && <p className="problem">{warning}</p>}
      {claims.length === 0 ? (
        <p><strong>No evidence found.</strong> Trace found nothing it could quote to answer this, so it makes no claim.</p>
      ) : (
        <>
          <ol className="claims">
            {claims.map((c, i) => (
              <li key={i}>
                <p>{c.text}</p>
                {c.quotes.map((q, j) => {
                  const place = { id: Number(q.source), start: q.start, end: q.end };
                  const open = openPlace?.id === place.id && openPlace.start === place.start && openPlace.end === place.end;
                  return (
                    <figure key={j}>
                      <button className="quote" aria-pressed={open} title="Show this in the filing" onClick={() => onOpen(place)}>
                        <q>{q.text}</q>
                      </button>
                      <figcaption className="meta">
                        {q.title} · <a href={q.url} target="_blank" rel="noreferrer">Original on sec.gov</a>
                      </figcaption>
                    </figure>
                  );
                })}
              </li>
            ))}
          </ol>
          <p className="meta">
            Every quote is really in its filing. A model judged that it supports the claim, and can be wrong, so check it.
            If one of these explains a price move, it is a likely cause, not a proven one.
          </p>
        </>
      )}
      {removed.length > 0 && (
        <details>
          <summary>{removed.length === 1 ? "1 claim was removed" : `${removed.length} claims were removed`}</summary>
          <ul className="removed">
            {removed.map((r, i) => <li key={i}>{r.text} <span className="meta">Why: {r.problem}</span></li>)}
          </ul>
        </details>
      )}
    </>
  );
}
