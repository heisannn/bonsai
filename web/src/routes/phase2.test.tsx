import { cleanup, fireEvent, render, waitFor, within } from '@solidjs/testing-library';
import { flush } from 'solid-js';
import { afterEach, beforeEach, describe, expect, test, vi, type MockInstance } from 'vitest';
import type {
  BeatmapsetExtended,
  CommentBundle,
  UserCompact,
  UserExtended,
  UserRelation,
} from '../api/client.gen';
import App from '../App';

type Handler = (url: URL, init: RequestInit | undefined) => Response;

function json(status: number, body?: unknown): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

let routes: Record<string, Handler>;
const calls: { method: string; url: URL; init: RequestInit | undefined }[] = [];
const fetchMock = vi.fn(
  async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const url = new URL(String(input), 'http://localhost');
    const method = init?.method ?? 'GET';
    calls.push({ method, url, init });
    const handler = routes[`${method} ${url.pathname}`];
    return handler ? handler(url, init) : json(404, { error: 'not found' });
  },
);

function lastCall(method: string, pathname: string) {
  return calls.findLast(
    (call) => call.method === method && call.url.pathname === pathname,
  );
}

function bodyOf(method: string, pathname: string): unknown {
  return JSON.parse(String(lastCall(method, pathname)?.init?.body));
}

function renderAt(path: string) {
  window.history.pushState({}, '', path);
  return render(() => <App />);
}

function compactUser(id: number, username: string, extra: Partial<UserCompact> = {}): UserCompact {
  return {
    id,
    username,
    country_code: 'JP',
    avatar_url: `https://a.example.com/${id}`,
    is_online: false,
    is_restricted: false,
    is_supporter: false,
    privileges: 1,
    ...extra,
  };
}

const statistics = {
  pp: 1000,
  global_rank: 10,
  country_rank: 2,
  hit_accuracy: 97.5,
  play_count: 100,
  play_time: 3600,
  total_score: 1,
  ranked_score: 1,
  maximum_combo: 1,
  total_hits: 1,
  replays_watched_by_others: 0,
  grade_counts: { ssh: 0, ss: 0, sh: 0, s: 0, a: 0 },
};

function extended(user: UserCompact, extra: Partial<UserExtended> = {}): UserExtended {
  return {
    ...user,
    join_date: '2024-01-01T00:00:00Z',
    country: { code: user.country_code, name: 'Japan' },
    statistics,
    ...extra,
  };
}

const me = extended(compactUser(5, 'heisan', { is_online: true }));
const cookiezi = extended(compactUser(3, 'cookiezi', { country_code: 'KR', is_online: true }));
const impersonated = extended(compactUser(7, 'mrekk'), {
  bonsai_impersonation: {
    bancho_user_id: 7562902,
    bancho_rank: 1,
    synced_at: '2026-12-01T00:00:00Z',
  },
});

function relation(target: UserCompact, mutual: boolean): UserRelation {
  return { target_id: target.id, relation_type: 'friend', mutual, target };
}

const set: BeatmapsetExtended = {
  id: 39804,
  artist: 'xi',
  title: 'FREEDOM DiVE',
  creator: 'Nakagawa-Kanon',
  status: 1,
  has_video: false,
  last_updated: '2012-01-01T00:00:00Z',
  covers: { cover: '', card: '', list: '', slimcover: '' },
  preview_url: '',
  favourite_count: 41,
  rating: 9.5,
  beatmaps: [
    {
      id: 129891,
      beatmapset_id: 39804,
      checksum: 'c',
      version: 'FOUR DIMENSIONS',
      mode: 'osu',
      mode_int: 0,
      status: 1,
      difficulty_rating: 7.07,
      cs: 4,
      accuracy: 8,
      ar: 9,
      drain: 5,
      bpm: 222,
      total_length: 258,
      playcount: 1000,
      passcount: 100,
      last_updated: '2012-01-01T00:00:00Z',
    },
  ],
};

let warn: MockInstance<typeof console.warn>;
let error: MockInstance<typeof console.error>;

