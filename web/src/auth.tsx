import { createContext, createSignal, type ParentProps } from 'solid-js';
import { ApiError, getMe, logout as apiLogout } from './api/client';
import type { UserExtended } from './api/types';

export interface Auth {
  user: () => UserExtended | null;
  setUser: (user: UserExtended | null) => void;
  logout: () => Promise<void>;
}

export const AuthContext = createContext<Auth>();

export async function loadCurrentUser(): Promise<UserExtended | null> {
  try {
    return await getMe();
  } catch (error) {
    if (!(error instanceof ApiError && error.status === 401)) {
      console.error('Could not load the current user', error);
    }
    return null;
  }
}

export function AuthProvider(props: ParentProps) {
  const [user, setUser] = createSignal<UserExtended | null>(() =>
    loadCurrentUser(),
  );

  const auth: Auth = {
    user,
    setUser: (next) => setUser(() => next),
    logout: async () => {
      try {
        await apiLogout();
      } catch (error) {
        if (!(error instanceof ApiError && error.status === 401)) throw error;
      }
      setUser(() => null);
    },
  };

  return <AuthContext value={auth}>{props.children}</AuthContext>;
}
