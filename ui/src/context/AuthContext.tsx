import { useQuery, useQueryClient, type Query } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useEffect, useLayoutEffect, type ReactNode } from "react";
import { api, ApiError, setCSRFToken, type Session, type User } from "../lib/api";

interface AuthState {
  user: User | null;
  loading: boolean;
  error: Error | null;
  login: (email: string, password: string) => Promise<void>;
  /** Starts using a session the server has just created. */
  adopt: (session: Session) => Promise<void>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
  forget: () => void;
}
/** Whether a query belongs to the signed-in account. The app behind a sign-in request belongs to the browser. */
const isPrivate = (query: Query) => !["config", "session", "pending-app"].includes(String(query.queryKey[0]));
const AuthContext = createContext<AuthState | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const client = useQueryClient();
  const query = useQuery<Session | null>({
    queryKey: ["session"],
    queryFn: async () => {
      try { return await api.session(); }
      catch (error) { if (error instanceof ApiError && error.status === 401) return null; throw error; }
    },
    retry: false,
    staleTime: 0,
    refetchInterval: 60_000,
  });
  const forget = useCallback(() => {
    setCSRFToken(null);
    // Cancel in-flight private requests before removing cached data, so a
    // response from a previous account cannot repopulate another user's UI.
    void client.cancelQueries({ predicate: (q) => isPrivate(q) || q.queryKey[0] === "session" });
    client.removeQueries({ predicate: isPrivate });
    client.setQueryData(["session"], null);
  }, [client]);

  // Before the effects of any page, which may send a request at once.
  useLayoutEffect(() => { setCSRFToken(query.data?.csrfToken ?? null); }, [query.data]);
  useEffect(() => {
    if (query.data === null) {
      void client.cancelQueries({ predicate: isPrivate });
      client.removeQueries({ predicate: isPrivate });
    }
  }, [query.data, client]);
  useEffect(() => {
    window.addEventListener("session-expired", forget);
    return () => window.removeEventListener("session-expired", forget);
  }, [forget]);
  useEffect(() => {
    if (!query.data) return;
    const delay = Math.max(0, new Date(query.data.expiresAt).getTime() - Date.now());
    const timer = window.setTimeout(forget, Math.min(delay, 2_147_483_647));
    return () => clearTimeout(timer);
  }, [query.data, forget]);

  const adopt = async (session: Session) => {
    await client.cancelQueries({ predicate: (q) => isPrivate(q) || q.queryKey[0] === "session" });
    client.removeQueries({ predicate: isPrivate });
    setCSRFToken(session.csrfToken);
    client.setQueryData(["session"], session);
  };
  const login = async (email: string, password: string) => { await adopt(await api.login(email, password)); };
  const logout = async () => { const result = await api.prepareLogout(); if (result.continueTo) { window.location.assign(result.continueTo); return; } await api.logout(); forget(); };
  const refresh = async () => { await query.refetch(); };

  return <AuthContext.Provider value={{ user: query.data?.user ?? null, loading: query.isPending, error: query.error, login, adopt, logout, refresh, forget }}>{children}</AuthContext.Provider>;
}
export function useAuth() {
  const auth = useContext(AuthContext);
  if (!auth) throw new Error("useAuth must be used inside AuthProvider");
  return auth;
}
