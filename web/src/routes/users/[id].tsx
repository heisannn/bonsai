import { Title } from '@solidjs/meta';
import { useParams, useSearchParams } from '@solidjs/router';
import { Switch, SwitchThumb } from '@ui-sdk/solid/switch';
import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/solid/tabs';
import {
  createMemo,
  createSignal,
  Errored,
  For,
  Loading,
  Show,
} from 'solid-js';
import { getUser, getUserScores } from '../../api/client';
import {
  formatAccuracy,
  formatDate,
  formatDateTime,
  formatPlayTime,
  formatPP,
  formatRank,
  formatScore,
} from '../../api/format';
import type {
  Ruleset,
  RulesetVariant,
  Score,
  ScoreType,
  UserExtended,
} from '../../api/types';
import { LoadError, NotFound } from '../../components/LoadError';
import {
  ModeSelector,
  parseRuleset,
  parseVariant,
} from '../../components/ModeSelector';
import { Pager } from '../../components/Pager';
import { GradeBadge, ModChips, SourceBadge } from '../../components/ScoreBits';

const SCORES_PER_PAGE = 20;

function isUserRef(value: string | undefined): value is string {
  return !!value && /^(@.+|[1-9]\d*)$/.test(value);
}

function ScoreItem(props: { score: Score }) {
  const weight = () => props.score.weight;
  return (
    <li class="score-item">
      <GradeBadge rank={props.score.rank} />
      <div class="score-map">
        <Show
          when={props.score.beatmapset}
          fallback={
            <span class="result-title">Beatmap #{props.score.beatmap_id}</span>
          }
        >
          {(set) => (
            <a class="result-title" href={`/beatmapsets/${set().id}`}>
              {set().artist} – {set().title}
            </a>
          )}
        </Show>
        <span class="muted">
          <Show when={props.score.beatmap}>
            {(beatmap) => <>[{beatmap().version}] · </>}
          </Show>
          {formatDate(props.score.ended_at)}
        </span>
      </div>
      <ModChips mods={props.score.mods} />
      <div class="score-figures num">
        <span>{formatAccuracy(props.score.accuracy, 'ratio')}</span>
        <span class="muted">{formatScore(props.score.max_combo)}x</span>
      </div>
      <div class="score-pp num">
        <strong>{formatPP(props.score.pp)}</strong>
        <Show when={weight()}>
          {(w) => (
            <span class="muted">
              weighted {formatPP(w().pp)} ({Math.round(w().percentage)}%)
            </span>
          )}
        </Show>
      </div>
      <div class="score-actions">
        <Show when={props.score.source}>
          {(source) => <SourceBadge source={source()} />}
        </Show>
        <Show when={props.score.source !== 'bancho'}>
          <a class="button button-ghost" href={`/scores/${props.score.id}`}>
            Details
          </a>
        </Show>
      </div>
    </li>
  );
}

function ScoreList(props: {
  userId: number;
  type: ScoreType;
  mode: Ruleset;
  variant: RulesetVariant;
  page: number;
  includeFails: boolean;
  empty: string;
  onPage: (page: number) => void;
}) {
  const scores = createMemo(() =>
    getUserScores(props.userId, props.type, {
      mode: props.mode,
      variant: props.variant,
      include_fails: props.type === 'recent' ? props.includeFails : undefined,
      limit: SCORES_PER_PAGE,
      offset: (props.page - 1) * SCORES_PER_PAGE,
    }),
  );
  const hasNext = () => scores().length === SCORES_PER_PAGE;
  return (
    <>
      <Show
        when={scores().length > 0}
        fallback={<p class="muted">{props.empty}</p>}
      >
        <ul class="score-list">
          <For each={scores()} keyed={(score) => score.id}>
            {(score) => <ScoreItem score={score()} />}
          </For>
        </ul>
      </Show>
      <Show when={props.page > 1 || hasNext()}>
        <Pager
          page={props.page}
          hasNext={hasNext()}
          onPage={(page) => props.onPage(page)}
        />
      </Show>
    </>
  );
}

