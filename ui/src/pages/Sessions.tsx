import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useState } from "react";
import Pager from "../components/Pager";
import SessionCard from "../components/SessionCard";
import SessionDialog, { type SessionAction } from "../components/SessionDialog";
import { useToast } from "../context/ToastContext";
import { useSearchBox } from "../hooks/useSearchBox";
import { api } from "../lib/api";
import { toSearch } from "../lib/filters";
import { sessionFilters, type LogoutNotice } from "../lib/sessions";

/** The browsers in which people signed in. Administrators see everyone's, and everyone their own. */
export default function SessionsPage({ admin = false }: { admin?: boolean }) {
  const { q = "", status = "", page = 1 } = useSearch({ strict: false });
  const filters = { q, status, page };
  const navigate = useNavigate();
  const go = (next: Partial<typeof filters>, replace = false) => void navigate({ to: admin ? "/activity/sessions" : "/sessions", search: toSearch({ ...filters, page: 1, ...next }), replace, resetScroll: false });
  const searchBox = useSearchBox(q, (q) => go({ q }, true));
  const [action, setAction] = useState<SessionAction>();
  const cache = useQueryClient(), { push } = useToast();
  const query = useQuery({ queryKey: ["session-activity", admin, filters], queryFn: ({ signal }) => api.sessions(admin, filters, signal), refetchInterval: action ? false : 15_000, placeholderData: keepPreviousData });
  const retry = useMutation({
    mutationFn: (notice: LogoutNotice) => api.endSession("logout-events", notice.id, true),
    onSuccess: () => push("success", "Telling the app again."),
    onError: (error) => push("error", error.message),
    onSettled: () => cache.invalidateQueries({ queryKey: ["session-activity"] }),
  });
  const { data } = query;
  return <div className="flex flex-col gap-5">
    <p className="max-w-prose text-ink-muted">{admin ? "Each browser in which someone signed in, the apps they used it for, and whether each app was told about the sign-out." : "Each browser in which you signed in, the apps you used it for, and whether each app was told when you signed out."} This server cannot see a sign-out that happens only in an app. Sessions that ended stay here for 30 days.</p>
    {!admin && <div className="flex flex-wrap gap-2">
      <button type="button" className="btn btn-secondary" onClick={() => setAction({ what: "others" })}>Sign out other browsers</button>
      <button type="button" className="btn btn-secondary" onClick={() => setAction({ what: "everywhere" })}>Sign out everywhere</button>
    </div>}
    <div className="flex flex-wrap gap-3">
      <input className="input max-w-sm min-w-56 flex-1" type="search" aria-label="Search sessions" placeholder={admin ? "Person, app, browser or IP address" : "App or browser"} maxLength={254} {...searchBox} />
      <select className="input w-auto" aria-label="State" value={status} onChange={(event) => go({ status: event.target.value })}>
        <option value="">All sessions</option>
        {Object.entries(sessionFilters).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
    </div>
    {query.isPending && <p role="status" className="text-ink-muted">Loading sessions…</p>}
    {query.error && <p role="alert" className="text-err">{query.error.message}</p>}
    {data?.records.length === 0 && <p className="py-4 text-ink-muted">{q || status ? "Nothing matches." : "Nobody has signed in yet."}{admin && q && <> The <Link to="/audit" search={{ q }} className="link">audit log</Link> goes back further.</>}</p>}
    {!!data?.records.length && <ul aria-label="Sessions" aria-busy={query.isFetching} className="border-b border-line">{data.records.map((session) => <SessionCard key={session.id} session={session} admin={admin} onAction={setAction} onRetry={retry.mutate} />)}</ul>}
    {data && data.total > 0 && <Pager page={data.page} pages={Math.ceil(data.total / data.pageSize)} total={data.total} noun={["session", "sessions"]} busy={query.isFetching} onPage={(page) => go({ page })} />}
    {action && <SessionDialog action={action} admin={admin} onClose={() => setAction(undefined)} />}
  </div>;
}
