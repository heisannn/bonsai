import {
  getDownloadScoreReplayUrl,
  type RegistrationErrorResponse,
} from './client.gen';

const BASE: string = import.meta.env.VITE_API_BASE ?? '';
const OSU_BASE: string | undefined = import.meta.env.VITE_OSU_BASE;

export type RegistrationFieldErrors =
  RegistrationErrorResponse['form_error']['user'];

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

export async function apiFetch<T>(
  url: string,
  options?: RequestInit,
): Promise<T> {
  const res = await fetch(`${BASE}${url}`, {
    ...options,
    credentials: 'include',
    // FormData bodies arrive without a Content-Type; adding one here would drop the multipart boundary.
    headers: {
      Accept: 'application/json',
      ...Object.fromEntries(new Headers(options?.headers)),
    },
  });
  if (!res.ok) throw await readError(res);
  if (res.status === 204) return undefined as T;
  const contentType = res.headers.get('content-type') ?? '';
  if (contentType && !contentType.includes('json')) {
    return (await res.blob()) as T;
  }
  return (await res.json()) as T;
}

export function replayDownloadUrl(id: number): string {
  return `${BASE}${getDownloadScoreReplayUrl(id)}`;
}

export function beatmapsetDownloadUrl(id: number): string {
  const path = `/d/${id}`;
  if (OSU_BASE) return `${OSU_BASE}${path}`;
  if (import.meta.env.DEV || typeof location === 'undefined') return path;
  const host = location.hostname.replace(/^(www|api)\./, '');
  return `${location.protocol}//osu.${host}${path}`;
}
