import { Title } from '@solidjs/meta';
import { useLocation, useParams } from '@solidjs/router';
import { Button } from '@ui-sdk/solid/button';
import { Field, FieldLabel } from '@ui-sdk/solid/field';
import { Input } from '@ui-sdk/solid/input';
import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/solid/tabs';
import { Textarea } from '@ui-sdk/solid/textarea';
import { Toggle, ToggleIcon } from '@ui-sdk/solid/toggle';
import {
  createEffect,
  createMemo,
  createSignal,
  createStore,
  Errored,
  For,
  Loading,
  onSettled,
  refresh,
  Show,
  useContext,
} from 'solid-js';
import {
  type Beatmap,
  type BeatmapScoreScope,
  type BeatmapsetExtended,
  type CommentBundle,
  createComment,
  getBeatmapScores,
  getBeatmapset,
  listComments,
  type RulesetVariant,
  type Score,
  toggleBeatmapsetFavourite,
  type UserCompact,
} from '../../api/client.gen';
import { beatmapsetDownloadUrl } from '../../api/http';
import {
  beatmapStatusLabel,
  formatAccuracy,
  formatDate,
  formatDateTime,
  formatLength,
  formatPP,
  formatScore,
  formatStars,
} from '../../api/format';
import { AuthContext } from '../../auth';
import { Choice } from '../../components/Choice';
import { LoadError, NotFound, parseId } from '../../components/LoadError';
import { parseVariant, VariantSelector } from '../../components/ModeSelector';
import { actionErrorMessage, type Notice, NoticeLine } from '../../components/Notice';
import { Pager } from '../../components/Pager';
import { GradeBadge, ModChips } from '../../components/ScoreBits';

function parseMods(value: string): string[] {
  const acronyms = value
    .toUpperCase()
    .split(/[\s,+]+/)
    .flatMap((token) => token.match(/[A-Z0-9]{2}/g) ?? []);
  return [...new Set(acronyms)];
}

function PreviewPlayer(props: { src: string }) {
  let audio: HTMLAudioElement | undefined;
  const [playing, setPlaying] = createSignal(false);
  onSettled(() => () => audio?.pause());
  createEffect(
    () => props.src,
    () => {
      audio?.pause();
      setPlaying(false);
    },
  );
  return (
    <div class="preview-player">
      <audio
        ref={audio}
        src={props.src}
        preload="none"
        onPlay={() => setPlaying(true)}
        onPause={() => setPlaying(false)}
        onEnded={() => setPlaying(false)}
      />
      <button
        type="button"
        class="button"
        onClick={() => {
          if (!audio) return;
          if (audio.paused) void audio.play().catch(() => setPlaying(false));
          else audio.pause();
        }}
      >
        {playing() ? 'Pause preview' : 'Play preview'}
      </button>
    </div>
  );
}

