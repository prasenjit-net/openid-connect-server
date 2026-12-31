import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { api, type User } from "../lib/api";
import { browserName } from "../lib/browser";
import { timeAgo } from "../lib/format";
import type { SessionRecord } from "../lib/sessions";
import Badge from "./Badge";
import SessionDialog from "./SessionDialog";

const apps = (session: SessionRecord) => session.apps?.filter((app) => app.status === "active").map((app) => app.clientName || app.clientId).join(", ") || "No apps";

/** The browsers in which a person is signed in, and a way to sign them out of all. */
export default function OpenSessionsCard({ user }: { user: User }) {
  const { data, error, isPending } = useQuery({ queryKey: ["session-activity", true, { q: user.id, status: "active" }], queryFn: ({ signal }) => api.sessions(true, { q: user.id, status: "active" }, signal), refetchInterval: 15_000 });
  const [asking, setAsking] = useState(false);
  return <section className="card min-w-0" aria-labelledby="signed-in-with">
    <h2 id="signed-in-with" className="mb-3 font-semibold">Signed in with</h2>
    {isPending && <p role="status" className="text-ink-muted">Loading sessions…</p>}
    {error && <p role="alert" className="text-err">{error.message}</p>}
    {data?.total === 0 && <p className="text-ink-muted">Not signed in.</p>}
    {!!data?.total && <ul>{data.records.map((session) => <li key={session.id} className="border-t border-line">
      <Link to="/activity/sessions" search={{ q: session.id }} className="flex items-center gap-3 py-2.5 hover:bg-surface-2">
        <span className="min-w-0 flex-1"><span className="flex flex-wrap items-center gap-x-2.5 font-semibold">{browserName(session.device)}{session.current && <Badge tone="info">this browser</Badge>}</span><span className="block truncate text-sm text-ink-muted">{apps(session)}</span></span>
        <span className="text-sm whitespace-nowrap text-ink-muted">{timeAgo(new Date(session.lastSeenAt).getTime())}</span>
      </Link>
    </li>)}</ul>}
    {data && <div className="mt-3 flex flex-wrap items-center justify-between gap-3">
      <Link to="/activity/sessions" search={{ q: user.id }} className="link text-sm">{data.total > data.records.length ? `All ${data.total}, and sessions that have ended` : "Sessions that have ended"}</Link>
      {data.total > 0 && <button type="button" className="btn btn-secondary btn-sm" onClick={() => setAsking(true)}>Sign out everywhere</button>}
    </div>}
    {asking && <SessionDialog action={{ what: "person", userId: user.id, userName: user.name }} admin onClose={() => setAsking(false)} />}
  </section>;
}
