import { Title } from '@solidjs/meta';
import { Button } from '@ui-sdk/solid/button';
import { Field, FieldDescription, FieldLabel } from '@ui-sdk/solid/field';
import { Input } from '@ui-sdk/solid/input';
import { createSignal, Show, useContext } from 'solid-js';
import {
  changePassword,
  deleteAvatar,
  type ImpersonationInfo,
  type Ruleset,
  syncImpersonation,
  uploadAvatar,
  type UserExtended,
} from '../api/client.gen';
import { ApiError } from '../api/http';
import { formatDateTime, rulesetLabel } from '../api/format';
import { AuthContext } from '../auth';
import { Choice } from '../components/Choice';
import { RULESETS } from '../components/ModeSelector';
import { actionErrorMessage, type Notice, NoticeLine } from '../components/Notice';

function withRevision(url: string): string {
  try {
    const next = new URL(url, location.href);
    next.searchParams.set('v', String(Date.now()));
    return next.href;
  } catch {
    return url;
  }
}

function avatarErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 413) return 'That image is too large.';
    if (error.status === 415)
      return 'That image format is not supported. Use PNG, JPEG or GIF.';
  }
  return actionErrorMessage(error);
}

function AvatarSection(props: { user: UserExtended }) {
  const auth = useContext(AuthContext);
  const [notice, setNotice] = createSignal<Notice>(null);
  let fileInput: HTMLInputElement | undefined;

  const upload = async () => {
    setNotice(null);
    const file = fileInput?.files?.[0];
    if (!file) {
      setNotice({ kind: 'error', text: 'Choose an image to upload.' });
      return;
    }
    try {
      const result = await uploadAvatar({ avatar: file });
      auth.setUser({ ...props.user, avatar_url: withRevision(result.avatar_url) });
      if (fileInput) fileInput.value = '';
      setNotice({ kind: 'status', text: 'Avatar updated.' });
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not upload avatar: ${avatarErrorMessage(error)}`,
      });
    }
  };

  const remove = async () => {
    setNotice(null);
    try {
      await deleteAvatar();
      auth.setUser({ ...props.user, avatar_url: withRevision(props.user.avatar_url) });
      setNotice({ kind: 'status', text: 'Avatar removed.' });
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not remove avatar: ${actionErrorMessage(error)}`,
      });
    }
  };

  return (
    <section class="panel settings-section" aria-labelledby="avatar-heading">
      <h2 id="avatar-heading">Avatar</h2>
      <div class="avatar-settings">
        <img
          class="avatar"
          src={props.user.avatar_url}
          alt="Current avatar"
          width="96"
          height="96"
        />
        <div class="form">
          <Field name="avatar">
            <FieldLabel>Image</FieldLabel>
            <Input
              ref={fileInput}
              type="file"
              accept="image/png,image/jpeg,image/gif"
            />
            <FieldDescription>PNG, JPEG or GIF.</FieldDescription>
          </Field>
          <div class="cta">
            <Button
              class="button button-primary"
              pendingAnnouncement="Uploading avatar"
              onClick={upload}
            >
              Upload avatar
            </Button>
            <Button
              class="button"
              pendingAnnouncement="Removing avatar"
              onClick={remove}
            >
              Remove avatar
            </Button>
          </div>
          <NoticeLine notice={notice()} />
        </div>
      </div>
    </section>
  );
}

function passwordErrorMessage(error: unknown): string {
  if (error instanceof ApiError && error.status === 422) {
    return error.message === 'current password is incorrect'
      ? 'Your current password is incorrect.'
      : error.message;
  }
  return actionErrorMessage(error);
}

