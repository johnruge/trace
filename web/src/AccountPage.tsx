import { type FormEvent, useCallback, useEffect, useState } from "react";
import type { AccountState } from "./App.tsx";
import { findAddress } from "./address.ts";
import { type ApiError, api, type SavedQuestion } from "./api.ts";
import { formatTime } from "./format.ts";
import { Link } from "./navigation.tsx";
import { ConfirmButton, CopyText, useTitle } from "./parts.tsx";

type Props = { account: AccountState; checkAccount: () => Promise<void>; newKey: string; setNewKey: (key: string) => void };

export function AccountPage({ account, checkAccount, newKey, setNewKey }: Props) {
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  useTitle("Account");

  // Every button here does one thing on the server, then asks what is true now.
  const act = useCallback(async (work: () => Promise<unknown>) => {
    setBusy(true);
    setProblem("");
    try {
      await work();
    } catch (e) {
      setProblem((e as ApiError).message);
    }
    await checkAccount();
    setBusy(false);
  }, [checkAccount]);

  return (
    <>
      <p><Link href="/">← New search</Link></p>
      <h1>Account</h1>
      <p role="alert" className="problem">{problem}</p>
      {newKey && (
        <section className="notice" aria-label="Your new key">
          <p>This is your key. Save it now, in a password manager if you have one. It is shown only once and can't be recovered.</p>
          <CopyText label="key" text={newKey} />
          <button type="button" onClick={() => setNewKey("")}>I saved it</button>
        </section>
      )}
      {account === null && <p role="status">Checking…</p>}
      {account === "unreachable" && (
        <p>Can't reach Trace. <button type="button" onClick={() => void checkAccount()}>Try again</button></p>
      )}
      {account !== null && account !== "unreachable" && (account.signedIn
        ? <SignedIn saving={account.saveQuestions} busy={busy} act={act} forgetKey={() => setNewKey("")} />
        : <SignedOut busy={busy} act={act} onKey={setNewKey} />)}
    </>
  );
}

type Act = (work: () => Promise<unknown>) => Promise<void>;

function SignedOut({ busy, act, onKey }: { busy: boolean; act: Act; onKey: (key: string) => void }) {
  const [key, setKey] = useState("");

  function signIn(e: FormEvent) {
    e.preventDefault();
    void act(() => api.login(key.trim()));
  }

  return (
    <>
      <p>Optional. An account gives 4 times the limits and saves your questions for 30 days. It is one private key, with no email.</p>
      <p>
        <button type="button" disabled={busy} onClick={() => act(async () => onKey((await api.createAccount()).key))}>Create account</button>
      </p>
      <h2>Already have a key?</h2>
      <form onSubmit={signIn}>
        {/* Password managers save a key only next to a user name. */}
        <input className="unseen" type="text" name="username" autoComplete="username" value="Trace key" readOnly tabIndex={-1} aria-hidden="true" />
        <label htmlFor="key" className="small">Your key</label>
        <input
          id="key"
          name="password"
          type="password"
          autoComplete="current-password"
          required
          value={key}
          onChange={(e) => setKey(e.target.value)}
        />
        <button className="find" disabled={busy}>Sign in</button>
      </form>
    </>
  );
}

function SignedIn({ saving, busy, act, forgetKey }: { saving: boolean; busy: boolean; act: Act; forgetKey: () => void }) {
  const [questions, setQuestions] = useState<SavedQuestion[] | null>(null);
  const [problem, setProblem] = useState("");

  const load = useCallback(
    () => api.questions().then((r) => { setQuestions(r.questions ?? []); setProblem(""); }, (e: ApiError) => setProblem(e.message)),
    [],
  );
  useEffect(() => void load(), [load]);

  const change = (work: () => Promise<unknown>) => act(async () => {
    await work();
    await load();
  });

  return (
    <>
      <h2>Saved questions</h2>
      {problem && <p className="problem">{problem}</p>}
      {questions?.length === 0 && <p className="small">Nothing saved yet.</p>}
      {questions && questions.length > 0 && (
        <>
          <ul className="saved">
            {questions.map((s) => (
              <li key={s.id}>
                <Link href={findAddress(s.q)}>{s.q}</Link>
                <span className="small">
                  {formatTime(s.askedAt)}{" "}
                  <button type="button" disabled={busy} aria-pressed={s.pinned} aria-label={`Pin: ${s.q}`} onClick={() => change(() => api.pin(s.id, !s.pinned))}>
                    {s.pinned ? "Pinned" : "Pin"}
                  </button>{" "}
                  <button type="button" disabled={busy} aria-label={`Delete: ${s.q}`} onClick={() => change(() => api.deleteQuestion(s.id))}>Delete</button>
                </span>
              </li>
            ))}
          </ul>
          <p><ConfirmButton label="Delete all" question="Delete every saved question, including pinned ones?" onConfirm={() => change(api.deleteQuestions)} /></p>
        </>
      )}
      <p>
        <label className="switch">
          <input type="checkbox" checked={saving} disabled={busy} onChange={(e) => act(() => api.setSaving(e.target.checked))} />
          {" "}Save my questions for 30 days
        </label>
      </p>
      <p><button type="button" disabled={busy} onClick={() => { forgetKey(); void act(api.logout); }}>Sign out</button></p>
      <p>
        <ConfirmButton
          label="Delete account"
          question="Delete this account and everything saved in it? This can't be undone."
          onConfirm={() => { forgetKey(); void act(api.deleteAccount); }}
        />
      </p>
    </>
  );
}
