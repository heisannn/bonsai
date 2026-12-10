import {
  cleanup,
  fireEvent,
  render,
  waitFor,
  within,
} from '@solidjs/testing-library';
import { flush } from 'solid-js';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';
import type { UserExtended } from './api/client.gen';
import App from './App';

const cookiezi: UserExtended = {
  id: 3,
  username: 'cookiezi',
  country_code: 'KR',
  avatar_url: 'https://a.example.com/3',
  is_online: true,
  is_restricted: false,
  is_supporter: false,
  privileges: 1,
  join_date: '2024-01-01T00:00:00Z',
  country: { code: 'KR', name: 'South Korea' },
  statistics: {
    pp: 12000,
    global_rank: 1,
    country_rank: 1,
    hit_accuracy: 98.5,
    play_count: 1000,
    play_time: 3600,
    total_score: 1,
    ranked_score: 1,
    maximum_combo: 1,
    total_hits: 1,
    replays_watched_by_others: 0,
    grade_counts: { ssh: 0, ss: 0, sh: 0, s: 0, a: 0 },
  },
};

type Handler = (init: RequestInit | undefined, url: URL) => Response;

function json(status: number, body?: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let routes: Record<string, Handler>;
const fetchMock = vi.fn(
  async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://localhost');
    const key = `${init?.method ?? 'GET'} ${url.pathname}`;
    const handler = routes[key];
    if (!handler) return json(404, { error: 'not found' });
    return handler(init, url);
  },
);

function renderAt(path: string) {
  window.history.pushState({}, '', path);
  return render(() => <App />);
}

beforeEach(() => {
  routes = {
    'GET /api/v2/me': () => json(401, { error: 'unauthorized' }),
    'GET /api/v2/bonsai/status': () =>
      json(200, {
        online_users: 12,
        registered_users: 3456,
        total_scores: 1234567,
        active_matches: 0,
      }),
  };
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe('app shell', () => {
  test('shows guest controls and live server status on the home page', async () => {
    const screen = renderAt('/');
    expect(await screen.findByText('3,456')).toBeInTheDocument();
    expect(screen.getByText('1,234,567')).toBeInTheDocument();
    const header = screen.getByRole('banner');
    expect(
      await within(header).findByRole('link', { name: 'Log in' }),
    ).toHaveAttribute('href', '/login');
    expect(within(header).getByRole('link', { name: 'Register' })).toBeVisible();
  });

  test('shows the logged-in user in the header', async () => {
    routes['GET /api/v2/me'] = () => json(200, cookiezi);
    const screen = renderAt('/');
    const link = await screen.findByRole('link', { name: 'cookiezi' });
    expect(link).toHaveAttribute('href', '/users/3');
    expect(screen.getByRole('button', { name: 'Log out' })).toBeVisible();
  });

  test('sends credentials and Accept on every request', async () => {
    const screen = renderAt('/');
    await screen.findByText('3,456');
    const [, init] = fetchMock.mock.calls[0]!;
    expect(init?.credentials).toBe('include');
    expect(init?.headers).toMatchObject({ Accept: 'application/json' });
  });
});

async function fill(
  screen: ReturnType<typeof render>,
  values: Record<string, string>,
) {
  for (const [label, value] of Object.entries(values)) {
    const input = await screen.findByLabelText(label);
    fireEvent.input(input, { target: { value } });
  }
  flush();
}

describe('login', () => {
  test('shows an error for a wrong password', async () => {
    routes['POST /api/v2/bonsai/auth/login'] = () =>
      json(401, { error: 'unauthorized' });
    const screen = renderAt('/login');
    await fill(screen, { Username: 'cookiezi', Password: 'nope' });
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Incorrect username or password.',
    );
  });

  test('shows a rate limit message for 429', async () => {
    routes['POST /api/v2/bonsai/auth/login'] = () =>
      json(429, { error: 'too many requests' });
    const screen = renderAt('/login');
    await fill(screen, { Username: 'cookiezi', Password: 'pw' });
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Too many login attempts',
    );
  });

  test('logs in, posts JSON and shows the user in the header', async () => {
    let sent: unknown;
    routes['POST /api/v2/bonsai/auth/login'] = (init) => {
      sent = JSON.parse(String(init?.body));
      return json(200, cookiezi);
    };
    const screen = renderAt('/login');
    await fill(screen, { Username: 'cookiezi', Password: 'secret' });
    fireEvent.click(screen.getByRole('button', { name: 'Log in' }));
    expect(
      await screen.findByRole('link', { name: 'cookiezi' }),
    ).toHaveAttribute('href', '/users/3');
    expect(sent).toEqual({ username: 'cookiezi', password: 'secret' });
    expect(await screen.findByText('3,456')).toBeInTheDocument();
    expect(window.location.pathname).toBe('/');
  });
});

