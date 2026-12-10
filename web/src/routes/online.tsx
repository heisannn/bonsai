import { Title } from '@solidjs/meta';
import { useSearchParams } from '@solidjs/router';
import { Button } from '@ui-sdk/solid/button';
import { Tabs, TabsList, TabsPanel, TabsTab } from '@ui-sdk/solid/tabs';
import {
  affects,
  createMemo,
  Errored,
  For,
  isPending,
  Loading,
  refresh,
  Show,
} from 'solid-js';
import { listMatches, listOnlineUsers } from '../api/client.gen';
import { formatScore, rulesetLabel } from '../api/format';
import { LoadError } from '../components/LoadError';

type OnlineTab = 'players' | 'matches';

function parseTab(value: string | undefined): OnlineTab {
  return value === 'matches' ? 'matches' : 'players';
}

function OnlinePlayers() {
  const online = createMemo(() => listOnlineUsers());
  const refreshing = () => isPending(() => online());
  return (
    <>
      <div class="list-head">
        <p class="muted">
          <span class="num">{formatScore(online().total)}</span>{' '}
          {online().total === 1 ? 'player' : 'players'} online
        </p>
        <Button
          class="button"
          disabled={refreshing()}
          focusableWhenDisabled
          onClick={() => {
            affects(online);
            refresh(online);
          }}
        >
          {refreshing() ? 'Refreshing…' : 'Refresh'}
        </Button>
      </div>
      <Show
        when={online().users.length > 0}
        fallback={<p class="muted">Nobody is online right now.</p>}
      >
        <ul class="result-list" aria-label="Online players">
          <For each={online().users} keyed={(entry) => entry.user.id}>
            {(entry) => (
              <li class="online-row">
                <a class="player" href={`/users/${entry().user.id}`}>
                  <img
                    class="avatar"
                    src={entry().user.avatar_url}
                    alt=""
                    width="36"
                    height="36"
                    loading="lazy"
                  />
                  <span class="player-name">{entry().user.username}</span>
                </a>
                <span class="tag">{entry().user.country_code}</span>
                <span class="tag">{rulesetLabel(entry().mode)}</span>
                <span class="tag tag-accent">{entry().action}</span>
                <span class="online-info muted">{entry().info_text}</span>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </>
  );
}

function OnlineMatches() {
  const lobbies = createMemo(() => listMatches());
  const refreshing = () => isPending(() => lobbies());
  return (
    <>
      <div class="list-head">
        <p class="muted">
          <span class="num">{formatScore(lobbies().total)}</span>{' '}
          {lobbies().total === 1 ? 'lobby' : 'lobbies'}
        </p>
        <Button
          class="button"
          disabled={refreshing()}
          focusableWhenDisabled
          onClick={() => {
            affects(lobbies);
            refresh(lobbies);
          }}
        >
          {refreshing() ? 'Refreshing…' : 'Refresh'}
        </Button>
      </div>
      <Show
        when={lobbies().matches.length > 0}
        fallback={<p class="muted">No multiplayer lobbies are open.</p>}
      >
        <ul class="result-list" aria-label="Multiplayer lobbies">
          <For each={lobbies().matches} keyed={(match) => match.id}>
            {(match) => (
              <li class="match-row">
                <span class="match-name">{match().name}</span>
                <span class={['tag', { 'tag-accent': match().in_progress }]}>
                  {match().in_progress ? 'In progress' : 'Idle'}
                </span>
                <span class="online-info muted">{match().map_name}</span>
                <span class="match-host">
                  Host{' '}
                  <a href={`/users/${match().host_id}`}>{match().host_name}</a>
                </span>
              </li>
            )}
          </For>
        </ul>
      </Show>
    </>
  );
}

export default function Online() {
  const [search, setSearch] = useSearchParams<{ tab: string }>();
  const tab = createMemo(() => parseTab(search.tab));
  return (
    <section class="online-page">
      <Title>Online · bonsai</Title>
      <h1>Online</h1>
      <Tabs
        class="tabs panel"
        value={tab()}
        onValueChange={(next) =>
          setSearch({ tab: next === 'matches' ? 'matches' : undefined })
        }
      >
        <TabsList aria-label="Online view" class="tabs-list">
          <TabsTab value="players" class="tabs-tab">
            Players
          </TabsTab>
          <TabsTab value="matches" class="tabs-tab">
            Matches
          </TabsTab>
        </TabsList>
        <TabsPanel value="players" class="tabs-panel">
          <Errored
            fallback={(error, reset) => (
              <LoadError what="online players" error={error()} reset={reset} />
            )}
          >
            <Loading fallback={<p class="muted">Loading players…</p>}>
              <OnlinePlayers />
            </Loading>
          </Errored>
        </TabsPanel>
        <TabsPanel value="matches" class="tabs-panel">
          <Errored
            fallback={(error, reset) => (
              <LoadError what="multiplayer lobbies" error={error()} reset={reset} />
            )}
          >
            <Loading fallback={<p class="muted">Loading lobbies…</p>}>
              <OnlineMatches />
            </Loading>
          </Errored>
        </TabsPanel>
      </Tabs>
    </section>
  );
}
