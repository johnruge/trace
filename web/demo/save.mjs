// Saves real answers for the demo site from a running copy of Trace:
//   npm run save-demo                (from http://localhost:8080)
// It makes about 40 requests, and waits if it reaches a limit.
import { mkdir, readFile, rm, writeFile } from "node:fs/promises";

const trace = process.argv[2] ?? "http://localhost:8080";
const here = new URL("./", import.meta.url);
const questions = JSON.parse(await readFile(new URL("questions.json", here), "utf8"));

async function get(path, options) {
  for (;;) {
    const res = await fetch(trace + path, options);
    if (res.status === 429) {
      await new Promise((done) => setTimeout(done, 1000 * (Number(res.headers.get("Retry-After")) || 60)));
      continue;
    }
    if (!res.ok) throw new Error(`${path}: ${res.status} ${await res.text()}`);
    return res;
  }
}

// What an agent gets when it calls the tool.
async function asAgent(question) {
  const res = await get("/mcp", {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json, text/event-stream", "MCP-Protocol-Version": "2025-11-25" },
    body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "search_filings", arguments: { question } } }),
  });
  const { result, error } = await res.json();
  if (error || result.isError) throw new Error(`${question}: ${JSON.stringify(error ?? result)}`);
  return result.structuredContent ?? JSON.parse(result.content[0].text);
}

const filings = new URL("public/filings/", here);
await rm(filings, { recursive: true, force: true });
await mkdir(filings, { recursive: true });

const answers = {};
const documents = {};
for (const { q } of questions) {
  const reply = await (await get(`/api/find?${new URLSearchParams({ q })}`)).json();
  if (reply.status === "fetching" || reply.status === "unavailable") throw new Error(`${q}: ${reply.status}. Ask it on the page first.`);
  if (reply.demo) throw new Error("This copy has invented data. Use one with real filings.");
  answers[q] = { reply, agent: await asAgent(q) };

  for (const place of (reply.results ?? []).flatMap((r) => [r, r.announcement]).filter((p) => p?.documentId)) {
    const id = place.documentId;
    const start = place.startByte ?? 0;
    const end = place.endByte ?? 0;
    if (!documents[id]) {
      const { company, form, filed, sourceUrl } = await (await get(`/api/documents/${id}?start=0&max=500`)).json();
      documents[id] = { company, form, filed, sourceUrl };
    }
    // The server has already removed anything that could run or load from this page.
    const page = await (await get(`/api/documents/${id}/original?start=${start}&end=${end}`)).text();
    await writeFile(new URL(`${id}-${start}-${end}.html`, filings), page);
  }
}

const savedOn = new Date().toLocaleDateString("en-CA");
await writeFile(new URL("answers.json", here), JSON.stringify({ savedOn, answers, documents }, null, 1) + "\n");
console.log(`Saved ${questions.length} answers and ${Object.keys(documents).length} filings.`);
