import type {
  AvatarResponse,
  BeatmapExtended,
  BeatmapScoreScope,
  BeatmapScores,
  BeatmapsetExtended,
  ChangePasswordRequest,
  CommentableType,
  CommentBundle,
  FavouriteAction,
  FavouriteStatus,
  LoginRequest,
  MatchesResponse,
  OnlineUsersResponse,
  RankingType,
  Rankings,
  RegisterRequest,
  RegistrationFieldErrors,
  Ruleset,
  RulesetVariant,
  Score,
  ScoreType,
  SearchMode,
  SearchResult,
  ServerStatus,
  UserExtended,
  UserRelation,
} from './types';

const BASE: string = import.meta.env.VITE_API_BASE ?? '';

export class ApiError extends Error {
  readonly status: number;
  readonly formError?: RegistrationFieldErrors;

  constructor(
    status: number,
    message: string,
    formError?: RegistrationFieldErrors,
  ) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.formError = formError;
  }
}

type Query = Record<
  string,
  string | number | boolean | readonly string[] | null | undefined
>;

function buildUrl(path: string, query?: Query): string {
  const params = new URLSearchParams();
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value === undefined || value === null || value === '') continue;
    if (Array.isArray(value)) {
      for (const item of value) params.append(key, item);
    } else {
      params.append(key, String(value));
    }
  }
  const search = params.toString();
  return `${BASE}${path}${search ? `?${search}` : ''}`;
}

async function readError(res: Response): Promise<ApiError> {
  let body: unknown;
  try {
    body = await res.json();
  } catch {
    body = undefined;
  }
  const record = (body ?? {}) as {
    error?: unknown;
    form_error?: { user?: RegistrationFieldErrors };
  };
  const formError = record.form_error?.user;
  const message =
    typeof record.error === 'string'
      ? record.error
      : res.statusText || `HTTP ${res.status}`;
  return new ApiError(res.status, message, formError);
}

async function request<T>(
  method: 'GET' | 'POST' | 'PUT' | 'DELETE',
  path: string,
  options: { query?: Query; body?: unknown } = {},
): Promise<T> {
  const init: RequestInit = {
    method,
    credentials: 'include',
    headers: { Accept: 'application/json' },
  };
  if (options.body !== undefined) {
    init.headers = {
      Accept: 'application/json',
      'Content-Type': 'application/json',
    };
    init.body = JSON.stringify(options.body);
  }
  return send<T>(buildUrl(path, options.query), init);
}

async function send<T>(url: string, init: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) throw await readError(res);
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

const seg = (value: string | number) => encodeURIComponent(String(value));

export function register(body: RegisterRequest): Promise<UserExtended> {
  return request('POST', '/api/v2/bonsai/auth/register', { body });
}

export function login(body: LoginRequest): Promise<UserExtended> {
  return request('POST', '/api/v2/bonsai/auth/login', { body });
}

export function logout(): Promise<void> {
  return request('POST', '/api/v2/bonsai/auth/logout');
}

export function getServerStatus(): Promise<ServerStatus> {
  return request('GET', '/api/v2/bonsai/status');
}

export function getMe(
  options: { mode?: Ruleset; variant?: RulesetVariant } = {},
): Promise<UserExtended> {
  const path = options.mode
    ? `/api/v2/me/${seg(options.mode)}`
    : '/api/v2/me';
  return request('GET', path, { query: { variant: options.variant } });
}

export function getRankings(
  mode: Ruleset,
  type: RankingType,
  options: {
    variant?: RulesetVariant;
    country?: string;
    page?: number;
    limit?: number;
  } = {},
): Promise<Rankings> {
  return request('GET', `/api/v2/rankings/${seg(mode)}/${seg(type)}`, {
    query: options,
  });
}

export function getUser(
  user: string | number,
  options: { mode?: Ruleset; variant?: RulesetVariant } = {},
): Promise<UserExtended> {
  const base = `/api/v2/users/${seg(user)}`;
  const path = options.mode ? `${base}/${seg(options.mode)}` : base;
  return request('GET', path, { query: { variant: options.variant } });
}

