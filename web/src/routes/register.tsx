import { Title } from '@solidjs/meta';
import { useNavigate } from '@solidjs/router';
import { Button } from '@ui-sdk/solid/button';
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@ui-sdk/solid/field';
import { Input } from '@ui-sdk/solid/input';
import { createSignal, Show, useContext } from 'solid-js';
import { registerWebAccount } from '../api/client.gen';
import { ApiError, type RegistrationFieldErrors } from '../api/http';
import { AuthContext } from '../auth';

type FieldName = keyof RegistrationFieldErrors;

function registerErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 429)
      return 'Too many attempts. Wait a moment and try again.';
    return error.message;
  }
  return 'Could not reach the server. Check your connection and try again.';
}

export default function Register() {
  const auth = useContext(AuthContext);
  const navigate = useNavigate();
  const [fieldErrors, setFieldErrors] = createSignal<RegistrationFieldErrors>(
    {},
  );
  const [error, setError] = createSignal<string | null>(null);
  const [pending, setPending] = createSignal(false);

  const messages = (name: FieldName) => fieldErrors()[name]?.join(' ');
  const clear = (name: FieldName) => {
    if (fieldErrors()[name]) {
      setFieldErrors((prev) => ({ ...prev, [name]: undefined }));
    }
  };

  async function onSubmit(
    event: SubmitEvent & { currentTarget: HTMLFormElement },
  ) {
    event.preventDefault();
    if (pending()) return;
    const data = new FormData(event.currentTarget);
    setPending(true);
    setError(null);
    setFieldErrors({});
    try {
      const user = await registerWebAccount({
        username: String(data.get('username') ?? ''),
        user_email: String(data.get('user_email') ?? ''),
        password: String(data.get('password') ?? ''),
      });
      auth.setUser(user);
      navigate('/');
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && err.formError) {
        setFieldErrors(err.formError);
      } else {
        setError(registerErrorMessage(err));
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <section class="panel auth-panel">
      <Title>Register · bonsai</Title>
      <h1>Create an account</h1>
      <p class="muted">
        You can log in to osu! with this account right away.
      </p>
      <form class="form" onSubmit={onSubmit}>
        <Field name="username" invalid={messages('username') ? true : undefined}>
          <FieldLabel>Username</FieldLabel>
          <Input
            autocomplete="username"
            required
            onValueChange={() => clear('username')}
          />
          <FieldDescription>Shown on rankings and in-game.</FieldDescription>
          <FieldError match="valueMissing">Enter a username.</FieldError>
          <Show when={messages('username')}>
            {(message) => <FieldError match>{message()}</FieldError>}
          </Show>
        </Field>
        <Field
          name="user_email"
          invalid={messages('user_email') ? true : undefined}
        >
          <FieldLabel>Email</FieldLabel>
          <Input
            type="email"
            autocomplete="email"
            required
            onValueChange={() => clear('user_email')}
          />
          <FieldError match="valueMissing">Enter your email address.</FieldError>
          <FieldError match="typeMismatch">
            Enter an email address like player@example.com.
          </FieldError>
          <Show when={messages('user_email')}>
            {(message) => <FieldError match>{message()}</FieldError>}
          </Show>
        </Field>
        <Field name="password" invalid={messages('password') ? true : undefined}>
          <FieldLabel>Password</FieldLabel>
          <Input
            type="password"
            autocomplete="new-password"
            required
            onValueChange={() => clear('password')}
          />
          <FieldError match="valueMissing">Enter a password.</FieldError>
          <Show when={messages('password')}>
            {(message) => <FieldError match>{message()}</FieldError>}
          </Show>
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
          {pending() ? 'Creating account…' : 'Create account'}
        </Button>
      </form>
      <p class="muted">
        Already have an account? <a href="/login">Log in</a>
      </p>
    </section>
  );
}
