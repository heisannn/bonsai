import { Title } from '@solidjs/meta';
import { useParams } from '@solidjs/router';
import { createMemo, Errored, For, Loading, Show } from 'solid-js';
import {
  getScore,
  type Score,
  type ScoreStatistics,
} from '../../api/client.gen';
import { replayDownloadUrl } from '../../api/http';
import {
  formatAccuracy,
  formatDateTime,
  formatPP,
  formatScore,
} from '../../api/format';
import { LoadError, NotFound, parseId } from '../../components/LoadError';
import { GradeBadge, ModChips, SourceBadge } from '../../components/ScoreBits';

const HIT_LABELS: readonly { key: keyof ScoreStatistics; label: string }[] = [
  { key: 'perfect', label: 'Perfect' },
  { key: 'great', label: 'Great' },
  { key: 'good', label: 'Good' },
  { key: 'ok', label: 'Ok' },
  { key: 'meh', label: 'Meh' },
  { key: 'miss', label: 'Miss' },
];

function HitBreakdown(props: { statistics: ScoreStatistics }) {
  const hits = () =>
    HIT_LABELS.flatMap(({ key, label }) => {
      const count = props.statistics[key];
      return count === undefined ? [] : [{ key, label, count }];
    });
  return (
    <dl class="hit-grid" aria-label="Hit breakdown">
      <For each={hits()} keyed={(hit) => hit.key}>
        {(hit) => (
          <div class={['hit', `hit-${hit().key}`]}>
            <dt>{hit().label}</dt>
            <dd class="num">{formatScore(hit().count)}</dd>
          </div>
        )}
      </For>
    </dl>
  );
}

function ScoreCard(props: { score: Score }) {
  const title = () => {
    const set = props.score.beatmapset;
    return set ? `${set.artist} – ${set.title}` : `Beatmap #${props.score.beatmap_id}`;
  };
  return (
    <>
      <Title>{`${props.score.user?.username ?? 'Score'} on ${title()} · bonsai`}</Title>
      <article class="panel score-card">
        <header class="score-head">
          <GradeBadge rank={props.score.rank} />
          <div class="score-title">
            <Show
              when={props.score.beatmapset}
              fallback={<h1>{title()}</h1>}
            >
              {(set) => (
                <h1>
                  <a href={`/beatmapsets/${set().id}`}>{title()}</a>
                </h1>
              )}
            </Show>
            <Show when={props.score.beatmap}>
              {(beatmap) => <p class="muted">[{beatmap().version}]</p>}
            </Show>
          </div>
        </header>
        <div class="score-byline">
          <Show when={props.score.user}>
            {(user) => (
              <a class="player" href={`/users/${user().id}`}>
                <img
                  class="avatar"
                  src={user().avatar_url}
                  alt=""
                  width="32"
                  height="32"
                />
                <span class="player-name">{user().username}</span>
              </a>
            )}
          </Show>
          <ModChips mods={props.score.mods} />
          <Show when={props.score.source}>
            {(source) => <SourceBadge source={source()} />}
          </Show>
          <Show when={!props.score.passed}>
            <span class="tag">Failed</span>
          </Show>
          <span class="muted">
            Played {formatDateTime(props.score.ended_at)}
          </span>
        </div>

        <dl class="stats">
          <div class="stat">
            <dt>Total score</dt>
            <dd class="num">{formatScore(props.score.total_score)}</dd>
          </div>
          <div class="stat">
            <dt>Performance</dt>
            <dd class="num">{formatPP(props.score.pp)}</dd>
          </div>
          <div class="stat">
            <dt>Accuracy</dt>
            <dd class="num">{formatAccuracy(props.score.accuracy, 'ratio')}</dd>
          </div>
          <div class="stat">
            <dt>Max combo</dt>
            <dd class="num">
              {formatScore(props.score.max_combo)}x
              <Show when={props.score.is_perfect_combo}>
                <span class="tag tag-accent">Perfect combo</span>
              </Show>
            </dd>
          </div>
        </dl>

        <h2 class="section-title">Hits</h2>
        <HitBreakdown statistics={props.score.statistics} />

        <Show when={props.score.has_replay}>
          <div class="cta">
            <a
              class="button button-primary"
              href={replayDownloadUrl(props.score.id)}
              download
            >
              Download replay (.osr)
            </a>
          </div>
        </Show>
      </article>
    </>
  );
}

function ScoreView(props: { id: number }) {
  const score = createMemo(() => getScore(props.id));
  return <ScoreCard score={score()} />;
}

export default function ScorePage() {
  const params = useParams<{ id: string }>();
  const id = createMemo(() => parseId(params.id));
  return (
    <div class="score-page">
      <Show when={id()} keyed fallback={<NotFound what="this score" />}>
        {(scoreId) => (
          <Errored
            fallback={(error, reset) => (
              <LoadError what="this score" error={error()} reset={reset} />
            )}
          >
            <Loading fallback={<p class="muted">Loading score…</p>}>
              <ScoreView id={scoreId} />
            </Loading>
          </Errored>
        )}
      </Show>
    </div>
  );
}
