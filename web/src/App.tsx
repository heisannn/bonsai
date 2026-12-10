import { Title } from '@solidjs/meta';
import { useMatch, useNavigate } from '@solidjs/router';
import { Button } from '@ui-sdk/solid/button';
import { Input } from '@ui-sdk/solid/input';
import { createSignal, Errored, Loading, Show, useContext } from 'solid-js';
import { AuthContext, AuthProvider } from './auth';
import { Router } from './router';
import './App.css';

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function QuickSearch() {
  const navigate = useNavigate();
  return (
    <form
      class="quick-search"
      role="search"
      onSubmit={(event) => {
        event.preventDefault();
        const q = String(new FormData(event.currentTarget).get('q') ?? '').trim();
        navigate(q ? `/search?q=${encodeURIComponent(q)}` : '/search');
      }}
    >
      <Input
        name="q"
        type="search"
        aria-label="Search players and beatmaps"
        placeholder="Search players, beatmaps…"
        autocomplete="off"
      />
    </form>
  );
}

function GuestControls() {
  return (
    <>
      <a class="button button-ghost" href="/login">
        Log in
      </a>
      <a class="button button-primary" href="/register">
        Register
      </a>
    </>
  );
}

function AuthControls() {
  const auth = useContext(AuthContext);
  const navigate = useNavigate();
  const [logoutError, setLogoutError] = createSignal<string | null>(null);
  return (
    <Show when={auth.user()} fallback={<GuestControls />}>
      {(user) => (
        <>
          <a class="me" href={`/users/${user().id}`}>
            <img
              class="avatar"
              src={user().avatar_url}
              alt=""
              width="28"
              height="28"
            />
            <span>{user().username}</span>
          </a>
          <a class="button button-ghost" href="/settings">
            Settings
          </a>
          <Button
            class="button button-ghost"
            pendingAnnouncement="Logging out"
            onClick={() => {
              setLogoutError(null);
              return auth.logout().then(
                () => navigate('/'),
                (error: unknown) =>
                  setLogoutError(`Could not log out: ${errorMessage(error)}`),
              );
            }}
          >
            Log out
          </Button>
          <Show when={logoutError()}>
            {(message) => (
              <span class="form-error" role="alert">
                {message()}
              </span>
            )}
          </Show>
        </>
      )}
    </Show>
  );
}

function Header() {
  const rankings = useMatch(() => '/rankings/*');
  const online = useMatch(() => '/online');
  return (
    <header class="site-header">
      <div class="header-inner">
        <a class="brand" href="/">
          <svg
            class="brand-mark"
            viewBox="0 0 24 24"
            aria-hidden="true"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M12 21v-7" />
            <path d="M12 14c-3 0-5-1.5-5-4 2 0 4 .5 5 2 1-1.5 3-2 5-2 0 2.5-2 4-5 4Z" />
            <path d="M7 10c-2.2 0-4-1.3-4-3.5C5 6.5 6.5 7.2 7 8.5" />
            <path d="M17 10c2.2 0 4-1.3 4-3.5-2 0-3.5.7-4 2" />
            <path d="M6 21h12" />
          </svg>
          <span>bonsai</span>
        </a>
        <nav class="main-nav" aria-label="Main">
          <a href="/rankings" aria-current={rankings() ? 'page' : undefined}>
            Rankings
          </a>
          <a href="/online" aria-current={online() ? 'page' : undefined}>
            Online
          </a>
        </nav>
        <QuickSearch />
        <div class="auth-controls">
          <Errored fallback={<GuestControls />}>
            <Loading fallback={<span class="auth-placeholder" />}>
              <AuthControls />
            </Loading>
          </Errored>
        </div>
      </div>
    </header>
  );
}

export default function App() {
  return (
    <Router>
      {(props) => (
        <AuthProvider>
          <Title>bonsai</Title>
          <div class="shell">
            <Header />
            <main class="main">
              <Errored
                fallback={(error, reset) => (
                  <section class="panel error-panel" role="alert">
                    <h1>Something went wrong</h1>
                    <p>{errorMessage(error())}</p>
                    <button type="button" class="button" onClick={reset}>
                      Try again
                    </button>
                  </section>
                )}
              >
                <Loading fallback={<p class="loading">Loading…</p>}>
                  {props.children}
                </Loading>
              </Errored>
            </main>
            <footer class="site-footer">
              <p>bonsai — a private server for osu! stable.</p>
            </footer>
          </div>
        </AuthProvider>
      )}
    </Router>
  );
}
