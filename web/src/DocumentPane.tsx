import { useEffect, useRef, useState } from "react";
import { ApiError, api, type DocumentText } from "./api.ts";
import { documentLabel, formatDate } from "./format.ts";

export function DocumentPane({ id, onClose }: { id: number; onClose: () => void }) {
  const [doc, setDoc] = useState<DocumentText | null>(null);
  const [error, setError] = useState("");
  const close = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const stop = new AbortController();
    api.document(id, stop.signal).then(setDoc, (e: ApiError) => {
      if (e.code !== "stopped") setError(e.message);
    });
    return () => stop.abort();
  }, [id]);

  useEffect(() => {
    close.current?.focus();
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  return (
    <aside className="doc" aria-label="Filing text">
      <header>
        <strong>{doc ? `${doc.form}: ${documentLabel(doc.type)}` : "Opening…"}</strong>
        <button ref={close} className="quiet" onClick={onClose}>Close</button>
      </header>
      {error && <p className="error" role="alert">{error}</p>}
      {doc && (
        <>
          <p className="meta">
            {doc.company} · Filed {formatDate(doc.filingDate)} ·{" "}
            <a href={doc.url} target="_blank" rel="noreferrer">Original on sec.gov</a>
          </p>
          {/* React escapes this, so nothing inside a filing can run as code. */}
          <div className="text" tabIndex={0}>{doc.text}</div>
          <p className="meta print" title="A fingerprint of the exact file Trace downloaded">
            Saved {new Date(doc.fetchedAt).toLocaleString()} · SHA-256 {doc.sha256.slice(0, 16)}…
          </p>
        </>
      )}
    </aside>
  );
}
