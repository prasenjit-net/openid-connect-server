import { useQuery } from "@tanstack/react-query";
import { api } from "../lib/api";

/** The app that sent someone here to sign in, when the page they return to is its sign-in request. */
export function usePendingApp(redirect: string) {
  const url = new URL(redirect, window.location.origin);
  const tx = url.pathname === "/oidc/continue" ? url.searchParams.get("tx") : null;
  const query = useQuery({ queryKey: ["pending-app", tx], queryFn: () => api.pendingApp(tx!), enabled: !!tx, staleTime: Infinity, retry: false });
  return { app: query.data && { id: query.data.clientId, name: query.data.clientName }, loading: query.isLoading };
}