function ScoreSection(props: {
  user: UserExtended;
  type: ScoreType;
  mode: Ruleset;
  variant: RulesetVariant;
  empty: string;
}) {
  const [page, setPage] = createSignal(() => {
    void props.mode;
    void props.variant;
    void props.user.id;
    return 1;
  });
  const [includeFails, setIncludeFails] = createSignal(false);
  return (
    <>
      <Show when={props.type === 'recent'}>
        <label class="switch-label">
          Include fails
          <Switch
            class="switch"
            checked={includeFails()}
            onCheckedChange={(checked) => {
              setIncludeFails(checked);
              setPage(1);
            }}
          >
            <SwitchThumb class="switch-thumb" />
          </Switch>
        </label>
      </Show>
      <Errored
        fallback={(error, reset) => (
          <LoadError what="scores" error={error()} reset={reset} />
        )}
      >
        <Loading
          fallback={<p class="muted">Loading scores…</p>}
          on={[props.mode, props.variant, page(), includeFails()]}
        >
          <ScoreList
            userId={props.user.id}
            type={props.type}
            mode={props.mode}
            variant={props.variant}
            page={page()}
            includeFails={includeFails()}
            empty={props.empty}
            onPage={(next) => setPage(Math.max(1, next))}
          />
        </Loading>
      </Errored>
    </>
  );
}

function ImpersonationBanner(props: { user: UserExtended }) {
  return (
    <Show when={props.user.bonsai_impersonation}>
      {(info) => (
        <div class="callout impersonation" role="note">
          <span class="tag tag-accent">Impersonating Bancho</span>
          <span>
            Bancho rank{' '}
            <strong class="num">{formatRank(info().bancho_rank)}</strong>
          </span>
          <a
            href={`https://osu.ppy.sh/users/${info().bancho_user_id}`}
            target="_blank"
            rel="noreferrer"
          >
            Bancho user #{info().bancho_user_id}
          </a>
          <span class="muted">
            Synced {formatDateTime(info().synced_at)}
          </span>
        </div>
      )}
    </Show>
  );
}

function ProfileHeader(props: { user: UserExtended }) {
  return (
    <header class="panel profile-header">
      <img
        class="avatar"
        src={props.user.avatar_url}
        alt=""
        width="96"
        height="96"
      />
      <div class="profile-identity">
        <h1>{props.user.username}</h1>
        <p class="profile-meta">
          <span class="tag">{props.user.country.code}</span>
          <span>{props.user.country.name}</span>
          <span
            class={['tag', { 'tag-accent': props.user.is_online }]}
            title={props.user.is_online ? 'Online now' : 'Offline'}
          >
            {props.user.is_online ? 'Online' : 'Offline'}
          </span>
          <span class="muted">Joined {formatDate(props.user.join_date)}</span>
        </p>
        <ImpersonationBanner user={props.user} />
      </div>
    </header>
  );
}

