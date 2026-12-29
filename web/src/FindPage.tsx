import { type FormEvent, useEffect, useRef, useState } from "react";
import { findAddress } from "./address.ts";
import { type Understood } from "./api.ts";
import { go, Link } from "./navigation.tsx";
import { useTitle } from "./parts.tsx";
import { readingRows } from "./reading.ts";
import { clearRecent, loadRecent, rememberRecent } from "./recent.ts";
import { Results } from "./Results.tsx";
import { useFind } from "./useFind.ts";
import { useUnderstood } from "./useUnderstood.ts";

export function FindPage({ q }: { q: string }) {
  const [text, setText] = useState(q);
  const [searchedFor, setSearchedFor] = useState(q);
  const [search, searchAgain] = useFind(q);
  const typed = useUnderstood(text);
  // The search says how it read the question too, in case the live reading failed.
  const searched = text.trim() === q ? search?.reply?.understood : undefined;
  const reading = searched ? { understood: searched, old: false } : typed;
  const input = useRef<HTMLInputElement>(null);
  useTitle(q);

  // Back, Forward and links change the question, and the input must follow.
  if (q !== searchedFor) {
    setSearchedFor(q);
    setText(q);
  }

  useEffect(() => {
    if (!q) input.current?.focus();
  }, [q]);

  useEffect(() => {
    if (q) rememberRecent(q);
  }, [q]);

  function submit(e: FormEvent) {
    e.preventDefault();
    const asked = text.trim();
    if (!asked) input.current?.focus();
    else if (asked === q) searchAgain();
    else go(findAddress(asked));
  }

  return (
    <>
      <div className="intro">
        <h1>See what a company has reported in its filings.</h1>
        <p>
          A quick tool that helps you, or your agents, do and check financial research. It follows fixed rules, not AI:
          the same question about the same filings always gets the same answer, with links to the source. No login needed.
        </p>
      </div>
      {/* The action makes this work as an ordinary form too. */}
      <form role="search" action="/" method="get" onSubmit={submit}>
        <label className="unseen" htmlFor="q">Question about a company's SEC filings</label>
        <div className="ask">
          <input
            ref={input}
            id="q"
            name="q"
            type="text"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="microsoft earnings last quarter"
            maxLength={300}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            enterKeyHint="search"
          />
          <button>Search</button>
          {q && <Link className="small clear" href="/">Clear</Link>}
        </div>
        {reading && <Reading understood={reading.understood} old={reading.old} />}
      </form>
      {search ? (
        <Results q={q} search={search} searchAgain={searchAgain} />
      ) : (
        !text && <Recent />
      )}
    </>
  );
}

// Not announced to screen readers, because it changes while the person types.
function Reading({ understood, old }: { understood: Understood; old: boolean }) {
  return (
    <dl className={old ? "reading old" : "reading"} aria-label="How your words were read">
      {readingRows(understood).map((row) => (
        <div key={row.label}>
          <dt>{row.label}</dt>
          <dd>{row.value}</dd>
        </div>
      ))}
    </dl>
  );
}

function Recent() {
  const [questions, setQuestions] = useState(loadRecent);
  if (questions.length === 0) return null;
  return (
    <section className="recent small" aria-label="Recent questions">
      <ul>
        {questions.map((q) => <li key={q}><Link href={findAddress(q)}>{q}</Link></li>)}
      </ul>
      <button type="button" onClick={() => { clearRecent(); setQuestions([]); }}>Clear recent</button>
    </section>
  );
}
