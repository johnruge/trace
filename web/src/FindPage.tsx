import { type FormEvent, useEffect, useRef, useState } from "react";
import { type AccountState } from "./App.tsx";
import { findAddress } from "./address.ts";
import { api, type Understood } from "./api.ts";
import { go, Link } from "./navigation.tsx";
import { useTitle } from "./parts.tsx";
import { readingRows } from "./reading.ts";
import { clearRecent, loadRecent, rememberRecent } from "./recent.ts";
import { Results } from "./Results.tsx";
import { useFind } from "./useFind.ts";
import { useUnderstood } from "./useUnderstood.ts";

export function FindPage({ q, account }: { q: string; account: AccountState }) {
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

  // Signed-in questions are kept by the server, and only if the person wants that.
  const signedOut = account !== null && account !== "unreachable" && !account.signedIn;
  useEffect(() => {
    if (q && signedOut) rememberRecent(q);
  }, [q, signedOut]);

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
        <h1>See what a company reported, in its own filings.</h1>
        <p className="small">
          Every number and quote links to its place in an SEC filing. No AI, no account needed. <Link href="/agents">Connect your agent →</Link>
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
          <button>Find</button>
          {q && <Link className="small clear" href="/">Clear</Link>}
        </div>
        {reading && <Reading understood={reading.understood} old={reading.old} />}
      </form>
      {search ? (
        <Results q={q} search={search} searchAgain={searchAgain} />
      ) : (
        !text && <Recent account={account} />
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

function Recent({ account }: { account: AccountState }) {
  const signedIn = account !== null && account !== "unreachable" && account.signedIn;
  const [questions, setQuestions] = useState<string[]>([]);

  useEffect(() => {
    if (account === null) return;
    if (!signedIn) return setQuestions(loadRecent());
    let gone = false;
    setQuestions([]);
    api.questions().then(
      (reply) => { if (!gone) setQuestions((reply.questions ?? []).slice(0, 8).map((saved) => saved.q)); },
      () => {}, // the list is only a shortcut
    );
    return () => { gone = true; };
  }, [account, signedIn]);

  if (questions.length === 0) return null;
  return (
    <section className="recent small" aria-label={signedIn ? "Saved questions" : "Recent questions"}>
      <ul>
        {questions.map((q, i) => <li key={i}><Link href={findAddress(q)}>{q}</Link></li>)}
      </ul>
      {signedIn
        ? <Link href="/account">All saved questions</Link>
        : <button type="button" onClick={() => { clearRecent(); setQuestions([]); }}>Clear recent</button>}
    </section>
  );
}
