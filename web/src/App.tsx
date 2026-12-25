import { type FormEvent, useEffect, useState } from "react";
import { ApiError, api } from "./api.ts";
import { Chat } from "./Chat.tsx";

type State = "checking" | "out" | "in" | "offline";

export function App() {
  const [state, setState] = useState<State>("checking");

  const check = () => {
    setState("checking");
    api.session().then(
      () => setState("in"),
      (e: ApiError) => setState(e.code === "login_required" ? "out" : "offline"),
    );
  };
  useEffect(check, []);

  if (state === "checking") return null;
  if (state === "offline") {
    return (
      <main className="center">
        <div className="card">
          <h1>Trace isn't answering</h1>
          <p>The page loaded, but the server behind it didn't respond.</p>
          <button className="primary" onClick={check}>Try again</button>
        </div>
      </main>
    );
  }
  if (state === "out") return <Login onDone={() => setState("in")} />;
  return <Chat onLoggedOut={() => setState("out")} />;
}

function Login({ onDone }: { onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      await api.login(password);
      onDone();
    } catch (err) {
      setError((err as ApiError).message);
      setBusy(false);
    }
  }

  return (
    <main className="center">
      <form className="card" onSubmit={submit}>
        <h1>Trace</h1>
        <p>Research with sources you can check.</p>
        <label htmlFor="password">Password</label>
        <input
          id="password"
          type="password"
          autoComplete="current-password"
          autoFocus
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <p className="error" role="alert">{error}</p>
        <button className="primary" disabled={busy}>{busy ? "Checking…" : "Log in"}</button>
      </form>
    </main>
  );
}
