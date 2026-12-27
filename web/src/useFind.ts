import { useEffect, useState } from "react";
import { type ApiError, api, type Reply } from "./api.ts";

export type Search = {
  state: "searching" | "waiting" | "done" | "slow"; // slow: gave up waiting for the download
  reply?: Reply;
  problem?: string;
};

const longestWait = 2 * 60_000;

// Finished searches, so that Back shows them at once and at the same place.
const finished = new Map<string, { search: Search; at: number }>();
const keepFor = 10 * 60_000;

function remembered(q: string): Search | undefined {
  const kept = finished.get(q);
  return kept && Date.now() - kept.at < keepFor ? kept.search : undefined;
}

// useFind searches, and keeps asking while filings are being downloaded.
export function useFind(q: string): [Search | null, () => void] {
  const [current, setCurrent] = useState<{ q: string; search: Search } | null>(null);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const known = remembered(q);
    if (known) setCurrent({ q, search: known });
    if (!q || known) return;

    const stop = new AbortController();
    const started = Date.now();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let reply: Reply | undefined;
    const show = (search: Search) => setCurrent({ q, search });
    // Stop once the next request would be past the longest wait.
    const again = (seconds: number) => {
      const wait = Math.max(1, seconds) * 1000;
      if (Date.now() - started + wait > longestWait) return show({ state: "slow", reply });
      show({ state: "waiting", reply });
      timer = setTimeout(ask, wait);
    };

    async function ask() {
      try {
        reply = await api.find(q, stop.signal);
        if (stop.signal.aborted) return;
        if (reply.status === "fetching") return again(reply.retryAfter ?? 3);
        const search: Search = { state: "done", reply };
        if (reply.status !== "unavailable") {
          if (finished.size > 20) finished.clear();
          finished.set(q, { search, at: Date.now() });
        }
        show(search);
      } catch (err) {
        const e = err as ApiError;
        if (e.code === "cancelled") return;
        // While waiting, "too many requests" only means asking less often.
        if (e.status === 429 && reply) return again(e.retryAfter || 10);
        show({ state: "done", reply, problem: e.message });
      }
    }

    show({ state: "searching" });
    ask();
    return () => {
      clearTimeout(timer);
      stop.abort();
    };
  }, [q, attempt]);

  function searchAgain() {
    finished.delete(q);
    setAttempt((n) => n + 1);
  }

  if (!q) return [null, searchAgain];
  return [current?.q === q ? current.search : (remembered(q) ?? { state: "searching" }), searchAgain];
}
