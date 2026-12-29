import { documentAddress, findAddress } from "./address.ts";
import type { Figure, Place, Reply, Result } from "./api.ts";
import { describe, formatDate, formatFigure, secLink } from "./format.ts";
import { Link, SecLink } from "./navigation.tsx";
import { Quote } from "./parts.tsx";
import { extraNote, searchedSummary, statusLine } from "./reading.ts";
import type { Search } from "./useFind.ts";

export function Results({ q, search, searchAgain }: { q: string; search: Search; searchAgain: () => void }) {
  const { state, reply, problem } = search;
  const busy = state === "searching" || state === "waiting";

  let status = "Searching saved filings…";
  if (problem) status = problem;
  else if (state === "slow") status = "Still getting filings. The download continues without this page.";
  else if (reply) status = statusLine(reply);

  return (
    <section className="results" aria-label="Results" aria-busy={busy}>
      {reply?.demo && <p className="notice">Demo: these companies and filings are invented.</p>}
      <p role="status" className={problem ? "problem" : busy ? "working" : undefined}>{status}</p>
      {(problem || state === "slow" || reply?.status === "unavailable") && !busy && (
        <p>
          <a href={findAddress(q)} onClick={(e) => { e.preventDefault(); searchAgain(); }}>Try again</a>
        </p>
      )}
      {/* The key closes quotes that were opened for the last question. */}
      {reply && <Found key={q} q={q} reply={reply} />}
    </section>
  );
}

function Found({ q, reply }: { q: string; reply: Reply }) {
  const results = reply.results ?? [];
  const suggestions = reply.suggestions ?? [];
  const failed = reply.searched.failed ?? [];
  const missing = reply.missing ?? [];
  const note = extraNote(reply);
  const summary = searchedSummary(reply);
  const company = reply.understood.company;

  return (
    <>
      {note && <p className="small">{note}</p>}
      {missing.length > 0 && (
        <div className="small">
          <p>Not found:</p>
          <ul>{missing.map((m) => <li key={m.figure}>{m.label}: {m.why}</li>)}</ul>
        </div>
      )}
      {results.length > 0 && (
        <ol>
          {results.map((result, i) => (
            // More results can arrive above one whose quote is open.
            <li key={result.documentId ? `${result.documentId} ${result.startByte}` : `${result.kind} ${i}`}>
              {result.kind === "figure" && result.figure
                ? <FigureResult q={q} figure={result.figure} announcement={result.announcement} />
                : <FilingResult q={q} result={result} />}
            </li>
          ))}
        </ol>
      )}
      {suggestions.length > 0 && (
        <ul className="suggestions" aria-label="Suggestions">
          {suggestions.map((s) => <li key={s.q}><Link href={findAddress(s.q)}>{s.label}</Link></li>)}
        </ul>
      )}
      {failed.length > 0 && (
        <div className="small">
          <p>{failed.length === 1 ? "1 filing" : `${failed.length} filings`} couldn't be read:</p>
          <ul>
            {failed.map((f, i) => {
              const link = secLink(f.sourceUrl);
              const name = `${f.form} filed ${formatDate(f.filed)}`;
              return <li key={i}>{link ? <SecLink href={link}>{name}</SecLink> : name}{f.reason && `: ${f.reason}`}</li>;
            })}
          </ul>
        </div>
      )}
      {summary && <p className="small">{summary}</p>}
      {results.length === 0 && company && reply.status !== "refused" && (
        <p className="small">
          <SecLink href={`https://www.sec.gov/cgi-bin/browse-edgar?action=getcompany&CIK=${Number(company.cik)}`}>
            {`All filings by ${company.name} on sec.gov`}
          </SecLink>
        </p>
      )}
    </>
  );
}

// A passage, or a whole filing if there is no text to quote.
function FilingResult({ q, result }: { q: string; result: Result }) {
  const form = result.form ?? "Filing";
  const filed = result.filed ? `filed ${formatDate(result.filed)}` : "";
  const start = result.startByte ?? 0;
  const range = result.endByte && result.endByte > start ? { start, end: result.endByte } : null;
  const source = secLink(result.sourceUrl);
  const open = range ? "Open at this passage" : "Open the filing";

  const about = result.reportDate && result.reportDate !== result.filed
    ? `${form.startsWith("8-K") ? "Event" : "Period ended"} ${formatDate(result.reportDate)}`
    : "";
  const exhibit = result.documentType?.startsWith("EX-") && `Exhibit ${result.documentType.slice(3)}`;
  const why = result.kind === "passage" && result.why ? `Matched: ${result.why}` : result.why;
  const details = [exhibit, result.section, about, why].filter((detail): detail is string => !!detail);

  return (
    <article className="filing">
      <div>
        <h2>{form} · {describe(form, result.items ?? [], result.amended)}</h2>
        {filed && <p>{filed.charAt(0).toUpperCase() + filed.slice(1)}</p>}
        {result.outsidePeriod && <p className="small">Outside the time you asked about.</p>}
        {details.map((detail) => <p key={detail} className="small">{detail}</p>)}
      </div>
      <div>
        {result.text && <Quote text={result.text} whole={result.whole} />}
        {result.fromTable && <p className="small">From a table, so columns may be misleading. Check the original.</p>}
        <p className="links">
          {result.documentId && (
            <Link href={documentAddress(result.documentId, range, q)} aria-label={`${open}: ${form} ${filed}`}>{open}</Link>
          )}
          {source && <SecLink href={source}>sec.gov</SecLink>}
        </p>
      </div>
    </article>
  );
}

function FigureResult({ q, figure, announcement }: { q: string; figure: Figure; announcement?: Place }) {
  const { big, exact } = formatFigure(figure.value, figure.unit);
  const { start, end, fiscal, calendar } = figure.period;
  const { before } = figure;
  const quarter = [fiscal && `Company's year: ${fiscal}`, calendar && `Calendar: ${calendar}`].filter(Boolean).join(" · ");

  return (
    <article className="figure">
      <div>
        <h2>{figure.label}</h2>
        <p className="value" title={exact}>{big}</p>
        {big !== exact && <p className="small">Exactly {exact}</p>}
      </div>
      <div>
        {before && (
          <p>{before.change ? `${before.change} from ` : "A year earlier: "}{formatFigure(before.value, figure.unit).big}{before.change && " a year earlier"}</p>
        )}
        <p>{start ? `${formatDate(start)} to ${formatDate(end)}` : `On ${formatDate(end)}`}</p>
        {quarter && <p className="small">{quarter}</p>}
        {figure.basis === "calculated" && <p className="small">Calculated by Trace{figure.formula && `: ${figure.formula}`}</p>}
        {figure.basis === "announced" && <p className="small">Read from the results announcement. It isn't in the data from a 10-Q or 10-K.</p>}
        {figure.revised && (
          <p className="small">
            Revised.{figure.originalValue && ` First reported as ${formatFigure(figure.originalValue, figure.unit).big}.`}
          </p>
        )}
      </div>
      <p className="links">
        {(figure.sources ?? []).map((s, i) => {
          const link = secLink(s.sourceUrl);
          return link && <SecLink key={i} href={link}>{`${s.form} filed ${formatDate(s.filed)} on sec.gov`}</SecLink>;
        })}
        {announcement && (
          <Link href={documentAddress(announcement.documentId, { start: announcement.startByte, end: announcement.endByte }, q)} aria-label={`See ${figure.label} in the results announcement`}>
            See it in the results announcement
          </Link>
        )}
      </p>
    </article>
  );
}