beforeEach(() => {
  routes = {
    'GET /api/v2/me': () => json(401, { error: 'unauthorized' }),
  };
  calls.length = 0;
  fetchMock.mockClear();
  vi.stubGlobal('fetch', fetchMock);
  warn = vi.spyOn(console, 'warn');
  error = vi.spyOn(console, 'error');
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  const diagnostics = [...warn.mock.calls, ...error.mock.calls].filter((args) =>
    /\[[A-Z_]{4,}\]/.test(String(args[0])),
  );
  warn.mockRestore();
  error.mockRestore();
  expect(diagnostics).toEqual([]);
});

describe('header and home', () => {
  test('links to online players and shows active matches', async () => {
    routes['GET /api/v2/bonsai/status'] = () =>
      json(200, {
        online_users: 12,
        registered_users: 3456,
        total_scores: 1234567,
        active_matches: 4321,
      });
    const screen = renderAt('/');
    expect(await screen.findByText('4,321')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Active matches' })).toHaveAttribute(
      'href',
      '/online?tab=matches',
    );
    expect(screen.getByRole('link', { name: 'Online now' })).toHaveAttribute(
      'href',
      '/online',
    );
    const nav = screen.getByRole('navigation', { name: 'Main' });
    expect(within(nav).getByRole('link', { name: 'Online' })).toHaveAttribute(
      'href',
      '/online',
    );
  });

  test('shows a settings link when logged in', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['GET /api/v2/bonsai/status'] = () =>
      json(200, { online_users: 1, registered_users: 1, total_scores: 1, active_matches: 0 });
    const screen = renderAt('/');
    const header = screen.getByRole('banner');
    expect(
      await within(header).findByRole('link', { name: 'Settings' }),
    ).toHaveAttribute('href', '/settings');
  });
});

