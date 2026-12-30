import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { documentAddress, findAddress, originalAddress, type Page } from "./address.ts";
import { ApiError, api, type DocumentPart } from "./api.ts";
import { formatDate, secLink } from "./format.ts";
import { Link, SecLink } from "./navigation.tsx";
import { Quote, useTitle } from "./parts.tsx";
import { cutPassage, earlierWindow, firstWindow, join, laterWindow } from "./windows.ts";

type Props = { page: Extract<Page, { name: "document" }> };

// A new address makes a new DocumentPage, so nothing from the last one is left.
export function DocumentPage({ page }: Props) {
  const { id, range, q, view } = page;
  const [doc, setDoc] = useState<DocumentPart | null>(null);
  const [problem, setProblem] = useState("");
  const [missing, setMissing] = useState(id === null);
  useTitle(doc ? `${doc.company} ${doc.form}, ${formatDate(doc.filed)}` : "Filing");

  const start = range?.start ?? 0;
  const end = range?.end ?? 0;
  useEffect(() => {
    if (id === null) return;
    const stop = new AbortController();
    const first = firstWindow(start);
    api.document(id, first.start, first.max, stop.signal)
      // If the passage isn't there, the document is shown from its start instead.
      .then((part) => (part.startByte > 0 && !cutPassage(part, start, end) ? api.document(id, 0, first.max, stop.signal) : part))
      .then(setDoc, (e: ApiError) => {
        if (e.code === "cancelled") return;
        setMissing(e.status === 404);
        setProblem(e.message);
      });
    return () => stop.abort();
  }, [id, start, end]);

  const back = q ? <Link href={findAddress(q)}>← Results</Link> : <Link href="/">← New search</Link>;
  if (problem || id === null) {
    return (
      <>
        <p>{back}</p>
        <h1>{problem || "That isn't a document address."}</h1>
        {missing
          ? <p>It may have been typed or copied wrongly. <Link href="/">New search</Link></p>
          : <p><a href={location.href}>Try again</a></p>}
      </>
    );
  }
  if (!doc) return <><p>{back}</p><p role="status" className="working">Opening the filing…</p></>;

  const parts = range && cutPassage(doc, range.start, range.end);
  const passage = parts ? range : null;
  const source = secLink(doc.sourceUrl) ?? secLink(doc.filingUrl);

  return (
    <>
      <p>{back}</p>
      <h1>{doc.company} · {doc.form} · filed {formatDate(doc.filed)}</h1>
      {source && <p><SecLink href={source}>Original on sec.gov</SecLink></p>}
      {(page.badRange || (range && !parts)) && <p>That passage couldn't be found, so this is the start of the document.</p>}
      {parts && <Quote text={parts[1]} />}
      <nav className="views" aria-label="View">
        <Link keepScroll href={documentAddress(id, range, q)} aria-current={view === "filing" ? "page" : undefined}>Filing</Link>
        <Link keepScroll href={documentAddress(id, range, q, "text")} aria-current={view === "text" ? "page" : undefined}>Text</Link>
      </nav>
      {view === "filing" ? (
        <Original address={originalAddress(id, passage)} title={`${doc.form} filed ${formatDate(doc.filed)} by ${doc.company}`} />
      ) : (
        <FilingText doc={doc} setDoc={setDoc} parts={parts} />
      )}
      <p className="small">
        Saved {formatDate(doc.savedAt.slice(0, 10))} · <span title={doc.sha256}>SHA-256 {doc.sha256.slice(0, 16)}…</span>
      </p>
    </>
  );
}

// An empty sandbox blocks scripts, forms and pop-ups in the filing's own HTML.
export function Original({ address, title }: { address: string; title: string }) {
  const frame = useRef<HTMLIFrameElement>(null);
  const jumped = useRef(false);

  // Chrome often misses the #passage part of a sandboxed frame's first address,
  // because it jumps before the frame has its size. So the jump is made once the
  // filing has loaded. replace() adds no extra step to the Back button.
  function jump() {
    if (jumped.current || !address.includes("#")) return;
    jumped.current = true;
    frame.current?.contentWindow?.location.replace(new URL(address, location.href));
  }
  return <iframe ref={frame} sandbox="" src={address} title={title} onLoad={jump} />;
}

type TextProps = { doc: DocumentPart; setDoc: (doc: DocumentPart) => void; parts: [string, string, string] | null };

function FilingText({ doc, setDoc, parts }: TextProps) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const mark = useRef<HTMLElement>(null);
  const heightBefore = useRef<number | null>(null);

  useEffect(() => {
    mark.current?.scrollIntoView({ block: "center" });
    mark.current?.focus({ preventScroll: true });
  }, []);

  // Text added above would push what is being read down the page.
  useLayoutEffect(() => {
    if (heightBefore.current === null) return;
    window.scrollBy(0, document.documentElement.scrollHeight - heightBefore.current);
    heightBefore.current = null;
  }, [doc.startByte]);

  async function more(where: "earlier" | "later") {
    setBusy(true);
    setProblem("");
    try {
      const ask = where === "earlier" ? earlierWindow(doc) : laterWindow(doc);
      const part = await api.document(doc.id, ask.start, ask.max);
      const joined = where === "earlier" ? join(part, doc) : join(doc, part);
      if (!joined) throw new ApiError("unavailable", "That part couldn't be loaded. Try again.");
      if (where === "earlier") heightBefore.current = document.documentElement.scrollHeight;
      setDoc({ ...doc, ...joined });
    } catch (e) {
      setProblem((e as ApiError).message);
    }
    setBusy(false);
  }

  if (doc.totalBytes === 0) return <p>This document has no readable text. Open it on sec.gov.</p>;
  return (
    <div className="text">
      {doc.startByte > 0 && <button type="button" disabled={busy} onClick={() => more("earlier")}>Show earlier</button>}
      <div className="words">
        {parts ? <>{parts[0]}<mark id="passage" ref={mark} tabIndex={-1}>{parts[1]}</mark>{parts[2]}</> : doc.text}
      </div>
      <p role="alert" className="problem">{problem}</p>
      {doc.endByte < doc.totalBytes && <button type="button" disabled={busy} onClick={() => more("later")}>Show later</button>}
    </div>
  );
}
