import { Show } from 'solid-js';
import { ApiError } from '../api/client';

export function isNotFound(error: unknown): boolean {
  return error instanceof ApiError && error.status === 404;
}

export function errorMessage(error: unknown): string {
  if (isNotFound(error)) return 'Not found.';
  return error instanceof Error ? error.message : String(error);
}

export function parseId(value: string | undefined): number | null {
  if (!value || !/^[1-9]\d*$/.test(value)) return null;
  const id = Number(value);
  return Number.isSafeInteger(id) ? id : null;
}

export function NotFound(props: { what: string }) {
  return (
    <div class="panel error-panel" role="alert">
      <h2>Not found</h2>
      <p>Could not find {props.what}.</p>
    </div>
  );
}

export function LoadError(props: {
  what: string;
  error: unknown;
  reset: () => void;
}) {
  return (
    <Show
      when={!isNotFound(props.error)}
      fallback={<NotFound what={props.what} />}
    >
      <div class="panel error-panel" role="alert">
        <p>
          Could not load {props.what}: {errorMessage(props.error)}
        </p>
        <button type="button" class="button" onClick={() => props.reset()}>
          Try again
        </button>
      </div>
    </Show>
  );
}
