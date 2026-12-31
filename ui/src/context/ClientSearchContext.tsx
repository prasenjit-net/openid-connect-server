import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { useLocation } from "@tanstack/react-router";
import { useInstantSearch } from "../hooks/useInstantSearch";
import { api } from "../lib/api";
import type { ClientList, OIDCClient } from "../lib/clients";

export interface ClientFilters { q: string; }

function useClientList() {
  const [secret, setSecret] = useState<{ id: string; value: string } | null>(null);
  const { pathname } = useLocation();
  useEffect(() => { setSecret((current) => current && pathname !== `/clients/${current.id}` ? null : current); }, [pathname]);
  const { setResult, ...list } = useInstantSearch<ClientFilters, ClientList>({ q: "" }, (filters, page, signal) => api.clients({ ...filters, page }, signal), "Unable to search clients.");
  return {
    ...list, secret, setSecret,
    updateResult: (client: OIDCClient) => setResult((current) => current && {
      ...current, clients: current.clients.map((item) => item.client_id === client.client_id ? client : item),
    }),
    removeResult: (id: string) => setResult((current) => current?.clients.some((item) => item.client_id === id) ? {
      ...current, clients: current.clients.filter((item) => item.client_id !== id), total: Math.max(0, current.total - 1),
    } : current),
  };
}

const ClientSearchContext = createContext<ReturnType<typeof useClientList> | null>(null);

// This provider lives on the /clients parent route, so the filters and results
// survive detail/create navigation without remounting or refetching.
export function ClientSearchProvider({ children }: { children: ReactNode }) {
  return <ClientSearchContext.Provider value={useClientList()}>{children}</ClientSearchContext.Provider>;
}

export function useClientSearch() {
  const state = useContext(ClientSearchContext);
  if (!state) throw new Error("useClientSearch must be used inside ClientSearchProvider");
  return state;
}
