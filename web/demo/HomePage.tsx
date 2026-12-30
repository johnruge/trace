import { formatDate, secLink } from "../src/format.ts";
import { Link, SecLink } from "../src/navigation.tsx";
import { useTitle } from "../src/parts.tsx";
import { demoAddress, saved } from "./saved.ts";

const example = "apple ceo change in april 2026";

export function HomePage() {
  useTitle("");
  const found = saved.answers[example]?.reply.results?.[0];
  const source = secLink(found?.sourceUrl);

  return (
    <article className="home">
      <div className="hero">
        <h1>Give your agent the official record</h1>
        <p>
          Trace searches what US-listed companies told the SEC, and returns the exact number or passage with a link
          to the filing. It is free, open source, and runs on your own computer.
        </p>
        <p className="actions">
          <Link href="/demo" className="main-action">Try the demo</Link>
          <Link href="/setup">Set it up</Link>
        </p>
      </div>

      {found && (
        <figure className="chat">
          <dl>
            <div><dt>You</dt><dd>When did Apple announce its new CEO?</dd></div>
            <div><dt>Your agent</dt><dd><code>search_filings("{example}")</code></dd></div>
            <div>
              <dt>Trace</dt>
              <dd>
                <p className="small">{found.form}, {found.section?.replace(/^8-K /, "")}, filed {formatDate(found.filed!)}</p>
                <blockquote>{found.text}</blockquote>
                {source && <SecLink href={source}>sec.gov</SecLink>}
              </dd>
            </div>
            <div><dt>Your agent</dt><dd>On April 20, 2026. Apple's 8-K filing says John Ternus becomes CEO on September 1, and Tim Cook moves to Executive Chair.</dd></div>
          </dl>
          <figcaption className="small">The conversation is an example. The filing and its words are real. <Link href={demoAddress(example)}>See the full answer</Link></figcaption>
        </figure>
      )}

      <div className="notes">
        <section>
          <h2>Something to check against</h2>
          <p>Agents can misremember numbers. Trace gives them the filing itself, so you can check what they say.</p>
        </section>
        <section>
          <h2>Rules, not AI</h2>
          <p>The same question about the same filings gets the same answer. It quotes, and never writes its own.</p>
        </section>
        <section>
          <h2>On your computer</h2>
          <p>Saved filings answer in well under a second, and Trace sends your questions nowhere.</p>
        </section>
      </div>

      <h2>What to use it for</h2>
      <ul>
        <li>Results: revenue, income, earnings per share and other reported figures, with the year before.</li>
        <li>Official news: leaders, directors, dividends, buybacks, new debt, guidance and shareholder votes.</li>
        <li>Reading on: your agent can open the filing around any passage it finds.</li>
      </ul>
      <h2>What it won't do</h2>
      <p>
        It has no share prices, forecasts or advice, and it covers one company at a time. It can miss things, so
        nothing found doesn't mean nothing happened. Acquisitions and lawsuits are weak spots: treat those results as places to start reading.
      </p>
    </article>
  );
}
