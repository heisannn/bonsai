import { Title } from '@solidjs/meta';
import { createMemo, createSignal, Errored, Loading, onSettled } from 'solid-js';
import { getServerStatus } from '../api/client.gen';
import { formatScore } from '../api/format';

function ServerStats() {
  const status = createMemo(() => getServerStatus());
  return (
    <dl class="stats">
      <div class="stat">
        <dt>
          <a href="/online">Online now</a>
        </dt>
        <dd class="num">{formatScore(status().online_users)}</dd>
      </div>
      <div class="stat">
        <dt>
          <a href="/online?tab=matches">Active matches</a>
        </dt>
        <dd class="num">{formatScore(status().active_matches)}</dd>
      </div>
      <div class="stat">
        <dt>Registered players</dt>
        <dd class="num">{formatScore(status().registered_users)}</dd>
      </div>
      <div class="stat">
        <dt>Scores submitted</dt>
        <dd class="num">{formatScore(status().total_scores)}</dd>
      </div>
    </dl>
  );
}

export default function Home() {
  const [domain, setDomain] = createSignal('<bonsai domain>');
  onSettled(() => {
    setDomain(location.hostname.replace(/^www\./, ''));
  });

  return (
    <div class="home">
      <Title>bonsai</Title>
      <section class="hero">
        <h1>A quiet place to play osu!</h1>
        <p class="lead">
          bonsai is a private server for osu! stable — with leaderboards,
          performance points, replays and Relax / Autopilot rankings.
        </p>
        <div class="cta">
          <a class="button button-primary" href="/register">
            Create an account
          </a>
          <a class="button" href="/rankings">
            View rankings
          </a>
        </div>
      </section>

      <section class="panel" aria-labelledby="status-heading">
        <h2 id="status-heading">Server status</h2>
        <Errored
          fallback={<p class="muted">Server status is unavailable right now.</p>}
        >
          <Loading fallback={<p class="muted">Loading status…</p>}>
            <ServerStats />
          </Loading>
        </Errored>
      </section>

      <section class="panel guide" aria-labelledby="guide-heading">
        <h2 id="guide-heading">How to connect</h2>
        <ol class="steps">
          <li>
            <h3>Create an account</h3>
            <p>
              <a href="/register">Register</a> here, or from the in-game
              registration screen.
            </p>
          </li>
          <li>
            <h3>Launch osu! with the dev server flag</h3>
            <p>
              Start osu! stable with <code>-devserver</code> so it talks to
              bonsai instead of the official servers:
            </p>
            <pre class="code">
              <code>osu!.exe -devserver {domain()}</code>
            </pre>
          </li>
          <li>
            <h3>Log in and play</h3>
            <p>
              Sign in with your bonsai username and password. Your scores,
              pp and ranks show up here.
            </p>
          </li>
        </ol>
        <div class="callout">
          <h3>Impersonation mode</h3>
          <p>
            Log in as <code>bancho_&lt;name&gt;</code> to play as your official
            osu! account. bonsai syncs that player's top 100 scores from
            Bancho and merges them with what you play here, then recalculates
            pp, accuracy and global rank.
          </p>
        </div>
      </section>
    </div>
  );
}
