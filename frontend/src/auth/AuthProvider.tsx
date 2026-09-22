import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

import { createApiClient, type ApiClient } from "../api/client";
import type { User } from "../types/api";
import {
  clearSession,
  getAccessToken,
  getRefreshToken,
  setAccessToken,
  setRefreshToken,
} from "./session";

type AuthState = {
  user: User | null;
  ready: boolean;
  client: ApiClient;
  signIn: (email: string, password: string) => Promise<User>;
  updatePassword: (email: string, oldPassword: string, newPassword: string) => Promise<User>;
  resetPassword: (token: string, newPassword: string) => Promise<User>;
  signOut: () => Promise<void>;
};

const AuthContext = createContext<AuthState | null>(null);

const store = {
  getAccess: getAccessToken,
  setAccess: setAccessToken,
  getRefresh: getRefreshToken,
  setRefresh: setRefreshToken,
  clear: clearSession,
};

export function AuthProvider({ children }: { children: ReactNode }) {
  const client = useMemo(() => createApiClient(store), []);
  const [user, setUser] = useState<User | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    let cancelled = false;

    async function boot() {
      if (!getRefreshToken()) {
        if (!cancelled) {
          setReady(true);
        }
        return;
      }
      try {
        const me = await client.me();
        if (!cancelled) {
          setUser(me);
        }
      } catch {
        store.clear();
      } finally {
        if (!cancelled) {
          setReady(true);
        }
      }
    }

    void boot();
    return () => {
      cancelled = true;
    };
  }, [client]);

  const value = useMemo<AuthState>(
    () => ({
      user,
      ready,
      client,
      async signIn(email, password) {
        const session = await client.login(email, password);
        setUser(session.user);
        return session.user;
      },
      async updatePassword(email, oldPassword, newPassword) {
        const session = await client.changePassword(email, oldPassword, newPassword);
        setUser(session.user);
        return session.user;
      },
      async resetPassword(token, newPassword) {
        const session = await client.resetPassword(token, newPassword);
        setUser(session.user);
        return session.user;
      },
      async signOut() {
        await client.logout();
        setUser(null);
      },
    }),
    [client, ready, user],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthState {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used within AuthProvider");
  }
  return ctx;
}