describe('register', () => {
  test('shows per-field errors from a 422 response', async () => {
    routes['POST /api/v2/bonsai/auth/register'] = () =>
      json(422, {
        form_error: {
          user: {
            username: ['This username is already taken.'],
            password: ['Password is too short.'],
          },
        },
      });
    const screen = renderAt('/register');
    await fill(screen, {
      Username: 'cookiezi',
      Email: 'player@example.com',
      Password: 'pw',
    });
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    expect(
      await screen.findByText('This username is already taken.'),
    ).toBeInTheDocument();
    expect(screen.getByText('Password is too short.')).toBeInTheDocument();
    expect(screen.getByLabelText('Username')).toHaveAttribute(
      'aria-invalid',
      'true',
    );
    await waitFor(() =>
      expect(screen.getByLabelText('Username')).toHaveAccessibleDescription(
        expect.stringContaining('This username is already taken.'),
      ),
    );
    expect(screen.getByLabelText('Email')).not.toHaveAttribute(
      'aria-invalid',
      'true',
    );
  });

  test('shows a rate limit message for 429', async () => {
    routes['POST /api/v2/bonsai/auth/register'] = () =>
      json(429, { error: 'too many requests' });
    const screen = renderAt('/register');
    await fill(screen, {
      Username: 'cookiezi',
      Email: 'player@example.com',
      Password: 'password',
    });
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Too many attempts',
    );
  });
});

describe('search', () => {
  test('lists players and beatmaps in tabs', async () => {
    let query: URLSearchParams | undefined;
    routes['GET /api/v2/search'] = (_init, url) => {
      query = url.searchParams;
      return json(200, {
        user: { data: [cookiezi], total: 1 },
        beatmapset: {
          data: [
            {
              id: 39804,
              artist: 'xi',
              title: 'FREEDOM DiVE',
              creator: 'Nakagawa-Kanon',
              status: 1,
              has_video: false,
              last_updated: '2012-01-01T00:00:00Z',
              covers: { cover: '', card: '', list: '', slimcover: '' },
              preview_url: '',
              favourite_count: 0,
              rating: null,
              beatmaps: [],
            },
          ],
          total: 1,
        },
      });
    };
    const screen = renderAt('/search?q=free');
    const tabs = await screen.findByRole('tablist', { name: 'Result type' });
    expect(query?.get('query')).toBe('free');
    expect(query?.get('mode')).toBe('all');

    const all = screen.getByRole('tabpanel');
    expect(within(all).getByText('cookiezi')).toBeInTheDocument();
    expect(within(all).getByText('xi – FREEDOM DiVE')).toBeInTheDocument();

    fireEvent.click(within(tabs).getByRole('tab', { name: /Beatmaps/ }));
    flush();
    const beatmaps = screen.getByRole('tabpanel');
    expect(within(beatmaps).getByRole('link')).toHaveAttribute(
      'href',
      '/beatmapsets/39804',
    );
    expect(within(beatmaps).queryByText('cookiezi')).not.toBeInTheDocument();
  });

  test('header search navigates to the search page', async () => {
    routes['GET /api/v2/search'] = () => json(200, {});
    const screen = renderAt('/');
    const box = await screen.findByRole('searchbox', {
      name: 'Search players and beatmaps',
    });
    fireEvent.input(box, { target: { value: 'hello world' } });
    fireEvent.submit(box.closest('form')!);
    expect(
      await screen.findByRole('heading', { name: 'Results for “hello world”' }),
    ).toBeInTheDocument();
    expect(window.location.search).toBe('?q=hello%20world');
  });
});

describe('logout', () => {
  test('clears the user and returns home', async () => {
    let loggedOut = false;
    routes['GET /api/v2/me'] = () =>
      loggedOut ? json(401, { error: 'unauthorized' }) : json(200, cookiezi);
    routes['POST /api/v2/bonsai/auth/logout'] = () => {
      loggedOut = true;
      return json(204);
    };
    const screen = renderAt('/does-not-exist');
    fireEvent.click(await screen.findByRole('button', { name: 'Log out' }));
    const header = screen.getByRole('banner');
    expect(
      await within(header).findByRole('link', { name: 'Log in' }),
    ).toBeInTheDocument();
    expect(within(header).queryByText('cookiezi')).not.toBeInTheDocument();
    expect(window.location.pathname).toBe('/');
  });

  test('shows an error and keeps the user when logout fails', async () => {
    routes['GET /api/v2/me'] = () => json(200, cookiezi);
    routes['POST /api/v2/bonsai/auth/logout'] = () =>
      json(500, { error: 'boom' });
    const screen = renderAt('/');
    fireEvent.click(await screen.findByRole('button', { name: 'Log out' }));
    const header = screen.getByRole('banner');
    expect(await within(header).findByRole('alert')).toHaveTextContent(
      'Could not log out: boom',
    );
    expect(within(header).getByRole('link', { name: 'cookiezi' })).toBeVisible();
  });
});

test('unknown paths render the 404 page', async () => {
  const screen = renderAt('/does-not-exist');
  expect(
    await screen.findByRole('heading', { name: 'Page not found' }),
  ).toBeInTheDocument();
});