function FavouriteButton(props: { set: BeatmapsetExtended }) {
  const [status, setStatus] = createSignal(() => ({
    favourite_count: props.set.favourite_count,
    has_favourited: props.set.has_favourited ?? false,
  }));
  const [pending, setPending] = createSignal(false);
  const [notice, setNotice] = createSignal<Notice>(null);

  const toggle = async (pressed: boolean) => {
    if (pending()) return;
    setNotice(null);
    setPending(true);
    try {
      const next = await toggleBeatmapsetFavourite(props.set.id, {
        action: pressed ? 'favourite' : 'unfavourite',
      });
      setStatus(next);
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not update favourite: ${actionErrorMessage(error)}`,
      });
    } finally {
      setPending(false);
    }
  };

  return (
    <>
      <Toggle
        class="button favourite-button"
        aria-label="Favourite"
        pressed={status().has_favourited}
        disabled={pending()}
        focusableWhenDisabled
        onPressedChange={(pressed) => {
          void toggle(pressed);
        }}
      >
        <ToggleIcon class="heart">♥</ToggleIcon>
        Favourite
        <span class="count num">{formatScore(status().favourite_count)}</span>
      </Toggle>
      <NoticeLine notice={notice()} />
    </>
  );
}

function SetHeader(props: { set: BeatmapsetExtended }) {
  const auth = useContext(AuthContext);
  const [coverFailed, setCoverFailed] = createSignal(false);
  return (
    <header class="panel set-header">
      <Show when={!coverFailed() && props.set.covers.cover}>
        {(src) => (
          <img
            class="set-cover"
            src={src()}
            alt=""
            onError={() => setCoverFailed(true)}
          />
        )}
      </Show>
      <div class="set-info">
        <span class="tag tag-accent">{beatmapStatusLabel(props.set.status)}</span>
        <h1>
          <span class="set-title">{props.set.title}</span>
          <span class="set-artist">{props.set.artist}</span>
        </h1>
        <p class="muted">mapped by {props.set.creator}</p>
        <p class="set-meta num">
          <Show when={!auth.user()}>
            <span>♥ {formatScore(props.set.favourite_count)} favourites</span>
          </Show>
          <span>
            Rating{' '}
            {props.set.rating === null ? '—' : props.set.rating.toFixed(2)}
          </span>
        </p>
        <div class="cta">
          <a
            class="button button-primary"
            href={beatmapsetDownloadUrl(props.set.id)}
          >
            Download .osz
          </a>
          <Show when={props.set.preview_url}>
            {(src) => <PreviewPlayer src={src()} />}
          </Show>
          <Show when={auth.user()}>
            <FavouriteButton set={props.set} />
          </Show>
        </div>
      </div>
    </header>
  );
}

function DifficultyStats(props: { beatmap: Beatmap }) {
  const items = () => [
    { label: 'Stars', value: formatStars(props.beatmap.difficulty_rating) },
    { label: 'CS', value: String(props.beatmap.cs) },
    { label: 'AR', value: String(props.beatmap.ar) },
    { label: 'OD', value: String(props.beatmap.accuracy) },
    { label: 'HP', value: String(props.beatmap.drain) },
    { label: 'BPM', value: formatScore(props.beatmap.bpm) },
    { label: 'Length', value: formatLength(props.beatmap.total_length) },
    { label: 'Plays', value: formatScore(props.beatmap.playcount) },
    { label: 'Passes', value: formatScore(props.beatmap.passcount) },
  ];
  return (
    <dl class="stat-bar" aria-label="Difficulty stats">
      <For each={items()} keyed={(item) => item.label}>
        {(item) => (
          <div>
            <dt>{item().label}</dt>
            <dd class="num">{item().value}</dd>
          </div>
        )}
      </For>
    </dl>
  );
}

function LeaderboardRow(props: { score: Score; position: number }) {
  return (
    <tr>
      <td class="num rank-cell">#{props.position}</td>
      <td>
        <GradeBadge rank={props.score.rank} />
      </td>
      <td>
        <Show
          when={props.score.user}
          fallback={<span class="muted">#{props.score.user_id}</span>}
        >
          {(user) => (
            <a class="player" href={`/users/${user().id}`}>
              <span class="tag">{user().country_code}</span>
              <span class="player-name">{user().username}</span>
            </a>
          )}
        </Show>
      </td>
      <td class="num col-primary">{formatScore(props.score.total_score)}</td>
      <td class="num">{formatAccuracy(props.score.accuracy, 'ratio')}</td>
      <td class="num">{formatScore(props.score.max_combo)}x</td>
      <td>
        <ModChips mods={props.score.mods} />
      </td>
      <td class="num">{formatPP(props.score.pp)}</td>
      <td class="num">{formatDate(props.score.ended_at)}</td>
      <td>
        <a href={`/scores/${props.score.id}`}>View</a>
      </td>
    </tr>
  );
}

function ScoreTable(props: {
  beatmap: Beatmap;
  variant: RulesetVariant;
  scope: BeatmapScoreScope;
  mods: string[];
  loggedIn: boolean;
}) {
  const result = createMemo(() => {
    void props.loggedIn;
    return getBeatmapScores(props.beatmap.id, {
      mode: props.beatmap.mode,
      variant: props.variant,
      type: props.scope,
      mods: props.mods.length > 0 ? props.mods : undefined,
      limit: 50,
    });
  });
  return (
    <>
      <Show when={props.loggedIn && result().user_score}>
        {(mine) => (
          <div class="callout own-score">
            <span class="tag tag-accent">Your best</span>
            <span class="num">#{mine().position}</span>
            <GradeBadge rank={mine().score.rank} />
            <span class="num">{formatScore(mine().score.total_score)}</span>
            <span class="num">{formatAccuracy(mine().score.accuracy, 'ratio')}</span>
            <span class="num">{formatPP(mine().score.pp)}</span>
            <a href={`/scores/${mine().score.id}`}>View score</a>
          </div>
        )}
      </Show>
      <Show
        when={result().scores.length > 0}
        fallback={<p class="muted">No scores on this leaderboard yet.</p>}
      >
        <div class="table-wrap">
          <table class="table" aria-label="Beatmap leaderboard">
            <thead>
              <tr>
                <th scope="col">Rank</th>
                <th scope="col">Grade</th>
                <th scope="col">Player</th>
                <th scope="col" class="num">
                  Score
                </th>
                <th scope="col" class="num">
                  Accuracy
                </th>
                <th scope="col" class="num">
                  Max combo
                </th>
                <th scope="col">Mods</th>
                <th scope="col" class="num">
                  PP
                </th>
                <th scope="col" class="num">
                  Date
                </th>
                <th scope="col">
                  <span class="visually-hidden">Score page</span>
                </th>
              </tr>
            </thead>
            <tbody>
              <For each={result().scores}>
                {(score, index) => (
                  <LeaderboardRow score={score} position={index() + 1} />
                )}
              </For>
            </tbody>
          </table>
        </div>
      </Show>
    </>
  );
}

interface LeaderboardFilters {
  variant: RulesetVariant;
  scope: BeatmapScoreScope;
  modsDraft: string;
  mods: string[];
}

function BeatmapLeaderboard(props: {
  beatmap: Beatmap;
  filters: LeaderboardFilters;
  setFilters: (update: (draft: LeaderboardFilters) => void) => void;
}) {
  const auth = useContext(AuthContext);
  const location = useLocation();
  const loggedIn = () => auth.user() !== null;
  const variant = () => parseVariant(props.filters.variant, props.beatmap.mode);
  const scope = () => (loggedIn() ? props.filters.scope : 'global');
  const mods = () => props.filters.mods;

  return (
    <section class="leaderboard" aria-labelledby={`lb-${props.beatmap.id}`}>
      <h2 id={`lb-${props.beatmap.id}`}>Leaderboard</h2>
      <div class="toolbar">
        <VariantSelector
          ruleset={props.beatmap.mode}
          value={variant()}
          onChange={(next) =>
            props.setFilters((draft) => {
              draft.variant = next;
            })
          }
        />
        <Choice
          label="Leaderboard scope"
          value={scope()}
          options={[
            { value: 'global', label: 'Global' },
            { value: 'country', label: 'Country', disabled: !loggedIn() },
            { value: 'friends', label: 'Friends', disabled: !loggedIn() },
          ]}
          onChange={(next) =>
            props.setFilters((draft) => {
              draft.scope = next;
            })
          }
        />
        <form
          class="filter-form"
          onSubmit={(event) => {
            event.preventDefault();
            const next = parseMods(props.filters.modsDraft);
            props.setFilters((draft) => {
              draft.mods = next;
            });
          }}
        >
          <Field class="filter-field">
            <FieldLabel>Mod filter</FieldLabel>
            <Input
              value={props.filters.modsDraft}
              onValueChange={(value) =>
                props.setFilters((draft) => {
                  draft.modsDraft = value;
                })
              }
              placeholder="e.g. HD,HR"
              autocomplete="off"
            />
          </Field>
          <button type="submit" class="button">
            Filter
          </button>
        </form>
      </div>
      <Show when={!loggedIn()}>
        <p class="muted hint">
          <a
            href={`/login?next=${encodeURIComponent(location.pathname + location.search)}`}
          >
            Log in
          </a>{' '}
          to see country and friend rankings.
        </p>
      </Show>
      <Errored
        fallback={(error, reset) => (
          <LoadError what="the leaderboard" error={error()} reset={reset} />
        )}
      >
        <Loading
          fallback={<p class="muted">Loading leaderboard…</p>}
          on={[variant(), scope(), mods().join(','), loggedIn()]}
        >
          <ScoreTable
            beatmap={props.beatmap}
            variant={variant()}
            scope={scope()}
            mods={[...mods()]}
            loggedIn={loggedIn()}
          />
        </Loading>
      </Errored>
    </section>
  );
}

const COMMENTS_PER_PAGE = 20;

function CommentList(props: {
  bundle: CommentBundle;
  page: number;
  onPage: (page: number) => void;
}) {
  const users = createMemo(
    () => new Map(props.bundle.users.map((user) => [user.id, user])),
  );
  const author = (id: number): UserCompact | undefined => users().get(id);
  return (
    <>
      <Show
        when={props.bundle.comments.length > 0}
        fallback={<p class="muted">No comments yet.</p>}
      >
        <ul class="comment-list">
          <For each={props.bundle.comments} keyed={(comment) => comment.id}>
            {(comment) => (
              <li class="comment">
                <Show
                  when={author(comment().user_id)}
                  fallback={
                    <span class="comment-author muted">
                      Player #{comment().user_id}
                    </span>
                  }
                >
                  {(user) => (
                    <a class="comment-author player" href={`/users/${user().id}`}>
                      <img
                        class="avatar"
                        src={user().avatar_url}
                        alt=""
                        width="32"
                        height="32"
                        loading="lazy"
                      />
                      <span class="player-name">{user().username}</span>
                    </a>
                  )}
                </Show>
                <time class="muted comment-time" datetime={comment().created_at}>
                  {formatDateTime(comment().created_at)}
                </time>
                <p class="comment-message">{comment().message}</p>
              </li>
            )}
          </For>
        </ul>
      </Show>
      <Show when={props.page > 1 || props.bundle.has_more}>
        <Pager
          page={props.page}
          totalPages={Math.max(1, Math.ceil(props.bundle.total / COMMENTS_PER_PAGE))}
          hasNext={props.bundle.has_more}
          onPage={(page) => props.onPage(page)}
        />
      </Show>
    </>
  );
}

function CommentForm(props: { setId: number; onPosted: () => void }) {
  const [draft, setDraft] = createSignal('');
  const [notice, setNotice] = createSignal<Notice>(null);

  const post = async () => {
    setNotice(null);
    const message = draft().trim();
    if (!message) {
      setNotice({ kind: 'error', text: 'Write a comment before posting.' });
      return;
    }
    try {
      await createComment({
        commentable_type: 'beatmapset',
        commentable_id: props.setId,
        message,
      });
      setDraft('');
      props.onPosted();
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not post comment: ${actionErrorMessage(error)}`,
      });
    }
  };

  return (
    <div class="comment-form">
      <Field name="message">
        <FieldLabel>Your comment</FieldLabel>
        <Textarea
          value={draft()}
          onValueChange={setDraft}
          rows={3}
          maxlength={2000}
          autoResize
        />
      </Field>
      <NoticeLine notice={notice()} />
      <div>
        <Button
          class="button button-primary"
          pendingAnnouncement="Posting comment"
          onClick={post}
        >
          Post comment
        </Button>
      </div>
    </div>
  );
}