function StatisticsPanel(props: { user: UserExtended }) {
  const stats = () => props.user.statistics;
  const items = () => [
    { label: 'Global rank', value: formatRank(stats().global_rank) },
    { label: 'Country rank', value: formatRank(stats().country_rank) },
    { label: 'Performance', value: formatPP(stats().pp) },
    { label: 'Accuracy', value: formatAccuracy(stats().hit_accuracy, 'percent') },
    { label: 'Play count', value: formatScore(stats().play_count) },
    { label: 'Play time', value: formatPlayTime(stats().play_time) },
    { label: 'Ranked score', value: formatScore(stats().ranked_score) },
    { label: 'Total score', value: formatScore(stats().total_score) },
    { label: 'Max combo', value: formatScore(stats().maximum_combo) },
    { label: 'Total hits', value: formatScore(stats().total_hits) },
    { label: 'Replays watched', value: formatScore(stats().replays_watched_by_others) },
  ];
  const grades = () => [
    { rank: 'XH', count: stats().grade_counts.ssh },
    { rank: 'X', count: stats().grade_counts.ss },
    { rank: 'SH', count: stats().grade_counts.sh },
    { rank: 'S', count: stats().grade_counts.s },
    { rank: 'A', count: stats().grade_counts.a },
  ];
  return (
    <section class="panel" aria-labelledby="stats-heading">
      <h2 id="stats-heading">Statistics</h2>
      <dl class="stats stats-compact">
        <For each={items()} keyed={(item) => item.label}>
          {(item) => (
            <div class="stat">
              <dt>{item().label}</dt>
              <dd class="num">{item().value}</dd>
            </div>
          )}
        </For>
      </dl>
      <ul class="grade-counts" aria-label="Grades">
        <For each={grades()} keyed={(grade) => grade.rank}>
          {(grade) => (
            <li>
              <GradeBadge rank={grade().rank} />
              <span class="num">{formatScore(grade().count)}</span>
            </li>
          )}
        </For>
      </ul>
    </section>
  );
}

function Profile(props: { id: string; mode: Ruleset; variant: RulesetVariant }) {
  const user = createMemo(() =>
    getUser(props.id, { mode: props.mode, variant: props.variant }),
  );
  const firstsEmpty = () =>
    user().bonsai_impersonation
      ? 'No first places on bonsai yet. Bancho firsts are not synced for impersonated players.'
      : 'No first places yet.';

  return (
    <>
      <Title>{`${user().username} · bonsai`}</Title>
      <ProfileHeader user={user()} />
      <StatisticsPanel user={user()} />
      <section class="panel" aria-label="Scores">
        <Tabs defaultValue="best" class="tabs">
          <TabsList aria-label="Score type" class="tabs-list">
            <TabsTab value="best" class="tabs-tab">
              Best
            </TabsTab>
            <TabsTab value="firsts" class="tabs-tab">
              Firsts
            </TabsTab>
            <TabsTab value="recent" class="tabs-tab">
              Recent
            </TabsTab>
          </TabsList>
          <TabsPanel value="best" class="tabs-panel">
            <ScoreSection
              user={user()}
              type="best"
              mode={props.mode}
              variant={props.variant}
              empty="No ranked scores yet."
            />
          </TabsPanel>
          <TabsPanel value="firsts" class="tabs-panel">
            <ScoreSection
              user={user()}
              type="firsts"
              mode={props.mode}
              variant={props.variant}
              empty={firstsEmpty()}
            />
          </TabsPanel>
          <TabsPanel value="recent" class="tabs-panel">
            <ScoreSection
              user={user()}
              type="recent"
              mode={props.mode}
              variant={props.variant}
              empty="No recent plays."
            />
          </TabsPanel>
        </Tabs>
      </section>
    </>
  );
}

export default function UserPage() {
  const params = useParams<{ id: string }>();
  const [search, setSearch] = useSearchParams<{
    mode: string;
    variant: string;
  }>();
  const mode = createMemo(() => parseRuleset(search.mode));
  const variant = createMemo(() => parseVariant(search.variant, mode()));

  return (
    <div class="profile-page">
      <div class="toolbar">
        <ModeSelector
          ruleset={mode()}
          variant={variant()}
          onChange={(nextMode, nextVariant) =>
            setSearch({ mode: nextMode, variant: nextVariant })
          }
        />
      </div>
      <Show
        when={isUserRef(params.id) && params.id}
        keyed
        fallback={<NotFound what="this player" />}
      >
        {(id) => (
          <Errored
            fallback={(error, reset) => (
              <LoadError what="this player" error={error()} reset={reset} />
            )}
          >
            <Loading
              fallback={<p class="muted">Loading player…</p>}
              on={[mode(), variant()]}
            >
              <Profile id={id} mode={mode()} variant={variant()} />
            </Loading>
          </Errored>
        )}
      </Show>
    </div>
  );
}
