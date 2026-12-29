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

// What Trace is in three notes, then the details behind them, folded.
export function AboutPage() {
  useTitle("About");

  return (
    <article className="prose">
      <h1>About Trace</h1>
      <p className="lede">Ask what a US-listed company reported or announced, and see the place in its SEC filings that says so.</p>

      <div className="notes">
        <section>
          <h2>From the source</h2>
          <p>Every number and quote links to the filing it came from, so you can check it.</p>
        </section>
        <section>
          <h2>Rules, not AI</h2>
          <p>It finds what companies wrote. It never writes an answer of its own.</p>
        </section>
        <section>
          <h2>Free, no login</h2>
          <p>Nothing to sign up for, and your questions aren't stored on the server.</p>
        </section>
      </div>

      <details className="fold">
        <summary>What to ask</summary>
        <p>Name one company, what you want to know, and a time if it matters. It is best at results, and at official news: leaders, directors, dividends, buybacks, debt, guidance and votes.</p>
        <ul>{examples.map((q) => <li key={q}><Link href={findAddress(q)}>{q}</Link></li>)}</ul>
        <p>Other topics, such as lawsuits or acquisitions, give places to start reading.</p>
      </details>

      <details className="fold">
        <summary>What it can't do</summary>
        <ul>
          <li>It can miss things. Nothing found doesn't mean nothing happened.</li>
          <li>It reads only 8-K, 10-Q and 10-K filings, not proxy statements or foreign companies' reports.</li>
          <li>It has no share prices, forecasts or advice.</li>
          <li>It shows changes a company reported, not who holds a job today.</li>
        </ul>
      </details>

      <details className="fold">
        <summary>Limits and privacy</summary>
        <ul>
          <li>Each internet address can make 30 searches a minute and start 150 new downloads an hour, within a fair share of each day's total.</li>
          <li>The biggest companies are saved ahead of time. Others are downloaded when first asked about, which can take a minute.</li>
          <li>Your question appears in the address bar and your browser's history, so keep private things out of it. Your last 8 stay in this browser until you clear them.</li>
        </ul>
      </details>
    </article>
  );
}