function Comments(props: { setId: number }) {
  const auth = useContext(AuthContext);
  const location = useLocation();
  const [page, setPage] = createSignal(1);
  const bundle = createMemo(() =>
    listComments({
      commentable_type: 'beatmapset',
      commentable_id: props.setId,
      limit: COMMENTS_PER_PAGE,
      offset: (page() - 1) * COMMENTS_PER_PAGE,
    }),
  );

  const onPosted = () => {
    if (page() === 1) refresh(bundle);
    else setPage(1);
  };

  return (
    <section class="panel comments" aria-labelledby="comments-heading">
      <h2 id="comments-heading">Comments</h2>
      <Show
        when={auth.user()}
        fallback={
          <p class="muted hint">
            <a
              href={`/login?next=${encodeURIComponent(location.pathname + location.search)}`}
            >
              Log in
            </a>{' '}
            to post a comment.
          </p>
        }
      >
        {(user) => (
          <Show
            when={!user().is_restricted}
            fallback={
              <p class="muted hint">Restricted accounts cannot post comments.</p>
            }
          >
            <CommentForm setId={props.setId} onPosted={onPosted} />
          </Show>
        )}
      </Show>
      <Errored
        fallback={(error, reset) => (
          <LoadError what="comments" error={error()} reset={reset} />
        )}
      >
        <Loading fallback={<p class="muted">Loading comments…</p>} on={page()}>
          <CommentList
            bundle={bundle()}
            page={page()}
            onPage={(next) => setPage(Math.max(1, next))}
          />
        </Loading>
      </Errored>
    </section>
  );
}

