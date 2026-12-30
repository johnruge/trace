import { useState } from "react";
import { Link } from "../src/navigation.tsx";
import { useTitle } from "../src/parts.tsx";
import { Results } from "../src/Results.tsx";
import { demoAddress, questions, saved, savedOn } from "./saved.ts";

export function DemoPage({ q }: { q: string }) {
  const [forAgent, setForAgent] = useState(false);
  const asked = q || questions[0]!.q;
  const answer = saved.answers[asked];
  useTitle("Demo");

  return (
    <>
      <div className="intro">
        <h1>Pick a question</h1>
        <p>These are real answers from real filings, saved on {savedOn}. Your own copy takes any question, and looks for new filings.</p>
      </div>
      <ul className="picks" aria-label="Questions">
        {questions.map((one) => (
          <li key={one.q}>
            <Link keepScroll href={demoAddress(one.q)} aria-current={one.q === asked ? "true" : undefined}>{one.q}</Link>
          </li>
        ))}
      </ul>
      {!answer ? (
        <section className="results">
          <p role="status">The answer to “{asked}” isn't saved in this demo.</p>
          <p><Link href="/setup">Run your own copy</Link> to ask anything, or pick a question above.</p>
        </section>
      ) : (
        <>
          <p className="shows">{questions.find((one) => one.q === asked)?.shows}</p>
          <div className="views" role="group" aria-label="Show">
            <button type="button" aria-pressed={!forAgent} onClick={() => setForAgent(false)}>What you see</button>
            <button type="button" aria-pressed={forAgent} onClick={() => setForAgent(true)}>What your agent gets</button>
          </div>
          {forAgent ? (
            <section aria-label="What your agent gets">
              <p className="small">The agent calls the tool <b>search_filings</b> with the same question. Trace replies with this:</p>
              <pre className="reply" tabIndex={0}>{JSON.stringify(answer.agent, null, 2)}</pre>
            </section>
          ) : (
            <Results q={asked} search={{ state: "done", reply: answer.reply }} searchAgain={() => {}} />
          )}
        </>
      )}
    </>
  );
}
