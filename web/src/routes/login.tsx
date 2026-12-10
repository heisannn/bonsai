import { Title } from '@solidjs/meta';
import { useNavigate, useSearchParams } from '@solidjs/router';
import { Button } from '@ui-sdk/solid/button';
import { Field, FieldLabel } from '@ui-sdk/solid/field';
import { Input } from '@ui-sdk/solid/input';
import { createSignal, Show, useContext } from 'solid-js';
import { loginWebAccount } from '../api/client.gen';
import { ApiError } from '../api/http';
import { AuthContext } from '../auth';

function safeRedirect(next: string | undefined): string {
  if (!next || !next.startsWith('/')) return '/';
  try {
    const url = new URL(next, location.origin);
    if (url.origin !== location.origin) return '/';
    return url.pathname + url.search + url.hash;
  } catch {
    return '/';
  }
}

function loginErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) return 'Incorrect username or password.';
    if (error.status === 429)
      return 'Too many login attempts. Wait a moment and try again.';
    return error.message;
  }
  return 'Could not reach the server. Check your connection and try again.';
}

export default function Login() {
  const auth = useContext(AuthContext);
  const navigate = useNavigate();
  const [searchParams] = useSearchParams<{ next: string }>();
  const [error, setError] = createSignal<string | null>(null);
  const [pending, setPending] = createSignal(false);

  async function onSubmit(
    event: SubmitEvent & { currentTarget: HTMLFormElement },
  ) {
    event.preventDefault();
    if (pending()) return;
    const data = new FormData(event.currentTarget);
    setPending(true);
    setError(null);
    try {
      const user = await loginWebAccount({
        username: String(data.get('username') ?? ''),
        password: String(data.get('password') ?? ''),
      });
      auth.setUser(user);
      navigate(safeRedirect(searchParams.next));
    } catch (err) {
      setError(loginErrorMessage(err));
    } finally {
      setPending(false);
    }
  }

  return (
    <section class="panel auth-panel">
      <Title>Log in · bonsai</Title>
      <h1>Log in</h1>
      <p class="muted">Use the same username and password as in-game.</p>
      <form class="form" onSubmit={onSubmit}>
        <Field name="username">
          <FieldLabel>Username</FieldLabel>
          <Input autocomplete="username" required />
        </Field>
        <Field name="password">
          <FieldLabel>Password</FieldLabel>
          <Input type="password" autocomplete="current-password" required />
        </Field>
        <Show when={error()}>
          {(message) => (
            <p class="form-error" role="alert">
              {message()}
            </p>
          )}
        </Show>
        <Button
          type="submit"
          class="button button-primary button-block"
          disabled={pending()}
          focusableWhenDisabled
        >
          {pending() ? 'Logging in…' : 'Log in'}
        </Button>
      </form>
      <p class="muted">
        New here? <a href="/register">Create an account</a>
      </p>
    </section>
  );
}
