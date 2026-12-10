import { Title } from '@solidjs/meta';
import { useParams, useSearchParams } from '@solidjs/router';
import { Button } from '@ui-sdk/solid/button';
import { Switch, SwitchThumb } from '@ui-sdk/solid/switch';
import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/solid/tabs';
import {
  createMemo,
  createSignal,
  Errored,
  For,
  Loading,
  Show,
  useContext,
} from 'solid-js';
import {
  addFriend,
  getUserByMode,
  getUserFavouriteBeatmapsets,
  getUserScores,
  listFriends,
  removeFriend,
  type Ruleset,
  type RulesetVariant,
  type Score,
  type ScoreType,
  type UserExtended,
  type UserRelation,
} from '../../api/client.gen';
import {
  beatmapStatusLabel,
  formatAccuracy,
  formatDate,
  formatDateTime,
  formatPlayTime,
  formatPP,
  formatRank,
  formatScore,
} from '../../api/format';
import { AuthContext } from '../../auth';
import { LoadError, NotFound } from '../../components/LoadError';
import {
  ModeSelector,
  parseRuleset,
  parseVariant,
} from '../../components/ModeSelector';
import { actionErrorMessage, type Notice, NoticeLine } from '../../components/Notice';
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
    getUserScores(String(props.userId), props.type, {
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

const FAVOURITES_PER_PAGE = 20;

function FavouriteList(props: {
  userId: number;
  page: number;
  onPage: (page: number) => void;
}) {
  const sets = createMemo(() =>
    getUserFavouriteBeatmapsets(String(props.userId), {
      limit: FAVOURITES_PER_PAGE,
      offset: (props.page - 1) * FAVOURITES_PER_PAGE,
    }),
  );
  const hasNext = () => sets().length === FAVOURITES_PER_PAGE;
  return (
    <>
      <Show
        when={sets().length > 0}
        fallback={<p class="muted">No favourite beatmaps yet.</p>}
      >
        <ul class="result-list">
          <For each={sets()} keyed={(set) => set.id}>
            {(set) => (
              <li>
                <a class="result result-set" href={`/beatmapsets/${set().id}`}>
                  <img
                    class="cover"
                    src={set().covers.list}
                    alt=""
                    width="80"
                    height="56"
                    loading="lazy"
                  />
                  <span class="result-body">
                    <span class="result-title">
                      {set().artist} – {set().title}
                    </span>
                    <span class="muted">mapped by {set().creator}</span>
                  </span>
                  <span class="muted num">
                    ♥ {formatScore(set().favourite_count)}
                  </span>
                  <span class="tag">{beatmapStatusLabel(set().status)}</span>
                </a>
              </li>
            )}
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

function FavouriteSection(props: { user: UserExtended }) {
  const [page, setPage] = createSignal(1);
  return (
    <Errored
      fallback={(error, reset) => (
        <LoadError what="favourite beatmaps" error={error()} reset={reset} />
      )}
    >
      <Loading
        fallback={<p class="muted">Loading favourites…</p>}
        on={page()}
      >
        <FavouriteList
          userId={props.user.id}
          page={page()}
          onPage={(next) => setPage(Math.max(1, next))}
        />
      </Loading>
    </Errored>
  );
}

function FriendList() {
  const [relations, setRelations] = createSignal(() => listFriends());
  const [notice, setNotice] = createSignal<Notice>(null);

  const remove = async (relation: UserRelation) => {
    setNotice(null);
    try {
      await removeFriend(relation.target_id);
      setRelations((list) =>
        list.filter((item) => item.target_id !== relation.target_id),
      );
      setNotice({
        kind: 'status',
        text: `Removed ${relation.target.username} from your friends.`,
      });
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not remove ${relation.target.username}: ${actionErrorMessage(error)}`,
      });
    }
  };

  return (
    <>
      <NoticeLine notice={notice()} />
      <Show
        when={relations().length > 0}
        fallback={<p class="muted">You have not added any friends yet.</p>}
      >
        <ul class="result-list" aria-label="Friends">
          <For each={relations()} keyed={(relation) => relation.target_id}>
            {(relation) => (
              <li class="friend-row">
                <a class="player" href={`/users/${relation().target.id}`}>
                  <img
                    class="avatar"
                    src={relation().target.avatar_url}
                    alt=""
                    width="36"
                    height="36"
                    loading="lazy"
                  />
                  <span class="player-name">{relation().target.username}</span>
                </a>
                <span class="tag">{relation().target.country_code}</span>
                <span
                  class={['tag', { 'tag-accent': relation().target.is_online }]}
                >
                  {relation().target.is_online ? 'Online' : 'Offline'}
                </span>
                <Show when={relation().mutual}>
                  <span class="tag tag-accent">Mutual</span>
                </Show>
                <Button
                  class="button button-ghost friend-remove"
                  aria-label={`Remove ${relation().target.username}`}
                  pendingAnnouncement="Removing friend"
                  onClick={() => remove(relation())}
                >
                  Remove
                </Button>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </>
  );
}

function FriendSection() {
  return (
    <Errored
      fallback={(error, reset) => (
        <LoadError what="your friends" error={error()} reset={reset} />
      )}
    >
      <Loading fallback={<p class="muted">Loading friends…</p>}>
        <FriendList />
      </Loading>
    </Errored>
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

function upsertRelation(
  relations: readonly UserRelation[],
  relation: UserRelation,
): UserRelation[] {
  return [
    ...relations.filter((item) => item.target_id !== relation.target_id),
    relation,
  ];
}

function FriendButton(props: { targetId: number }) {
  const [relations, setRelations] = createSignal(() => listFriends());
  const [notice, setNotice] = createSignal<Notice>(null);
  const relation = () =>
    relations().find((item) => item.target_id === props.targetId);

  const toggle = async () => {
    setNotice(null);
    const targetId = props.targetId;
    try {
      if (relation()) {
        await removeFriend(targetId);
        setRelations((list) => list.filter((item) => item.target_id !== targetId));
      } else {
        const added = await addFriend({ target_id: targetId });
        setRelations((list) => upsertRelation(list, added));
      }
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not update friends: ${actionErrorMessage(error)}`,
      });
    }
  };

  return (
    <div class="friend-action">
      <Button
        class={['button', { 'button-primary': !relation() }]}
        pendingAnnouncement="Updating friends"
        onClick={toggle}
      >
        {relation() ? 'Remove friend' : 'Add friend'}
      </Button>
      <Show when={relation()?.mutual}>
        <span class="tag tag-accent">Mutual</span>
      </Show>
      <NoticeLine notice={notice()} />
    </div>
  );
}

function ProfileActions(props: { user: UserExtended }) {
  const auth = useContext(AuthContext);
  return (
    <Show when={auth.user()}>
      {(viewer) => (
        <Show when={viewer().id !== props.user.id}>
          <Errored
            fallback={(error, reset) => (
              <div class="friend-action">
                <p class="form-error" role="alert">
                  Could not load friend status: {actionErrorMessage(error())}
                </p>
                <Button class="button button-ghost" onClick={reset}>
                  Retry
                </Button>
              </div>
            )}
          >
            <Loading fallback={null}>
              <FriendButton targetId={props.user.id} />
            </Loading>
          </Errored>
        </Show>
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
      <ProfileActions user={props.user} />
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
  const auth = useContext(AuthContext);
  const user = createMemo(() =>
    getUserByMode(props.id, props.mode, { variant: props.variant }),
  );
  const isSelf = () => auth.user()?.id === user().id;
  const firstsEmpty = () =>
    user().bonsai_impersonation
      ? 'No first places on bonsai yet. Bancho firsts are not synced for impersonated players.'
      : 'No first places yet.';

  return (
    <>
      <Title>{`${user().username} · bonsai`}</Title>
      <ProfileHeader user={user()} />
      <StatisticsPanel user={user()} />
      <section class="panel" aria-label="Activity">
        <Tabs defaultValue="best" class="tabs">
          <TabsList aria-label="Profile sections" class="tabs-list">
            <TabsTab value="best" class="tabs-tab">
              Best
            </TabsTab>
            <TabsTab value="firsts" class="tabs-tab">
              Firsts
            </TabsTab>
            <TabsTab value="recent" class="tabs-tab">
              Recent
            </TabsTab>
            <TabsTab value="favourites" class="tabs-tab">
              Favourites
            </TabsTab>
            <Show when={isSelf()}>
              <TabsTab value="friends" class="tabs-tab">
                Friends
              </TabsTab>
            </Show>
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
          <TabsPanel value="favourites" class="tabs-panel">
            <FavouriteSection user={user()} />
          </TabsPanel>
          <Show when={isSelf()}>
            <TabsPanel value="friends" class="tabs-panel">
              <FriendSection />
            </TabsPanel>
          </Show>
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
