import { Title } from '@solidjs/meta';
import { useSearchParams } from '@solidjs/router';
import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/solid/tabs';
import { createMemo, Errored, For, Loading, Show } from 'solid-js';
import { search } from '../api/client';
import { beatmapStatusLabel } from '../api/format';
import type { BeatmapsetExtended, UserCompact } from '../api/types';
import { LoadError } from '../components/LoadError';

function PlayerList(props: { users: readonly UserCompact[] }) {
  return (
    <Show
      when={props.users.length > 0}
      fallback={<p class="muted">No players found.</p>}
    >
      <ul class="result-list">
        <For each={props.users} keyed={(user) => user.id}>
          {(user) => (
            <li>
              <a class="result result-user" href={`/users/${user().id}`}>
                <img
                  class="avatar"
                  src={user().avatar_url}
                  alt=""
                  width="40"
                  height="40"
                  loading="lazy"
                />
                <span class="result-title">{user().username}</span>
                <span class="tag">{user().country_code}</span>
                <Show when={user().is_online}>
                  <span class="tag tag-accent">Online</span>
                </Show>
              </a>
            </li>
          )}
        </For>
      </ul>
    </Show>
  );
}

function BeatmapsetList(props: { beatmapsets: readonly BeatmapsetExtended[] }) {
  return (
    <Show
      when={props.beatmapsets.length > 0}
      fallback={<p class="muted">No beatmaps found.</p>}
    >
      <ul class="result-list">
        <For each={props.beatmapsets} keyed={(set) => set.id}>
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
                  <span class="muted">
                    mapped by {set().creator} · {set().beatmaps.length}{' '}
                    {set().beatmaps.length === 1 ? 'difficulty' : 'difficulties'}
                  </span>
                </span>
                <span class="tag">{beatmapStatusLabel(set().status)}</span>
              </a>
            </li>
          )}
        </For>
      </ul>
    </Show>
  );
}

function Results(props: { query: string }) {
  const results = createMemo(() =>
    search({ query: props.query, mode: 'all', limit: 50 }),
  );
  const users = () => results().user?.data ?? [];
  const beatmapsets = () => results().beatmapset?.data ?? [];
  const userTotal = () => results().user?.total ?? users().length;
  const beatmapsetTotal = () =>
    results().beatmapset?.total ?? beatmapsets().length;

  return (
    <Tabs defaultValue="all" class="tabs">
      <TabsList aria-label="Result type" class="tabs-list">
        <TabsTab value="all" class="tabs-tab">
          All
        </TabsTab>
        <TabsTab value="players" class="tabs-tab">
          Players <span class="count num">{userTotal()}</span>
        </TabsTab>
        <TabsTab value="beatmaps" class="tabs-tab">
          Beatmaps <span class="count num">{beatmapsetTotal()}</span>
        </TabsTab>
      </TabsList>
      <TabsPanel value="all" class="tabs-panel">
        <h2 class="section-title">Players</h2>
        <PlayerList users={users()} />
        <h2 class="section-title">Beatmaps</h2>
        <BeatmapsetList beatmapsets={beatmapsets()} />
      </TabsPanel>
      <TabsPanel value="players" class="tabs-panel">
        <PlayerList users={users()} />
      </TabsPanel>
      <TabsPanel value="beatmaps" class="tabs-panel">
        <BeatmapsetList beatmapsets={beatmapsets()} />
      </TabsPanel>
    </Tabs>
  );
}

export default function Search() {
  const [searchParams] = useSearchParams<{ q: string }>();
  const query = createMemo(() => (searchParams.q ?? '').trim());

  return (
    <section class="search-page">
      <Title>{query() ? `${query()} · Search · bonsai` : 'Search · bonsai'}</Title>
      <h1>
        <Show when={query()} fallback="Search">
          {(q) => <>Results for “{q()}”</>}
        </Show>
      </h1>
      <Show
        when={query()}
        fallback={
          <p class="muted">
            Type a player or beatmap name into the search box above.
          </p>
        }
      >
        {(q) => (
          <Errored
            fallback={(error, reset) => (
              <LoadError what="search results" error={error()} reset={reset} />
            )}
          >
            <Loading fallback={<p class="muted">Searching…</p>} on={q()}>
              <Results query={q()} />
            </Loading>
          </Errored>
        )}
      </Show>
    </section>
  );
}
