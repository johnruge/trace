import { findAddress } from "./address.ts";
import { Link } from "./navigation.tsx";
import { useTitle } from "./parts.tsx";

const examples = [
  "microsoft earnings last quarter",
  "ford revenue, net income and eps in 2025",
  "has tesla changed leadership recently?",
  "nvidia share buybacks in 2026",
  "coca-cola dividend this year",
  "ford new debt this year",
  "apple shareholder vote",
];

export function AboutPage() {
  useTitle("About");

  return (
    <article className="prose">
      <h1>About Trace</h1>
      <p className="lede">Trace grounds you and your AI agents in SEC filings: ask what a US-listed company reported or announced, and get the proof.</p>

      <div className="notes">
        <section>
          <h2>Ask</h2>
          <p>Name a company, what you want to know, and a time if it matters.</p>
        </section>
        <section>
          <h2>Find</h2>
          <p>Trace searches the filings on your computer, and downloads missing ones.</p>
        </section>
        <section>
          <h2>Check</h2>
          <p>Every number and quote links to the filing it came from.</p>
        </section>
      </div>

      <details className="fold">
        <summary>What to ask</summary>
        <ul>{examples.map((q) => <li key={q}><Link href={findAddress(q)}>{q}</Link></li>)}</ul>
      </details>

      <details className="fold">
        <summary>What it can't do</summary>
        <ul>
          <li>Catch everything. Nothing found doesn't mean nothing happened.</li>
          <li>Read proxy statements or foreign companies' reports.</li>
          <li>Give share prices, forecasts or advice.</li>
        </ul>
      </details>

      <details className="fold">
        <summary>Privacy</summary>
        <p>Your questions stay on this computer. If you ask through an AI agent, its provider sees them too.</p>
      </details>
    </article>
  );
}