function PasswordForm() {
  const [notice, setNotice] = createSignal<Notice>(null);
  const [pending, setPending] = createSignal(false);

  async function onSubmit(
    event: SubmitEvent & { currentTarget: HTMLFormElement },
  ) {
    event.preventDefault();
    if (pending()) return;
    const form = event.currentTarget;
    const data = new FormData(form);
    const current = String(data.get('current_password') ?? '');
    const next = String(data.get('new_password') ?? '');
    const confirm = String(data.get('confirm_password') ?? '');
    if (next !== confirm) {
      setNotice({ kind: 'error', text: 'The new passwords do not match.' });
      return;
    }
    setNotice(null);
    setPending(true);
    try {
      await changePassword({ current_password: current, new_password: next });
      form.reset();
      setNotice({
        kind: 'status',
        text: 'Password changed. Your other sessions were signed out.',
      });
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not change password: ${passwordErrorMessage(error)}`,
      });
    } finally {
      setPending(false);
    }
  }

  return (
    <form class="form settings-form" onSubmit={onSubmit}>
      <Field name="current_password">
        <FieldLabel>Current password</FieldLabel>
        <Input type="password" autocomplete="current-password" required />
      </Field>
      <Field name="new_password">
        <FieldLabel>New password</FieldLabel>
        <Input type="password" autocomplete="new-password" required />
      </Field>
      <Field name="confirm_password">
        <FieldLabel>Confirm new password</FieldLabel>
        <Input type="password" autocomplete="new-password" required />
      </Field>
      <NoticeLine notice={notice()} />
      <div>
        <Button
          type="submit"
          class="button button-primary"
          disabled={pending()}
          focusableWhenDisabled
        >
          {pending() ? 'Changing password…' : 'Change password'}
        </Button>
      </div>
    </form>
  );
}

function PasswordSection(props: { impersonated: boolean }) {
  return (
    <section class="panel settings-section" aria-labelledby="password-heading">
      <h2 id="password-heading">Password</h2>
      <Show
        when={!props.impersonated}
        fallback={
          <p class="muted">
            This account impersonates a Bancho player, so it does not use a
            local password.
          </p>
        }
      >
        <PasswordForm />
      </Show>
    </section>
  );
}

function syncErrorMessage(error: unknown): string {
  if (error instanceof ApiError && error.status === 503) {
    return 'Bancho is unavailable right now. Try again later.';
  }
  return actionErrorMessage(error);
}

function ImpersonationSection(props: { info: ImpersonationInfo }) {
  const auth = useContext(AuthContext);
  const [mode, setMode] = createSignal<Ruleset>('osu');
  const [notice, setNotice] = createSignal<Notice>(null);

  const sync = async () => {
    setNotice(null);
    const ruleset = mode();
    try {
      const updated = await syncImpersonation({ mode: ruleset });
      const current = auth.user();
      auth.setUser(
        current && ruleset !== 'osu'
          ? { ...updated, statistics: current.statistics }
          : updated,
      );
      setNotice({
        kind: 'status',
        text: `Synced ${rulesetLabel(ruleset)} statistics from Bancho.`,
      });
    } catch (error) {
      setNotice({
        kind: 'error',
        text: `Could not sync: ${syncErrorMessage(error)}`,
      });
    }
  };

  return (
    <section class="panel settings-section" aria-labelledby="sync-heading">
      <h2 id="sync-heading">Bancho sync</h2>
      <dl class="settings-facts">
        <div>
          <dt>Bancho user ID</dt>
          <dd class="num">{props.info.bancho_user_id}</dd>
        </div>
        <div>
          <dt>Last synced</dt>
          <dd>{formatDateTime(props.info.synced_at)}</dd>
        </div>
      </dl>
      <div class="toolbar">
        <Choice
          label="Sync ruleset"
          value={mode()}
          options={RULESETS.map((ruleset) => ({
            value: ruleset,
            label: rulesetLabel(ruleset),
          }))}
          onChange={setMode}
        />
        <Button
          class="button button-primary"
          pendingAnnouncement="Syncing from Bancho"
          onClick={sync}
        >
          Sync from Bancho
        </Button>
      </div>
      <NoticeLine notice={notice()} />
    </section>
  );
}

function LoginRequired() {
  return (
    <section class="panel auth-panel">
      <h1>Settings</h1>
      <p class="muted">You need to be logged in to change your account settings.</p>
      <a class="button button-primary" href="/login?next=%2Fsettings">
        Log in
      </a>
    </section>
  );
}

export default function Settings() {
  const auth = useContext(AuthContext);
  return (
    <div class="settings-page">
      <Title>Settings · bonsai</Title>
      <Show when={auth.user()} fallback={<LoginRequired />}>
        {(user) => (
          <>
            <h1>Settings</h1>
            <AvatarSection user={user()} />
            <PasswordSection impersonated={!!user().bonsai_impersonation} />
            <Show when={user().bonsai_impersonation}>
              {(info) => <ImpersonationSection info={info()} />}
            </Show>
          </>
        )}
      </Show>
    </div>
  );
}
