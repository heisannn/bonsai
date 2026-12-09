import type {
  BeatmapExtended,
  BeatmapScoreScope,
  BeatmapScores,
  BeatmapsetExtended,
  LoginRequest,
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
  method: 'GET' | 'POST',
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
  const res = await fetch(buildUrl(path, options.query), init);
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

// .osz downloads are served by the osu.* subdomain the game client talks to.
export function beatmapsetDownloadUrl(id: number): string {
  if (OSU_BASE) return `${OSU_BASE}/d/${seg(id)}`;
  if (typeof location === 'undefined') return `/d/${seg(id)}`;
  const host = location.host.replace(/^(www|api)\./, '');
  return `${location.protocol}//osu.${host}/d/${seg(id)}`;
}

export function search(options: {
  query?: string;
  mode?: SearchMode;
  limit?: number;
}): Promise<SearchResult> {
  return request('GET', '/api/v2/search', { query: options });
}
