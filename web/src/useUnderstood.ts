import { useEffect, useState } from "react";
import { type ApiError, api, type Understood } from "./api.ts";

const seen = new Map<string, Understood>();
let quietUntil = 0; // set when the server says there were too many requests

// useUnderstood reads the question while it is typed. It only helps, so it never
// shows an error: searching works without it.
export function useUnderstood(text: string): { understood: Understood; old: boolean } | null {
  const q = text.trim();
  const [shown, setShown] = useState<{ q: string; understood: Understood } | null>(null);

  useEffect(() => {
    if (q.length < 3) return;
    const known = seen.get(q);
    if (known) {
      setShown({ q, understood: known });
      return;
    }
    const stop = new AbortController();
    const timer = setTimeout(() => {
      if (Date.now() < quietUntil) return setShown(null);
      api.understand(q, stop.signal).then(
        ({ understood }) => {
          if (seen.size > 200) seen.clear();
          seen.set(q, understood);
          setShown({ q, understood });
        },
        (e: ApiError) => {
          if (e.code === "cancelled") return;
          if (e.status === 429) quietUntil = Date.now() + (e.retryAfter || 60) * 1000;
          setShown(null);
        },
      );
    }, 250);
    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [q]);

  return shown && q.length >= 3 ? { understood: shown.understood, old: shown.q !== q } : null;
}
