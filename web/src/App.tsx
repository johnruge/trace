import { useEffect, useRef } from "react";
import { AboutPage } from "./AboutPage.tsx";
import { AgentsPage } from "./AgentsPage.tsx";
import { readAddress } from "./address.ts";
import { DocumentPage } from "./DocumentPage.tsx";
import { FindPage } from "./FindPage.tsx";
import { Link, useAddress } from "./navigation.tsx";
import { useTitle } from "./parts.tsx";

export function App() {
  useAddress();
  const page = readAddress(location.pathname, location.search);
  const main = useRef<HTMLElement>(null);

  // Moving to another page doesn't reload, so screen readers must be taken there.
  // The empty search page moves to its own input instead.
  const last = useRef(page.name);
  const emptySearch = page.name === "find" && !page.q;
  useEffect(() => {
    if (last.current !== page.name && !emptySearch) main.current?.focus({ preventScroll: true });
    last.current = page.name;
  }, [page.name, emptySearch]);

  return (
    <>
      <header className="top">
        <Link href="/" className="brand" aria-label="Trace, new search">trace</Link>
        <nav aria-label="Site">
          <Link href="/about" aria-current={page.name === "about" ? "page" : undefined}>About</Link>
          <Link href="/agents" aria-current={page.name === "agents" ? "page" : undefined}>For agents</Link>
          <a href="https://github.com/johnruge">GitHub</a>
        </nav>
      </header>
      <main ref={main} tabIndex={-1} className={page.name}>
        {page.name === "find" && <FindPage q={page.q} />}
        {page.name === "document" && <DocumentPage key={`${page.id} ${page.range?.start} ${page.range?.end}`} page={page} />}
        {page.name === "about" && <AboutPage />}
        {page.name === "agents" && <AgentsPage />}
        {page.name === "missing" && <MissingPage />}
      </main>
      <footer>
        <p>Source: U.S. SEC EDGAR. Not affiliated with the SEC. Not investment advice. Can miss filings; check the original.</p>
      </footer>
    </>
  );
}

function MissingPage() {
  useTitle("Page not found");
  return (
    <>
      <h1>There is no page here</h1>
      <p><Link href="/">New search</Link></p>
    </>
  );
}
