import { CopyText, useTitle } from "../src/parts.tsx";
import { newIssue, repo } from "./saved.ts";

const docker = "https://docs.docker.com/get-started/get-docker/";
const secRules = "https://www.sec.gov/search-filings/edgar-search-assistance/accessing-edgar-data";

export function SetupPage() {
  useTitle("Set it up");
  return (
    <article className="prose setup">
      <h1>Run it on your computer</h1>
      <p className="lede">You need a Mac or Linux with <a href={docker}>Docker</a> and <a href="https://git-scm.com">Git</a>. Windows with WSL may work, but nobody has tried it.</p>

      <ol className="steps">
        <li>
          <h2>Get it</h2>
          <CopyText label="command to get the code" text={`git clone ${repo}.git && cd trace`} />
        </li>
        <li>
          <h2>Add your name and email</h2>
          <CopyText label="set-up command" text="make setup" />
          <p>The SEC asks who is downloading. Only the SEC gets them.</p>
        </li>
        <li>
          <h2>Start it</h2>
          <CopyText label="start command" text="docker compose up --build" />
          <p>The first start takes a few minutes. Then open the address that step 2 printed.</p>
        </li>
      </ol>

      <h2>Use it your way</h2>
      <dl className="ways">
        <div><dt>In your browser</dt><dd>Type a question on the page you just opened.</dd></div>
        <div><dt>With Claude Code</dt><dd>Click <b>For agents</b> at the top of that page, and paste the command it shows.</dd></div>
        <div><dt>With another agent</dt><dd>Give it the MCP address from the same page. The agent must run on your computer, not on a website.</dd></div>
        <div><dt>From a script</dt><dd>Open <b>Without MCP</b> on that page for a web address to call.</dd></div>
      </dl>

      <h2>Why can't I use it on this site?</h2>
      <dl className="ways">
        <div><dt>SEC limit</dt><dd>Each user gets <a href={secRules}>10 requests a second</a>. On one shared site, a few busy agents would use that up for everyone.</dd></div>
        <div><dt>Speed</dt><dd>Filings are saved on your disk, so your agent gets answers from them in under a second.</dd></div>
        <div><dt>Privacy</dt><dd>Trace sends your questions nowhere. Your AI agent's provider still sees what you ask it.</dd></div>
      </dl>

      <h2>Later</h2>
      <dl className="ways">
        <div><dt>Stop</dt><dd>Press Ctrl+C. Your filings are kept.</dd></div>
        <div><dt>Start again</dt><dd>Run step 3 again.</dd></div>
        <div><dt>Update</dt><dd>Run <code>git pull</code>, then step 3.</dd></div>
      </dl>

      <h2>Something wrong, or an idea?</h2>
      <p>
        <a href={newIssue}>Open an issue</a>. Wrong answers, set-up trouble and ways to make it nicer to use all help.
        Issues are public, so leave out your email.
      </p>
    </article>
  );
}