export function getUserScores(
  user: string | number,
  type: ScoreType,
  options: {
    mode?: Ruleset;
    variant?: RulesetVariant;
    include_fails?: boolean;
    limit?: number;
    offset?: number;
  } = {},
): Promise<Score[]> {
  return request('GET', `/api/v2/users/${seg(user)}/scores/${seg(type)}`, {
    query: options,
  });
}

export function getBeatmapset(id: number): Promise<BeatmapsetExtended> {
  return request('GET', `/api/v2/beatmapsets/${seg(id)}`);
}

export function getBeatmap(id: number): Promise<BeatmapExtended> {
  return request('GET', `/api/v2/beatmaps/${seg(id)}`);
}

export function getBeatmapScores(
  id: number,
  options: {
    mode?: Ruleset;
    variant?: RulesetVariant;
    mods?: readonly string[];
    country?: string;
    type?: BeatmapScoreScope;
    limit?: number;
    offset?: number;
  } = {},
): Promise<BeatmapScores> {
  return request('GET', `/api/v2/beatmaps/${seg(id)}/scores`, {
    query: options,
  });
}

export function getScore(id: number): Promise<Score> {
  return request('GET', `/api/v2/scores/${seg(id)}`);
}

export function replayDownloadUrl(id: number): string {
  return buildUrl(`/api/v2/scores/${seg(id)}/download`);
}

const OSU_BASE: string | undefined = import.meta.env.VITE_OSU_BASE;

export function beatmapsetDownloadUrl(id: number): string {
  const path = `/d/${seg(id)}`;
  if (OSU_BASE) return `${OSU_BASE}${path}`;
  if (import.meta.env.DEV || typeof location === 'undefined') return path;
  const host = location.hostname.replace(/^(www|api)\./, '');
  return `${location.protocol}//osu.${host}${path}`;
}

export function search(options: {
  query?: string;
  mode?: SearchMode;
  limit?: number;
}): Promise<SearchResult> {
  return request('GET', '/api/v2/search', { query: options });
}

export function uploadAvatar(file: File): Promise<AvatarResponse> {
  const form = new FormData();
  form.append('avatar', file);
  return send(buildUrl('/api/v2/bonsai/me/avatar'), {
    method: 'PUT',
    credentials: 'include',
    headers: { Accept: 'application/json' },
    body: form,
  });
}

export function deleteAvatar(): Promise<void> {
  return request('DELETE', '/api/v2/bonsai/me/avatar');
}

export function changePassword(body: ChangePasswordRequest): Promise<void> {
  return request('PUT', '/api/v2/bonsai/me/password', { body });
}

export function syncImpersonation(mode?: Ruleset): Promise<UserExtended> {
  return request('POST', '/api/v2/bonsai/me/impersonation/sync', {
    query: { mode },
  });
}

export function listFriends(): Promise<UserRelation[]> {
  return request('GET', '/api/v2/friends');
}

export function addFriend(target_id: number): Promise<UserRelation> {
  return request('POST', '/api/v2/friends', { body: { target_id } });
}

export function removeFriend(userId: number): Promise<void> {
  return request('DELETE', `/api/v2/friends/${seg(userId)}`);
}

export function getUserFavouriteBeatmapsets(
  user: string | number,
  options: { limit?: number; offset?: number } = {},
): Promise<BeatmapsetExtended[]> {
  return request('GET', `/api/v2/users/${seg(user)}/beatmapsets/favourite`, {
    query: options,
  });
}

export function toggleBeatmapsetFavourite(
  id: number,
  action: FavouriteAction,
): Promise<FavouriteStatus> {
  return request('POST', `/api/v2/beatmapsets/${seg(id)}/favourites`, {
    body: { action },
  });
}

export function listComments(options: {
  commentable_type: CommentableType;
  commentable_id: number;
  limit?: number;
  offset?: number;
}): Promise<CommentBundle> {
  return request('GET', '/api/v2/comments', { query: options });
}

export function createComment(body: {
  commentable_type: CommentableType;
  commentable_id: number;
  message: string;
}): Promise<CommentBundle> {
  return request('POST', '/api/v2/comments', { body });
}

export function listOnlineUsers(): Promise<OnlineUsersResponse> {
  return request('GET', '/api/v2/bonsai/online');
}

export function listMatches(): Promise<MatchesResponse> {
  return request('GET', '/api/v2/bonsai/matches');
}
