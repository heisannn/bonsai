import { createContext, createSignal, type ParentProps } from 'solid-js';
import { ApiError, getMe, logout as apiLogout } from './api/client';
import type { UserExtended } from './api/types';

export interface Auth {
  user: () => UserExtended | null;
  setUser: (user: UserExtended | null) => void;
  refreshUser: () => Promise<void>;
  logout: () => Promise<void>;
}

export const AuthContext = createContext<Auth>();

export async function loadCurrentUser(): Promise<UserExtended | null> {
  try {
    return await getMe();
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null;
    throw error;
  }
}

export function AuthProvider(props: ParentProps) {
  const [user, setUser] = createSignal<UserExtended | null>(() =>
    loadCurrentUser(),
  );

  const auth: Auth = {
    user,
    setUser: (next) => setUser(() => next),
    refreshUser: async () => {
      const next = await loadCurrentUser();
      setUser(() => next);
    },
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