function BeatmapsetView(props: { id: number }) {
  const set = createMemo(() => getBeatmapset(props.id));
  const difficulties = createMemo(() =>
    [...set().beatmaps].sort(
      (a, b) => a.difficulty_rating - b.difficulty_rating,
    ),
  );
  const [filters, setFilters] = createStore<LeaderboardFilters>({
    variant: 'vanilla',
    scope: 'global',
    modsDraft: '',
    mods: [],
  });

  return (
    <>
      <Title>{`${set().artist} – ${set().title} · bonsai`}</Title>
      <SetHeader set={set()} />
      <Show
        when={difficulties().length > 0}
        fallback={<p class="muted">This set has no difficulties.</p>}
      >
        <Tabs
          class="tabs panel"
          defaultValue={String(difficulties()[0]!.id)}
          activation="manual"
        >
          <TabsList aria-label="Difficulty" class="tabs-list difficulty-list">
            <For each={difficulties()}>
              {(beatmap) => (
                <TabsTab value={String(beatmap.id)} class="tabs-tab">
                  {beatmap.version}
                  <span class="count num">
                    {formatStars(beatmap.difficulty_rating)}
                  </span>
                </TabsTab>
              )}
            </For>
          </TabsList>
          <For each={difficulties()}>
            {(beatmap) => (
              <TabsPanel value={String(beatmap.id)} class="tabs-panel">
                <DifficultyStats beatmap={beatmap} />
                <BeatmapLeaderboard
                  beatmap={beatmap}
                  filters={filters}
                  setFilters={setFilters}
                />
              </TabsPanel>
            )}
          </For>
        </Tabs>
      </Show>
      <Comments setId={set().id} />
    </>
  );
}

export default function BeatmapsetPage() {
  const params = useParams<{ id: string }>();
  const id = createMemo(() => parseId(params.id));
  return (
    <div class="beatmapset-page">
      <Show when={id()} keyed fallback={<NotFound what="this beatmap set" />}>
        {(setId) => (
          <Errored
            fallback={(error, reset) => (
              <LoadError what="this beatmap set" error={error()} reset={reset} />
            )}
          >
            <Loading fallback={<p class="muted">Loading beatmap…</p>}>
              <BeatmapsetView id={setId} />
            </Loading>
          </Errored>
        )}
      </Show>
    </div>
  );
}
