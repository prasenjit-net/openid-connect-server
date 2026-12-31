import { Link } from "@tanstack/react-router";
import { useEffect } from "react";
import Badge from "../components/Badge";
import Pager from "../components/Pager";
import Seal from "../components/Seal";
import { useAuth } from "../context/AuthContext";
import { useUserSearch } from "../context/UserSearchContext";

export default function UsersPage() {
  const { user: currentUser } = useAuth();
  const { draft, setDraft, result, pending, error, search, goToPage, show } = useUserSearch();
  // Only on arrival: the list survives a visit to a user.
  useEffect(show, []); // eslint-disable-line react-hooks/exhaustive-deps
  const filtered = draft.q.trim() !== "" || draft.role !== "" || draft.status !== "";
  return <>
    <div className="flex flex-wrap items-end justify-between gap-4">
      <p className="text-ink-muted">Everyone who can sign in here.</p>
      <Link to="/users/new" className="btn btn-primary">Add user</Link>
    </div>
    <section className="card flex flex-col gap-4">
      <form onSubmit={(event) => { event.preventDefault(); search(); }} className="flex flex-wrap gap-3">
        <input className="input max-w-md min-w-48 flex-1" type="search" aria-label="Search users" placeholder="Name or email" maxLength={254} value={draft.q} onChange={(event) => setDraft({ ...draft, q: event.target.value })} />
        <select className="input w-auto" aria-label="Filter by role" value={draft.role} onChange={(event) => setDraft({ ...draft, role: event.target.value })}>
          <option value="">All roles</option><option value="user">User</option><option value="admin">Admin</option>
        </select>
        <select className="input w-auto" aria-label="Filter by status" value={draft.status} onChange={(event) => setDraft({ ...draft, status: event.target.value })}>
          <option value="">All statuses</option><option value="active">Active</option><option value="disabled">Disabled</option>
        </select>
      </form>
      {error && <p role="alert" className="text-sm text-err">{error}</p>}
      {!result && !error && <p role="status" className="py-10 text-center text-sm text-ink-muted">Loading users…</p>}
      {result && <>
        <div className="overflow-x-auto" aria-busy={pending}>
          <table className="table min-w-[520px]">
            <thead><tr><th>Person</th><th>Role</th><th>Status</th></tr></thead>
            <tbody>
              {result.users.map((user) => <tr key={user.id}>
                <td><div className="flex items-center gap-3"><Seal id={user.id} name={user.name} kind="person" size={38} /><div className="min-w-0"><Link to="/users/$userId" params={{ userId: user.id }} className="font-semibold [overflow-wrap:anywhere] hover:underline">{user.name}</Link>{user.id === currentUser?.id && <span className="ml-2 text-xs text-ink-faint">You</span>}<p className="text-sm break-all text-ink-muted">{user.email}</p></div></div></td>
                <td>{user.role === "admin" ? <strong className="font-semibold">Admin</strong> : "User"}</td>
                <td><Badge tone={user.active ? "ok" : "warn"}>{user.active ? "Active" : "Disabled"}</Badge></td>
              </tr>)}
              {result.users.length === 0 && <tr><td colSpan={3} className="py-10 text-center text-ink-muted">{filtered ? "No users match." : "No users yet."}</td></tr>}
            </tbody>
          </table>
        </div>
        <Pager page={result.page} pages={Math.ceil(result.total / 10)} total={result.total} noun={["user", "users"]} busy={pending} onPage={goToPage} />
      </>}
    </section>
  </>;
}
