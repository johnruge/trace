import { Link } from "../src/navigation.tsx";
import { CopyText, useTitle } from "../src/parts.tsx";
import { newIssue, repo } from "./saved.ts";

const docker = "https://docs.docker.com/get-started/get-docker/";
const secRules = "https://www.sec.gov/search-filings/edgar-search-assistance/accessing-edgar-data";

export function SetupPage() {
  useTitle("Set it up");
  return (
    <article className="prose">
      <h1>Run it on your computer</h1>
      <p className="lede">You run your own copy, and your agent connects to it. It takes a few commands.</p>

      <h2>Why can't I just use it here?</h2>
      <p>
        The SEC lets each user make <a href={secRules}>10 requests a second</a>, however many machines they use, and
        can block those who go over. If everyone searched through this site, they would all share that one allowance,
        and a few busy agents could use it up. With your own copy:
      </p>
      <ul>
        <li><b>You get your own allowance</b> from the SEC, and share it with nobody.</li>
        <li><b>Your agent gets fast answers.</b> Filings are saved on your disk, so asking again doesn't wait for the SEC.</li>
        <li><b>It stays private.</b> Trace sends your questions nowhere, and the SEC sees only which filings you download. If you ask through an AI agent, its provider still sees them.</li>
        <li><b>It costs nothing,</b> and doesn't depend on this site staying up.</li>
      </ul>

      <h2>What you need</h2>
      <ul>
        <li><a href={docker}>Docker</a> with Compose, and <a href="https://git-scm.com">Git</a>.</li>
        <li>A Mac or Linux. On Windows, WSL should work, but nobody has tried it yet.</li>
        <li>An email address. The SEC asks automated tools to say who is using them. It is sent only to the SEC.</li>
      </ul>

      <h2>Set it up</h2>
      <ol className="steps">
        <li>
          <h3>Get the code</h3>
          <CopyText label="command to get the code" text={`git clone ${repo}.git && cd trace`} />
        </li>
        <li>
          <h3>Say who you are</h3>
          <CopyText label="set-up command" text="make setup" />
          <p>It asks for your name and email, and makes random passwords for the database.</p>
        </li>
        <li>
          <h3>Start it</h3>
          <CopyText label="start command" text="docker compose up --build" />
          <p>
            Then open the address that make setup printed. Trace first downloads the newest filings of the 25 largest companies, which takes
            some minutes. You can ask straight away, about any US-listed company.
          </p>
        </li>
        <li>
          <h3>Connect your agent</h3>
          <p>
            In your copy, open <b>For agents</b> at the top. It has a command to paste for Claude Code, and an address
            for other apps on this computer that support MCP over HTTP.
          </p>
          <p>Then ask it something, such as “Use Trace to check Apple's revenue last quarter.”</p>
        </li>
      </ol>

      <h2>Good to know</h2>
      <details className="fold">
        <summary>Agents that run in the cloud</summary>
        <p>An agent on a website, such as ChatGPT in the browser, can't reach an address on your computer. Use one that runs on it.</p>
      </details>
      <details className="fold">
        <summary>Agents without MCP</summary>
        <p>Anything on this computer that can open a web address works. “Without MCP” on your copy's For agents page shows how.</p>
      </details>
      <details className="fold">
        <summary>Limits</summary>
        <p>
          Your copy answers up to 120 searches a minute. It stays under 5 requests a second to the SEC, and stops at
          5,000 requests or 2 GB a day, which you can change in <code>.env</code>. A company that isn't saved yet can take a minute the first time.
        </p>
      </details>
      <details className="fold">
        <summary>Stopping, starting and updating</summary>
        <p>Ctrl+C stops it, and your filings are kept. The start command starts it again. For a newer version, run this first:</p>
        <CopyText label="update command" text="git pull --ff-only" />
      </details>
      <details className="fold">
        <summary>Trying it without the SEC</summary>
        <p>This starts a copy with one invented company. Ask it about DEMO.</p>
        <CopyText label="demo command" text="docker compose -f compose.yaml -f compose.demo.yaml up --build" />
      </details>

      <h2>If something goes wrong</h2>
      <p>
        A wrong or missing answer is the most useful thing to report. <a href={newIssue}>Open an issue</a> with
        the question you asked and what you expected. Issues are public, so leave out your email and your <code>.env</code> file.
      </p>
      <p>Not set up yet? <Link href="/demo">Try the demo</Link> first.</p>
    </article>
  );
}
