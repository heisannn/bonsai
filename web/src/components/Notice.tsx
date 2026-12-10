import { Show } from 'solid-js';
import { ApiError } from '../api/client';

export type Notice = { kind: 'status' | 'error'; text: string } | null;

export function actionErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) return 'Your session has expired. Log in again.';
    if (error.status === 429)
      return 'Too many attempts. Wait a moment and try again.';
    return error.message;
  }
  return 'Could not reach the server. Check your connection and try again.';
}

export function NoticeLine(props: { notice: Notice }) {
  const statusText = () =>
    props.notice?.kind === 'status' ? props.notice.text : '';
  const errorText = () =>
    props.notice?.kind === 'error' ? props.notice.text : null;
  return (
    <>
      <p class="form-status" role="status">
        {statusText()}
      </p>
      <Show when={errorText()}>
        {(text) => (
          <p class="form-error" role="alert">
            {text()}
          </p>
        )}
      </Show>
    </>
  );
}
