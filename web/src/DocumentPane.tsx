import { useEffect, useMemo, useRef, useState } from "react";
import { ApiError, api, type DocumentText } from "./api.ts";
import { cutAtBytes, documentLabel, formatDate } from "./format.ts";

// quote is the part to mark and show first, in bytes of the text.
export function DocumentPane({ id, quote, onClose }: { id: number; quote?: { start: number; end: number }; onClose: () => void }) {
  const [doc, setDoc] = useState<DocumentText | null>(null);
  const [error, setError] = useState("");
  const close = useRef<HTMLButtonElement>(null);
  const mark = useRef<HTMLElement>(null);

  useEffect(() => {
    const stop = new AbortController();
    api.document(id, stop.signal).then(setDoc, (e: ApiError) => {
      if (e.code !== "stopped") setError(e.message);
    });
    return () => stop.abort();
  }, [id]);

  const start = quote?.start;
  const end = quote?.end;
  const parts = useMemo(
    () => (doc && start !== undefined && end !== undefined ? cutAtBytes(doc.text, start, end) : null),
    [doc, start, end],
  );
  useEffect(() => {
    mark.current?.scrollIntoView({ block: "center" });
  }, [parts]);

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
          <div className="text" tabIndex={0}>
            {parts ? <>{parts[0]}<mark ref={mark}>{parts[1]}</mark>{parts[2]}</> : doc.text}
          </div>
          <p className="meta print" title="A fingerprint of the exact file Trace downloaded">
            Saved {new Date(doc.fetchedAt).toLocaleString()} · SHA-256 {doc.sha256.slice(0, 16)}…
          </p>
        </>
      )}
    </aside>
  );
}