describe('settings', () => {
  test('asks guests to log in', async () => {
    const screen = renderAt('/settings');
    expect(
      await screen.findByText(/need to be logged in/),
    ).toBeInTheDocument();
    const main = screen.getByRole('main');
    expect(within(main).getByRole('link', { name: 'Log in' })).toHaveAttribute(
      'href',
      '/login?next=%2Fsettings',
    );
  });

  test('uploads an avatar as multipart form data and refreshes the image', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['PUT /api/v2/bonsai/me/avatar'] = () =>
      json(200, { avatar_url: 'https://a.example.com/5' });
    const screen = renderAt('/settings');
    const preview = await screen.findByRole('img', { name: 'Current avatar' });
    expect(preview).toHaveAttribute('src', 'https://a.example.com/5');

    fireEvent.click(screen.getByRole('button', { name: 'Upload avatar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Choose an image to upload.');

    const file = new File(['png'], 'me.png', { type: 'image/png' });
    fireEvent.change(screen.getByLabelText('Image'), { target: { files: [file] } });
    fireEvent.click(screen.getByRole('button', { name: 'Upload avatar' }));
    expect(await screen.findByText('Avatar updated.')).toHaveAttribute(
      'role',
      'status',
    );

    const call = lastCall('PUT', '/api/v2/bonsai/me/avatar')!;
    expect(call.init?.credentials).toBe('include');
    expect(call.init?.headers).toEqual({ Accept: 'application/json' });
    const body = call.init?.body as FormData;
    expect(body).toBeInstanceOf(FormData);
    expect((body.get('avatar') as File).name).toBe('me.png');
    await waitFor(() =>
      expect(preview.getAttribute('src')).toMatch(/^https:\/\/a\.example\.com\/5\?v=\d+$/),
    );
  });

  test('removes the avatar and reports failures', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['DELETE /api/v2/bonsai/me/avatar'] = () => json(500, { error: 'boom' });
    const screen = renderAt('/settings');
    fireEvent.click(await screen.findByRole('button', { name: 'Remove avatar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Could not remove avatar: boom',
    );

    routes['DELETE /api/v2/bonsai/me/avatar'] = () => json(204);
    fireEvent.click(screen.getByRole('button', { name: 'Remove avatar' }));
    expect(await screen.findByText('Avatar removed.')).toHaveAttribute(
      'role',
      'status',
    );
    expect(screen.getByRole('img', { name: 'Current avatar' }).getAttribute('src')).toMatch(
      /\?v=\d+$/,
    );
  });

  async function fillPasswords(
    screen: ReturnType<typeof render>,
    values: { current: string; next: string; confirm: string },
  ) {
    fireEvent.input(await screen.findByLabelText('Current password'), {
      target: { value: values.current },
    });
    fireEvent.input(screen.getByLabelText('New password'), {
      target: { value: values.next },
    });
    fireEvent.input(screen.getByLabelText('Confirm new password'), {
      target: { value: values.confirm },
    });
    flush();
  }

  test('checks the confirmation before changing the password', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    const screen = renderAt('/settings');
    await fillPasswords(screen, { current: 'old', next: 'new-password', confirm: 'other' });
    fireEvent.click(screen.getByRole('button', { name: 'Change password' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'The new passwords do not match.',
    );
    expect(lastCall('PUT', '/api/v2/bonsai/me/password')).toBeUndefined();
  });

  test('changes the password, clears the form and mentions other sessions', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['PUT /api/v2/bonsai/me/password'] = () => json(204);
    const screen = renderAt('/settings');
    await fillPasswords(screen, { current: 'old', next: 'new-password', confirm: 'new-password' });
    fireEvent.click(screen.getByRole('button', { name: 'Change password' }));
    expect(
      await screen.findByText(/other sessions were signed out/),
    ).toHaveAttribute('role', 'status');
    expect(bodyOf('PUT', '/api/v2/bonsai/me/password')).toEqual({
      current_password: 'old',
      new_password: 'new-password',
    });
    expect(screen.getByLabelText('Current password')).toHaveValue('');
    expect(screen.getByLabelText('New password')).toHaveValue('');
  });

  test('shows a wrong current password', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['PUT /api/v2/bonsai/me/password'] = () =>
      json(422, { error: 'current password is incorrect' });
    const screen = renderAt('/settings');
    await fillPasswords(screen, { current: 'bad', next: 'new-password', confirm: 'new-password' });
    fireEvent.click(screen.getByRole('button', { name: 'Change password' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Your current password is incorrect.',
    );
  });

  test('impersonated accounts sync from Bancho instead of using a password', async () => {
    routes['GET /api/v2/me'] = () => json(200, impersonated);
    routes['POST /api/v2/bonsai/me/impersonation/sync'] = () =>
      json(
        200,
        extended(compactUser(7, 'mrekk-synced'), {
          bonsai_impersonation: {
            bancho_user_id: 7562902,
            bancho_rank: 1,
            synced_at: '2026-12-10T00:00:00Z',
          },
        }),
      );
    const screen = renderAt('/settings');
    expect(await screen.findByText(/does not use a\s+local password/)).toBeInTheDocument();
    expect(screen.queryByLabelText('Current password')).not.toBeInTheDocument();
    expect(screen.getByText('7562902')).toBeInTheDocument();
    expect(screen.getByText('Dec 1, 2026', { exact: false })).toBeInTheDocument();

    const rulesets = screen.getByRole('radiogroup', { name: 'Sync ruleset' });
    fireEvent.click(within(rulesets).getByRole('radio', { name: 'osu!mania' }));
    flush();
    fireEvent.click(screen.getByRole('button', { name: 'Sync from Bancho' }));
    expect(
      await screen.findByText('Synced osu!mania statistics from Bancho.'),
    ).toHaveAttribute('role', 'status');
    expect(
      lastCall('POST', '/api/v2/bonsai/me/impersonation/sync')?.url.searchParams.get('mode'),
    ).toBe('mania');
    const header = screen.getByRole('banner');
    expect(await within(header).findByText('mrekk-synced')).toBeInTheDocument();
    expect(screen.getByText('Dec 10, 2026', { exact: false })).toBeInTheDocument();
  });

  test('reports Bancho being unavailable', async () => {
    routes['GET /api/v2/me'] = () => json(200, impersonated);
    routes['POST /api/v2/bonsai/me/impersonation/sync'] = () =>
      json(503, { error: 'service unavailable' });
    const screen = renderAt('/settings');
    fireEvent.click(await screen.findByRole('button', { name: 'Sync from Bancho' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Bancho is unavailable right now.',
    );
  });
});

describe('profile social', () => {
  beforeEach(() => {
    routes['GET /api/v2/users/3/osu'] = () => json(200, cookiezi);
    routes['GET /api/v2/users/5/osu'] = () => json(200, me);
    for (const id of [3, 5]) {
      for (const type of ['best', 'firsts', 'recent']) {
        routes[`GET /api/v2/users/${id}/scores/${type}`] = () => json(200, []);
      }
    }
  });

  test('hides the friend button for guests', async () => {
    const screen = renderAt('/users/3');
    await screen.findByRole('heading', { name: 'cookiezi', level: 1 });
    expect(screen.queryByRole('button', { name: 'Add friend' })).not.toBeInTheDocument();
    expect(lastCall('GET', '/api/v2/friends')).toBeUndefined();
  });

  test('adds and removes a friend', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['GET /api/v2/friends'] = () => json(200, []);
    routes['POST /api/v2/friends'] = () => json(200, relation(cookiezi, true));
    routes['DELETE /api/v2/friends/3'] = () => json(204);
    const screen = renderAt('/users/3');

    fireEvent.click(await screen.findByRole('button', { name: 'Add friend' }));
    expect(
      await screen.findByRole('button', { name: 'Remove friend' }),
    ).toBeInTheDocument();
    expect(bodyOf('POST', '/api/v2/friends')).toEqual({ target_id: 3 });
    expect(screen.getByText('Mutual')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Remove friend' }));
    expect(await screen.findByRole('button', { name: 'Add friend' })).toBeInTheDocument();
    expect(lastCall('DELETE', '/api/v2/friends/3')).toBeDefined();
    expect(screen.queryByText('Mutual')).not.toBeInTheDocument();
    expect(calls.filter((call) => call.url.pathname === '/api/v2/friends' && call.method === 'GET')).toHaveLength(1);
  });

  test('starts from an existing friendship', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['GET /api/v2/friends'] = () => json(200, [relation(cookiezi, false)]);
    const screen = renderAt('/users/3');
    expect(
      await screen.findByRole('button', { name: 'Remove friend' }),
    ).toBeInTheDocument();
    expect(screen.queryByText('Mutual')).not.toBeInTheDocument();
  });

  test('lists favourite beatmaps with paging', async () => {
    const page = Array.from({ length: 20 }, (_, i) => ({ ...set, id: 1000 + i, title: `Map ${i}` }));
    routes['GET /api/v2/users/3/beatmapsets/favourite'] = (url) =>
      json(200, url.searchParams.get('offset') === '0' ? page : [set]);
    const screen = renderAt('/users/3');
    const tabs = await screen.findByRole('tablist', { name: 'Profile sections' });
    expect(within(tabs).queryByRole('tab', { name: 'Friends' })).not.toBeInTheDocument();
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Favourites' }));
    flush();
    expect(
      await screen.findByRole('link', { name: /xi – Map 0/ }),
    ).toHaveAttribute('href', '/beatmapsets/1000');
    expect(
      lastCall('GET', '/api/v2/users/3/beatmapsets/favourite')?.url.searchParams.get('limit'),
    ).toBe('20');

    fireEvent.click(screen.getByRole('button', { name: 'Next' }));
    expect(
      await screen.findByRole('link', { name: /xi – FREEDOM DiVE/ }),
    ).toHaveAttribute('href', '/beatmapsets/39804');
    expect(
      lastCall('GET', '/api/v2/users/3/beatmapsets/favourite')?.url.searchParams.get('offset'),
    ).toBe('20');
  });

  test('own profile lists friends and removes one', async () => {
    const peppy = compactUser(2, 'peppy', { is_online: true, country_code: 'AU' });
    const rafis = compactUser(4, 'rafis');
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['GET /api/v2/friends'] = () =>
      json(200, [relation(peppy, true), relation(rafis, false)]);
    routes['DELETE /api/v2/friends/2'] = () => json(204);
    const screen = renderAt('/users/5');
    await screen.findByRole('heading', { name: 'heisan', level: 1 });
    expect(screen.queryByRole('button', { name: 'Add friend' })).not.toBeInTheDocument();

    const tabs = screen.getByRole('tablist', { name: 'Profile sections' });
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Friends' }));
    flush();
    const list = await screen.findByRole('list', { name: 'Friends' });
    const rows = within(list).getAllByRole('listitem');
    expect(rows).toHaveLength(2);
    expect(within(rows[0]!).getByRole('link', { name: 'peppy' })).toHaveAttribute(
      'href',
      '/users/2',
    );
    expect(within(rows[0]!).getByText('Online')).toBeInTheDocument();
    expect(within(rows[0]!).getByText('Mutual')).toBeInTheDocument();
    expect(within(rows[1]!).getByText('Offline')).toBeInTheDocument();
    expect(within(rows[1]!).queryByText('Mutual')).not.toBeInTheDocument();

    fireEvent.click(within(rows[0]!).getByRole('button', { name: 'Remove peppy' }));
    expect(
      await screen.findByText('Removed peppy from your friends.'),
    ).toHaveAttribute('role', 'status');
    expect(within(list).queryByText('peppy')).not.toBeInTheDocument();
    expect(within(list).getAllByRole('listitem')).toHaveLength(1);
  });
});

describe('beatmapset social', () => {
  const author = compactUser(9, 'commenter');

  function bundle(messages: string[], extra: Partial<CommentBundle> = {}): CommentBundle {
    return {
      comments: messages.map((message, i) => ({
        id: 100 + i,
        user_id: author.id,
        commentable_type: 'beatmapset',
        commentable_id: set.id,
        message,
        created_at: '2026-12-09T12:00:00Z',
      })),
      users: [author],
      total: messages.length,
      has_more: false,
      ...extra,
    };
  }

  beforeEach(() => {
    routes['GET /api/v2/beatmapsets/39804'] = () => json(200, set);
    routes['GET /api/v2/beatmaps/129891/scores'] = () => json(200, { scores: [] });
    routes['GET /api/v2/comments'] = () => json(200, bundle(['first!']));
  });

  test('guests see comments, a login link and no favourite toggle', async () => {
    const screen = renderAt('/beatmapsets/39804');
    const section = await screen.findByRole('region', { name: 'Comments' });
    expect(await within(section).findByText('first!')).toBeInTheDocument();
    expect(within(section).getByRole('link', { name: 'commenter' })).toHaveAttribute(
      'href',
      '/users/9',
    );
    expect(within(section).getByRole('link', { name: 'Log in' })).toHaveAttribute(
      'href',
      '/login?next=%2Fbeatmapsets%2F39804',
    );
    expect(within(section).queryByRole('button', { name: 'Post comment' })).not.toBeInTheDocument();
    expect(screen.getByText('♥ 41 favourites')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Favourite/ })).not.toBeInTheDocument();

    const request = lastCall('GET', '/api/v2/comments')!.url.searchParams;
    expect(request.get('commentable_type')).toBe('beatmapset');
    expect(request.get('commentable_id')).toBe('39804');
    expect(request.get('limit')).toBe('20');
    expect(request.get('offset')).toBe('0');
  });

  test('toggles the favourite from the server response', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['POST /api/v2/beatmapsets/39804/favourites'] = (_url, init) => {
      const { action } = JSON.parse(String(init?.body)) as { action: string };
      return json(200, {
        favourite_count: action === 'favourite' ? 42 : 41,
        has_favourited: action === 'favourite',
      });
    };
    const screen = renderAt('/beatmapsets/39804');
    const button = await screen.findByRole('button', { name: /Favourite/ });
    expect(button).toHaveAttribute('aria-pressed', 'false');
    expect(button).toHaveTextContent('41');

    fireEvent.click(button);
    await waitFor(() => expect(button).toHaveAttribute('aria-pressed', 'true'));
    expect(button).toHaveTextContent('42');
    expect(bodyOf('POST', '/api/v2/beatmapsets/39804/favourites')).toEqual({
      action: 'favourite',
    });

    fireEvent.click(button);
    await waitFor(() => expect(button).toHaveAttribute('aria-pressed', 'false'));
    expect(button).toHaveTextContent('41');
    expect(bodyOf('POST', '/api/v2/beatmapsets/39804/favourites')).toEqual({
      action: 'unfavourite',
    });
  });

  test('starts pressed when already favourited', async () => {
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['GET /api/v2/beatmapsets/39804'] = () =>
      json(200, { ...set, has_favourited: true });
    const screen = renderAt('/beatmapsets/39804');
    expect(
      await screen.findByRole('button', { name: /Favourite/ }),
    ).toHaveAttribute('aria-pressed', 'true');
  });

  test('posts a comment and reloads the list', async () => {
    let posted = false;
    routes['GET /api/v2/me'] = () => json(200, me);
    routes['GET /api/v2/comments'] = () =>
      json(200, posted ? bundle(['nice map', 'first!']) : bundle(['first!']));
    routes['POST /api/v2/comments'] = () => {
      posted = true;
      return json(201, bundle(['nice map']));
    };
    const screen = renderAt('/beatmapsets/39804');
    const section = await screen.findByRole('region', { name: 'Comments' });
    await within(section).findByText('first!');

    fireEvent.click(within(section).getByRole('button', { name: 'Post comment' }));
    expect(await within(section).findByRole('alert')).toHaveTextContent(
      'Write a comment before posting.',
    );

    const box = within(section).getByLabelText('Your comment');
    fireEvent.input(box, { target: { value: '  nice map  ' } });
    flush();
    fireEvent.click(within(section).getByRole('button', { name: 'Post comment' }));
    expect(await within(section).findByText('nice map')).toBeInTheDocument();
    expect(bodyOf('POST', '/api/v2/comments')).toEqual({
      commentable_type: 'beatmapset',
      commentable_id: 39804,
      message: 'nice map',
    });
    await waitFor(() => expect(box).toHaveValue(''));
    expect(within(section).queryByRole('alert')).not.toBeInTheDocument();
  });

  test('restricted players cannot comment', async () => {
    routes['GET /api/v2/me'] = () => json(200, { ...me, is_restricted: true });
    const screen = renderAt('/beatmapsets/39804');
    const section = await screen.findByRole('region', { name: 'Comments' });
    expect(
      await within(section).findByText('Restricted accounts cannot post comments.'),
    ).toBeInTheDocument();
    expect(within(section).queryByLabelText('Your comment')).not.toBeInTheDocument();
  });

  test('pages through comments', async () => {
    routes['GET /api/v2/comments'] = (url) =>
      url.searchParams.get('offset') === '0'
        ? json(200, bundle(['newest'], { total: 25, has_more: true }))
        : json(200, bundle(['oldest'], { total: 25, has_more: false }));
    const screen = renderAt('/beatmapsets/39804');
    const section = await screen.findByRole('region', { name: 'Comments' });
    await within(section).findByText('newest');
    expect(within(section).getByText(/Page 1/)).toHaveTextContent('Page 1 of 2');
    fireEvent.click(within(section).getByRole('button', { name: 'Next' }));
    expect(await within(section).findByText('oldest')).toBeInTheDocument();
    expect(lastCall('GET', '/api/v2/comments')?.url.searchParams.get('offset')).toBe('20');
    expect(within(section).getByRole('button', { name: 'Next' })).toBeDisabled();
  });
});

describe('online', () => {
  beforeEach(() => {
    routes['GET /api/v2/bonsai/online'] = () =>
      json(200, {
        users: [
          {
            user: compactUser(3, 'cookiezi', { country_code: 'KR', is_online: true }),
            action: 'playing',
            info_text: 'xi - FREEDOM DiVE [FOUR DIMENSIONS]',
            mode: 'osu',
            map_id: 129891,
          },
        ],
        total: 1,
      });
    routes['GET /api/v2/bonsai/matches'] = () =>
      json(200, {
        matches: [
          {
            id: 1,
            name: 'chill lobby',
            in_progress: true,
            map_name: 'xi - FREEDOM DiVE',
            host_id: 3,
            host_name: 'cookiezi',
          },
          {
            id: 2,
            name: 'waiting room',
            in_progress: false,
            map_name: 'Camellia - Exit This Earth',
            host_id: 4,
            host_name: 'rafis',
          },
        ],
        total: 2,
      });
  });

  test('lists online players and refreshes', async () => {
    const screen = renderAt('/online');
    const list = await screen.findByRole('list', { name: 'Online players' });
    const row = within(list).getByRole('listitem');
    expect(within(row).getByRole('link', { name: 'cookiezi' })).toHaveAttribute(
      'href',
      '/users/3',
    );
    expect(within(row).getByText('KR')).toBeInTheDocument();
    expect(within(row).getByText('osu!')).toBeInTheDocument();
    expect(within(row).getByText('playing')).toBeInTheDocument();
    expect(
      within(row).getByText('xi - FREEDOM DiVE [FOUR DIMENSIONS]'),
    ).toBeInTheDocument();
    expect(screen.getByText(/player online/)).toHaveTextContent('1 player online');
    const nav = screen.getByRole('navigation', { name: 'Main' });
    expect(within(nav).getByRole('link', { name: 'Online' })).toHaveAttribute(
      'aria-current',
      'page',
    );

    routes['GET /api/v2/bonsai/online'] = () => json(200, { users: [], total: 0 });
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    expect(await screen.findByText('Nobody is online right now.')).toBeInTheDocument();
    expect(screen.getByText(/players online/)).toHaveTextContent('0 players online');
  });

  test('opens the matches tab from the query and lists lobbies', async () => {
    const screen = renderAt('/online?tab=matches');
    const tabs = await screen.findByRole('tablist', { name: 'Online view' });
    expect(within(tabs).getByRole('tab', { name: 'Matches' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    const list = await screen.findByRole('list', { name: 'Multiplayer lobbies' });
    const rows = within(list).getAllByRole('listitem');
    expect(within(rows[0]!).getByText('chill lobby')).toBeInTheDocument();
    expect(within(rows[0]!).getByText('In progress')).toBeInTheDocument();
    expect(within(rows[0]!).getByRole('link', { name: 'cookiezi' })).toHaveAttribute(
      'href',
      '/users/3',
    );
    expect(within(rows[1]!).getByText('Idle')).toBeInTheDocument();
    expect(within(rows[1]!).getByText('Camellia - Exit This Earth')).toBeInTheDocument();
    expect(screen.getByText(/lobbies/)).toHaveTextContent('2 lobbies');

    routes['GET /api/v2/bonsai/matches'] = () => json(200, { matches: [], total: 0 });
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    expect(await screen.findByText('No multiplayer lobbies are open.')).toBeInTheDocument();
  });

  test('switching tabs updates the URL', async () => {
    const screen = renderAt('/online');
    const tabs = await screen.findByRole('tablist', { name: 'Online view' });
    fireEvent.click(within(tabs).getByRole('tab', { name: 'Matches' }));
    flush();
    await waitFor(() => expect(window.location.search).toBe('?tab=matches'));
    expect(await screen.findByText('chill lobby')).toBeInTheDocument();

    fireEvent.click(within(tabs).getByRole('tab', { name: 'Players' }));
    flush();
    await waitFor(() => expect(window.location.search).toBe(''));
    expect(await screen.findByRole('list', { name: 'Online players' })).toBeInTheDocument();
  });

  test('shows a load error', async () => {
    routes['GET /api/v2/bonsai/online'] = () => json(500, { error: 'boom' });
    const screen = renderAt('/online');
    expect(await screen.findByText(/Could not load online players: boom/)).toBeInTheDocument();
  });
});
