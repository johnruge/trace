import type { Page } from "../src/address.ts";
import { Original } from "../src/DocumentPage.tsx";
import { formatDate, secLink } from "../src/format.ts";
import { Link, SecLink } from "../src/navigation.tsx";
import { useTitle } from "../src/parts.tsx";
import { demoAddress, saved } from "./saved.ts";

// A saved filing, opened at the passage. The same page in the app can also show it as text.
export function FilingPage({ page }: { page: Extract<Page, { name: "document" }> }) {
  const { id, range, q } = page;
  const doc = saved.documents[String(id)];
  const title = doc ? `${doc.company} · ${doc.form} · filed ${formatDate(doc.filed)}` : "That filing isn't saved in this demo";
  const source = secLink(doc?.sourceUrl);
  useTitle(title);

  return (
    <>
      <p><Link href={q ? demoAddress(q) : "/demo"}>← Results</Link></p>
      <h1>{title}</h1>
      {source && <p><SecLink href={source}>Original on sec.gov</SecLink></p>}
      {doc && range && <Original address={`/filings/${id}-${range.start}-${range.end}.html#passage`} title={title} />}
    </>
  );
}
