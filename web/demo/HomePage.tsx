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

      <h2>There is no AI in it</h2>
      <p>
        Trace is a database search. It has no language model, and nothing in it thinks or writes. It follows fixed
        rules, so the same question about the same filings always gets the same answer.
      </p>
      <div className="notes">
        <section>
          <h3>1. It reads your question</h3>
          <p>Rules pick out the company, the topic and the dates. “Apple dividend 2026” is all it needs.</p>
        </section>
        <section>
          <h3>2. It looks that up</h3>
          <p>It searches the filings saved on your computer, and downloads missing ones from the SEC.</p>
        </section>
        <section>
          <h3>3. It shows you the place</h3>
          <p>You get the number, or the company's own words, with a link to the filing so you can check it.</p>
        </section>
      </div>

      <div className="can">
        <section>
          <h2>What it can do</h2>
          <ul>
            <li>Find reported results: revenue, income, earnings per share and more, with the year before.</li>
            <li>Find official news: new leaders, directors, dividends, buybacks, debt, guidance and shareholder votes.</li>
            <li>Open the filing around any passage, so your agent can read on.</li>
          </ul>
        </section>
        <section>
          <h2>What it can't do</h2>
          <ul>
            <li>Explain, summarize or compare companies. That part is for you or your agent.</li>
            <li>Give share prices, forecasts or advice.</li>
            <li>Catch everything. Nothing found doesn't mean nothing happened, and it is weakest on acquisitions and lawsuits.</li>
          </ul>
        </section>
      </div>
    </article>
  );
}
