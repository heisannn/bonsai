import { cleanup, fireEvent, render, waitFor, within } from '@solidjs/testing-library';
import { flush } from 'solid-js';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type {
  BeatmapsetExtended,
  Rankings,
  Score,
  UserCompact,
  UserExtended,
} from '../api/types';
import App from '../App';

type Handler = (url: URL, init: RequestInit | undefined) => Response;

function json(status: number, body?: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let routes: Record<string, Handler>;
const requests: URL[] = [];
const fetchMock = vi.fn(
  async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://localhost');
    requests.push(url);
    const handler = routes[`${init?.method ?? 'GET'} ${url.pathname}`];
    return handler ? handler(url, init) : json(404, { error: 'not found' });
  },
);

function lastRequest(pathname: string): URL | undefined {
  return requests.findLast((url) => url.pathname === pathname);
}

function renderAt(path: string) {
  window.history.pushState({}, '', path);
  return render(() => <App />);
}

const compact: UserCompact = {
  id: 3,
  username: 'cookiezi',
  country_code: 'KR',
  avatar_url: 'https://a.example.com/3',
  is_online: true,
  is_restricted: false,
  is_supporter: false,
  privileges: 1,
};

const statistics = {
  pp: 12345,
  global_rank: 1,
  country_rank: 1,
  hit_accuracy: 98.765,
  play_count: 4321,
  play_time: 90_061,
  total_score: 9_876_543_210,
  ranked_score: 1_234_567_890,
  maximum_combo: 2385,
  total_hits: 1_000_000,
  replays_watched_by_others: 77,
  grade_counts: { ssh: 1, ss: 2, sh: 3, s: 4, a: 5 },
};

const profile: UserExtended = {
  ...compact,
  join_date: '2024-01-01T00:00:00Z',
  country: { code: 'KR', name: 'South Korea' },
  statistics,
  bonsai_impersonation: {
    bancho_user_id: 124493,
    bancho_rank: 42,
    synced_at: '2026-12-01T00:00:00Z',
  },
};

const set = {
  id: 39804,
  artist: 'xi',
  title: 'FREEDOM DiVE',
  creator: 'Nakagawa-Kanon',
  status: 1,
  has_video: false,
  last_updated: '2012-01-01T00:00:00Z',
  covers: { cover: '', card: '', list: '', slimcover: '' },
  preview_url: '//b.example.com/preview/39804.mp3',
};

function beatmap(id: number, version: string, stars: number) {
  return {
    id,
    beatmapset_id: set.id,
    checksum: `c${id}`,
    version,
    mode: 'osu' as const,
    mode_int: 0,
    status: 1,
    difficulty_rating: stars,
    cs: 4,
    accuracy: 8,
    ar: 9,
    drain: 5,
    bpm: 222,
    total_length: 258,
    playcount: 1000,
    passcount: 100,
    last_updated: '2012-01-01T00:00:00Z',
  };
}

const beatmapset: BeatmapsetExtended = {
  ...set,
  favourite_count: 9999,
  rating: 9.5,
  beatmaps: [beatmap(129891, 'FOUR DIMENSIONS', 7.07), beatmap(129890, 'Another', 4.5)],
};

function score(overrides: Partial<Score>): Score {
  return {
    id: 1,
    user_id: 3,
    beatmap_id: 129891,
    ruleset_id: 0,
    rank: 'S',
    accuracy: 0.9876,
    max_combo: 2385,
    total_score: 987654,
    legacy_total_score: 0,
    pp: 800,
    passed: true,
    is_perfect_combo: false,
    has_replay: true,
    ended_at: '2026-12-01T00:00:00Z',
    mods: [{ acronym: 'HD' }, { acronym: 'DT' }],
    statistics: { great: 1900, ok: 20, meh: 1, miss: 2 },
    beatmap: beatmap(129891, 'FOUR DIMENSIONS', 7.07),
    beatmapset: set,
    user: compact,
    ...overrides,
  };
}

