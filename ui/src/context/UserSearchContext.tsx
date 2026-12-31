import { createContext, useContext, type ReactNode } from "react";
import { useInstantSearch } from "../hooks/useInstantSearch";
import { api, type User, type UserList } from "../lib/api";

export interface UserFilters { q: string; role: string; status: string; }

function useUserList() {
  const { setResult, ...list } = useInstantSearch<UserFilters, UserList>({ q: "", role: "", status: "" }, (filters, page, signal) => api.users({ ...filters, page }, signal), "Unable to search users.");
  return {
    ...list,
    updateResult: (user: User) => setResult((current) => current && {
      ...current, users: current.users.map((item) => item.id === user.id ? user : item),
    }),
    removeResult: (id: string) => setResult((current) => current?.users.some((item) => item.id === id) ? {
      ...current, users: current.users.filter((item) => item.id !== id), total: Math.max(0, current.total - 1),
    } : current),
  };
}

const UserSearchContext = createContext<ReturnType<typeof useUserList> | null>(null);

// This provider lives on the /users parent route, so the filters and results
// survive detail/create navigation without remounting or refetching.
export function UserSearchProvider({ children }: { children: ReactNode }) {
  return <UserSearchContext.Provider value={useUserList()}>{children}</UserSearchContext.Provider>;
}

export function useUserSearch() {
  const state = useContext(UserSearchContext);
  if (!state) throw new Error("useUserSearch must be used inside UserSearchProvider");
  return state;
}
