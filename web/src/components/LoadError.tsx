import { ApiError } from '../api/client';

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError && error.status === 404) return 'Not found.';
  return error instanceof Error ? error.message : String(error);
}

export function LoadError(props: {
  what: string;
  error: unknown;
  reset: () => void;
}) {
  return (
    <div class="panel error-panel" role="alert">
      <p>
        Could not load {props.what}: {errorMessage(props.error)}
      </p>
      <button type="button" class="button" onClick={() => props.reset()}>
        Try again
      </button>
    </div>
  );
}