beforeEach(() => {
  routes = {
    'GET /api/v2/me': () => json(401, { error: 'unauthorized' }),
  };
  requests.length = 0;
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('rankings', () => {
  function rankingsFor(url: URL): Rankings {
    const country = url.searchParams.get('country');
    return {
      ranking: [
        {
          ...statistics,
          country_rank: country ? 7 : 1,
          user: { ...compact, username: country ? 'local-hero' : 'cookiezi' },
        },
      ],
      total: 120,
    };
  }

  beforeEach(() => {
    for (const mode of ['osu', 'taiko', 'fruits', 'mania']) {
      for (const type of ['performance', 'score']) {
        routes[`GET /api/v2/rankings/${mode}/${type}`] = (url) =>
          json(200, rankingsFor(url));
      }
    }
  });

  test('renders the leaderboard and pages through it', async () => {
    const screen = renderAt('/rankings');
    const table = await screen.findByRole('table');
    const link = within(table).getByRole('link', { name: /cookiezi/ });
    expect(link).toHaveAttribute('href', '/users/3');
    expect(within(table).getByText('98.77%')).toBeInTheDocument();
    expect(within(table).getByText('12,345pp')).toBeInTheDocument();
    expect(within(table).getByText('#1')).toBeInTheDocument();
    expect(screen.getByText(/Page 1/)).toHaveTextContent('Page 1 of 3');

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    await waitFor(() =>
      expect(lastRequest('/api/v2/rankings/osu/performance')?.searchParams.get('page')).toBe('2'),
    );
    expect(window.location.search).toContain('page=2');
  });

  test('switches ruleset, variant and type, and disables autopilot off osu', async () => {
    const screen = renderAt('/rankings?variant=autopilot');
    await screen.findByRole('table');
    const variants = screen.getByRole('radiogroup', { name: 'Variant' });
    const autopilot = within(variants).getByRole('radio', { name: 'Autopilot' });
    expect(autopilot).toBeChecked();
    expect(
      lastRequest('/api/v2/rankings/osu/performance')?.searchParams.get('variant'),
    ).toBe('autopilot');

    const rulesets = screen.getByRole('radiogroup', { name: 'Ruleset' });
    fireEvent.click(within(rulesets).getByRole('radio', { name: 'osu!taiko' }));
    await waitFor(() =>
      expect(lastRequest('/api/v2/rankings/taiko/performance')).toBeDefined(),
    );
    expect(
      lastRequest('/api/v2/rankings/taiko/performance')?.searchParams.get('variant'),
    ).toBe('vanilla');
    await waitFor(() =>
      expect(within(variants).getByRole('radio', { name: 'Vanilla' })).toBeChecked(),
    );
    expect(within(variants).getByRole('radio', { name: 'Autopilot' })).toBeDisabled();

    fireEvent.click(within(variants).getByRole('radio', { name: 'Relax' }));
    await waitFor(() =>
      expect(
        lastRequest('/api/v2/rankings/taiko/performance')?.searchParams.get('variant'),
      ).toBe('relax'),
    );

    const types = screen.getByRole('radiogroup', { name: 'Ranking type' });
    fireEvent.click(within(types).getByRole('radio', { name: 'Score' }));
    await waitFor(() =>
      expect(lastRequest('/api/v2/rankings/taiko/score')).toBeDefined(),
    );
    expect(
      await screen.findByRole('columnheader', { name: 'Ranked score' }),
    ).toBeInTheDocument();
    expect(screen.getByText('1,234,567,890')).toBeInTheDocument();
  });

  test('filters and clears by country', async () => {
    const screen = renderAt('/rankings');
    await screen.findByRole('table');
    const input = screen.getByLabelText('Country');
    fireEvent.input(input, { target: { value: 'jp' } });
    flush();
    fireEvent.click(screen.getByRole('button', { name: 'Filter' }));
    expect(await screen.findByText('local-hero')).toBeInTheDocument();
    expect(
      lastRequest('/api/v2/rankings/osu/performance')?.searchParams.get('country'),
    ).toBe('JP');
    expect(screen.getByText('#7')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Clear country' }));
    expect(await screen.findByText('cookiezi')).toBeInTheDocument();
    expect(
      lastRequest('/api/v2/rankings/osu/performance')?.searchParams.has('country'),
    ).toBe(false);
  });
});

describe('user profile', () => {
  beforeEach(() => {
    routes['GET /api/v2/users/%40cookiezi/osu'] = () => json(200, profile);
    routes['GET /api/v2/users/3/scores/best'] = () =>
      json(200, [
        score({
          id: 11,
          source: 'local',
          weight: { pp: 800, percentage: 100 },
        }),
        score({
          id: 0,
          source: 'bancho',
          pp: 700,
          weight: { pp: 665, percentage: 95 },
        }),
      ]);
    routes['GET /api/v2/users/3/scores/firsts'] = () => json(200, []);
    routes['GET /api/v2/users/3/scores/recent'] = (url) =>
      json(
        200,
        url.searchParams.get('include_fails') === 'true'
          ? [score({ id: 21, rank: 'F', passed: false })]
          : [],
      );
  });

  test('renders stats, impersonation and best scores with sources', async () => {
    const screen = renderAt('/users/@cookiezi');
    expect(
      await screen.findByRole('heading', { name: 'cookiezi', level: 1 }),
    ).toBeInTheDocument();
    expect(screen.getByText('South Korea')).toBeInTheDocument();
    expect(screen.getByText('Online')).toBeInTheDocument();
    expect(screen.getByText('Impersonating Bancho')).toBeInTheDocument();
    expect(screen.getByText('#42')).toBeInTheDocument();
    expect(
      screen.getByRole('link', { name: 'Bancho user #124493' }),
    ).toHaveAttribute('href', 'https://osu.ppy.sh/users/124493');
    expect(screen.getByText('1d 1h 1m')).toBeInTheDocument();
    expect(screen.getByText('9,876,543,210')).toBeInTheDocument();

    const panel = await screen.findByRole('tabpanel');
    const items = await within(panel).findAllByRole('listitem');
    const scoreItems = items.filter((item) => item.classList.contains('score-item'));
    expect(scoreItems).toHaveLength(2);
    expect(within(scoreItems[0]!).getByText('Local')).toBeInTheDocument();
    expect(
      within(scoreItems[0]!).getByRole('link', { name: 'Details' }),
    ).toHaveAttribute('href', '/scores/11');
    expect(within(scoreItems[0]!).getByText('98.76%')).toBeInTheDocument();
    expect(within(scoreItems[1]!).getByText('Bancho')).toBeInTheDocument();
    expect(within(scoreItems[1]!).getByText(/weighted 665pp \(95%\)/)).toBeInTheDocument();
    expect(
      within(scoreItems[1]!).queryByRole('link', { name: 'Details' }),
    ).not.toBeInTheDocument();
    expect(
      within(scoreItems[1]!).getByRole('link', { name: 'xi – FREEDOM DiVE' }),
    ).toHaveAttribute('href', '/beatmapsets/39804');

    const best = lastRequest('/api/v2/users/3/scores/best');
    expect(best?.searchParams.get('mode')).toBe('osu');
    expect(best?.searchParams.get('variant')).toBe('vanilla');
  });

  test('explains missing firsts for impersonated players', async () => {
    const screen = renderAt('/users/@cookiezi');
    const tabs = await screen.findByRole('tablist', { name: 'Score type' });
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Firsts' }));
    flush();
    expect(
      await screen.findByText(/Bancho firsts are not synced/),
    ).toBeInTheDocument();
  });

  test('recent scores toggle failed plays', async () => {
    const screen = renderAt('/users/@cookiezi');
    const tabs = await screen.findByRole('tablist', { name: 'Score type' });
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Recent' }));
    flush();
    expect(await screen.findByText('No recent plays.')).toBeInTheDocument();

    const fails = screen.getByRole('switch', { name: 'Include fails' });
    expect(fails).not.toBeChecked();
    fireEvent.click(fails);
    expect(await screen.findByText('xi – FREEDOM DiVE')).toBeInTheDocument();
    expect(fails).toBeChecked();
    expect(
      lastRequest('/api/v2/users/3/scores/recent')?.searchParams.get('include_fails'),
    ).toBe('true');
  });
});

describe('beatmapset', () => {
  beforeEach(() => {
    routes['GET /api/v2/beatmapsets/39804'] = () => json(200, beatmapset);
    routes['GET /api/v2/beatmaps/129890/scores'] = () =>
      json(200, { scores: [score({ id: 31, beatmap_id: 129890 })] });
    routes['GET /api/v2/beatmaps/129891/scores'] = () =>
      json(200, { scores: [score({ id: 32, total_score: 123456789 })] });
  });

  test('lists difficulties by stars and loads each leaderboard', async () => {
    const screen = renderAt('/beatmapsets/39804');
    expect(
      await screen.findByRole('heading', { name: /FREEDOM DiVE/, level: 1 }),
    ).toBeInTheDocument();
    expect(screen.getByText('mapped by Nakagawa-Kanon')).toBeInTheDocument();
    expect(screen.getByText('Ranked')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Download .osz' })).toHaveAttribute(
      'href',
      expect.stringMatching(/\/d\/39804$/),
    );

    const tabs = screen.getByRole('tablist', { name: 'Difficulty' });
    const tabNames = within(tabs)
      .getAllByRole('tab')
      .map((tab) => tab.textContent);
    expect(tabNames).toEqual(['Another4.50★', 'FOUR DIMENSIONS7.07★']);

    const first = await screen.findByRole('table', { name: 'Beatmap leaderboard' });
    expect(within(first).getByRole('link', { name: 'View' })).toHaveAttribute(
      'href',
      '/scores/31',
    );
    expect(screen.getByText('4:18')).toBeInTheDocument();

    fireEvent.click(within(tabs).getByRole('tab', { name: /FOUR DIMENSIONS/ }));
    flush();
    expect(await screen.findByText('123,456,789')).toBeInTheDocument();
    const request = lastRequest('/api/v2/beatmaps/129891/scores');
    expect(request?.searchParams.get('mode')).toBe('osu');
    expect(request?.searchParams.get('type')).toBe('global');
  });

  test('disables country and friends when logged out, and filters by mods', async () => {
    const screen = renderAt('/beatmapsets/39804');
    await screen.findByRole('table', { name: 'Beatmap leaderboard' });
    const scope = screen.getByRole('radiogroup', { name: 'Leaderboard scope' });
    expect(within(scope).getByRole('radio', { name: 'Country' })).toBeDisabled();
    expect(within(scope).getByRole('radio', { name: 'Friends' })).toBeDisabled();

    fireEvent.input(screen.getByLabelText('Mod filter'), { target: { value: 'hd, HR' } });
    flush();
    fireEvent.click(screen.getByRole('button', { name: 'Filter' }));
    await waitFor(() =>
      expect(
        lastRequest('/api/v2/beatmaps/129890/scores')?.searchParams.getAll('mods'),
      ).toEqual(['HD', 'HR']),
    );
  });
});

describe('score', () => {
  test('renders the hit breakdown and replay download', async () => {
    routes['GET /api/v2/scores/55'] = () =>
      json(
        200,
        score({
          id: 55,
          rank: 'XH',
          is_perfect_combo: true,
          statistics: { great: 1900, ok: 20, meh: 1, miss: 0, good: 3, perfect: 400 },
        }),
      );
    const screen = renderAt('/scores/55');
    expect(
      await screen.findByRole('link', { name: 'xi – FREEDOM DiVE' }),
    ).toHaveAttribute('href', '/beatmapsets/39804');
    expect(screen.getByRole('link', { name: /cookiezi/ })).toHaveAttribute(
      'href',
      '/users/3',
    );
    expect(screen.getByText('Perfect combo')).toBeInTheDocument();
    expect(screen.getByText('98.76%')).toBeInTheDocument();

    const hits = screen.getByLabelText('Hit breakdown');
    const labels = within(hits)
      .getAllByRole('term')
      .map((term) => term.textContent);
    expect(labels).toEqual(['Perfect', 'Great', 'Good', 'Ok', 'Meh', 'Miss']);
    expect(within(hits).getByText('1,900')).toBeInTheDocument();

    const replay = screen.getByRole('link', { name: 'Download replay (.osr)' });
    expect(replay).toHaveAttribute('href', '/api/v2/scores/55/download');
    expect(replay).toHaveAttribute('download');
  });

  test('hides the replay link without a replay', async () => {
    routes['GET /api/v2/scores/56'] = () =>
      json(200, score({ id: 56, has_replay: false }));
    const screen = renderAt('/scores/56');
    await screen.findByText('Hits');
    expect(
      screen.queryByRole('link', { name: 'Download replay (.osr)' }),
    ).not.toBeInTheDocument();
  });
});
