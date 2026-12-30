// The public demo site: Trace's own results and styles, with saved answers instead
// of a server. The app that people run themselves is in ../src.
import { StrictMode, useEffect, useRef } from "react";
import { createRoot } from "react-dom/client";
import { readAddress } from "../src/address.ts";
import { Link, useAddress } from "../src/navigation.tsx";
import { useTitle } from "../src/parts.tsx";
import "../src/styles.css";
import "./demo.css";
import { DemoPage } from "./DemoPage.tsx";
import { FilingPage } from "./FilingPage.tsx";
import { HomePage } from "./HomePage.tsx";
import { repo } from "./saved.ts";
import { SetupPage } from "./SetupPage.tsx";

function Site() {
  useAddress();
  const path = location.pathname.replace(/\/+$/, "") || "/";
  const page = readAddress(path, location.search);
  const q = new URLSearchParams(location.search).get("q")?.trim() ?? "";
  // Links inside results lead to /?q=, as they do in the app.
  const demo = path === "/demo" || (path === "/" && q !== "");

  // Moving to another page doesn't reload, so screen readers must be taken there.
  const main = useRef<HTMLElement>(null);
  const place = demo ? "/demo" : path;
  const last = useRef(place);
  useEffect(() => {
    if (last.current !== place) main.current?.focus({ preventScroll: true });
    last.current = place;
  }, [place]);

  return (
    <>
      <header className="top">
        <Link href="/" className="brand" aria-label="Trace, home">trace</Link>
        <nav aria-label="Site">
          <Link href="/demo" aria-current={demo ? "page" : undefined}>Demo</Link>
          <Link href="/setup" aria-current={path === "/setup" ? "page" : undefined}>Set it up</Link>
          <a href={repo}>GitHub</a>
        </nav>
      </header>
      <main ref={main} tabIndex={-1}>
        {demo ? <DemoPage q={q} />
          : path === "/" ? <HomePage />
          : path === "/setup" ? <SetupPage />
          : page.name === "document" ? <FilingPage key={`${page.id} ${page.range?.start}`} page={page} />
          : <MissingPage />}
      </main>
      <footer>
        <p>Source: U.S. SEC EDGAR. Not affiliated with the SEC or the companies shown. Not investment advice.</p>
      </footer>
    </>
  );
}

function MissingPage() {
  useTitle("Page not found");
  return <><h1>There is no page here</h1><p><Link href="/">Go to the start</Link></p></>;
}

createRoot(document.getElementById("root")!).render(<StrictMode><Site /></StrictMode>);
