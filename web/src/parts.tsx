// Small pieces used on more than one page.
import { useEffect, useRef, useState } from "react";

export function useTitle(title: string) {
  useEffect(() => {
    document.title = title ? `${title} · Trace` : "Trace";
  }, [title]);
}

// Text to copy, with its button. If the browser refuses to copy, the text is
// selected so that the person can.
export function CopyText({ label, text }: { label: string; text: string }) {
  const [message, setMessage] = useState("");
  const code = useRef<HTMLElement>(null);

  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setMessage("Copied");
    } catch {
      if (code.current) getSelection()?.selectAllChildren(code.current);
      setMessage("Selected. Copy it with your keyboard or menu.");
    }
  }

  return (
    <div className="copy">
      <code ref={code}>{text}</code>
      <button type="button" onClick={copy} aria-label={`Copy ${label}`}>Copy</button>
      <span className="small" role="status">{message}</span>
    </div>
  );
}

// ConfirmButton asks once more on the page before doing something final.
export function ConfirmButton({ label, question, onConfirm }: { label: string; question: string; onConfirm: () => void }) {
  const [asking, setAsking] = useState(false);
  if (!asking) return <button type="button" onClick={() => setAsking(true)}>{label}</button>;
  return (
    <span className="confirm" role="group" aria-label={label}>
      <span role="alert">{question}</span>{" "}
      <button type="button" onClick={() => { setAsking(false); onConfirm(); }}>Yes, delete</button>{" "}
      <button type="button" autoFocus onClick={() => setAsking(false)}>Keep</button>
    </span>
  );
}

// Quote shows a filing's words. React escapes them, so nothing in a filing can run.
// whole is the section around them, for those who want more.
export function Quote({ text, whole }: { text: string; whole?: string }) {
  const [open, setOpen] = useState(false);
  // Some filings begin with lines of characters that can't be seen.
  const visible = (words: string) => words.replace(/^[\s\u200b\ufeff]+/, "");
  const long = whole !== undefined || text.length > 260 || text.split("\n").length > 4;
  return (
    <>
      <blockquote className={long && !open ? "short" : undefined}>{visible(open && whole ? whole : text)}</blockquote>
      {long && (
        <button type="button" className="small" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? "Show less" : whole ? "Show the whole section" : "Show all"}
        </button>
      )}
    </>
  );
}
