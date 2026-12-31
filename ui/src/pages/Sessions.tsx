import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import SessionEnd from "../components/SessionEnd";
import { useSearchBox } from "../hooks/useSearchBox";
import { api } from "../lib/api";
import { browserName } from "../lib/browser";
import { toSearch } from "../lib/filters";
import { channelLabels, noticeErrors, noticeLabels, noticeText, sessionKinds, sessionLabels, type SessionKind, type SessionRecord } from "../lib/sessions";
import { useNavigate, useSearch } from "@tanstack/react-router";
import { useAuth } from "../context/AuthContext";

const stamp = (value: string) => !value || value.startsWith("0001-") ? "—" : new Date(value).toLocaleString();
/** The status of a session is plain already. The status of a logout event says how telling the app went. */
const noticeWord = (status: string, kind: SessionKind) => kind === "logout-events" ? noticeLabels[status] ?? status : status;
const answer = ({errorCode, httpStatus}: {errorCode?: string; httpStatus?: number}) => `${errorCode ? noticeErrors[errorCode] ?? errorCode : "The app confirmed"}${errorCode && httpStatus ? ` (HTTP ${httpStatus})` : ""}`;
const title = (row: SessionRecord) => row.clientName || row.clientId || (row.kind === "logout-events" ? "This server" : row.userName || "Deleted user");
/** For administrators, each kind of record has its own page. People see their own in one page. */
export default function SessionsPage({kind: only, admin = false}: {kind?: SessionKind; admin?: boolean}) {
 const search = useSearch({strict: false});
 const kind = only ?? search.kind ?? "op-sessions";
 const filters = {q: search.q ?? "", status: search.status ?? "", page: search.page ?? 1};
 const [selected, setSelected] = useState<{record?: SessionRecord; scope?: string; revoke?: boolean; userId?: string} | null>(null);
 const [password, setPassword] = useState(""); const [offline, setOffline] = useState(false);
 const dialog = useRef<HTMLDialogElement>(null); const cache = useQueryClient(); const auth = useAuth(); const navigate = useNavigate();
 const [message, setMessage] = useState("");
 const show = (next: Partial<typeof filters>, to = kind, replace = false) => {
  const options = {search: toSearch({...filters, page: 1, ...next}), replace, resetScroll: false};
  void (admin ? navigate({...options, to: `/activity/${to}`}) : navigate({...options, to: "/sessions", search: {...options.search, kind: to}}));
 };
 const searchBox = useSearchBox(filters.q, q => show({q}, kind, true));
 const query = useQuery({queryKey: ["session-activity", admin, kind, filters], queryFn: ({signal}) => api.sessionActivity(kind, admin, filters, signal), refetchInterval: selected ? false : 15_000});
 useEffect(() => { if (selected) dialog.current?.showModal(); else dialog.current?.close(); }, [selected]);
 const mutation = useMutation({mutationFn: async () => {
  if (selected?.userId) return api.endUserSessions(selected.userId, password, offline);
  if (selected?.revoke && selected.record?.clientId) return api.revokeAppAccess(selected.record.clientId, password);
  return api.endSession(kind, selected?.record?.id ?? "", admin, {scope: selected?.scope, password, revokeOffline: offline});
 }, onSuccess: async result => {
  const endsCurrent = kind === "op-sessions" && (selected?.record?.current || selected?.scope === "all" || selected?.userId === auth.user?.id);
  setSelected(null);setPassword("");setOffline(false);
  if (result.continueTo) { auth.forget(); window.location.assign(result.continueTo); return; }
  if (endsCurrent) { auth.forget(); return; }
  setMessage("Provider state updated. App notifications may be pending, unsupported, or unconfirmed.");
  await cache.invalidateQueries({queryKey:["session-activity"]});
 }});
 const select = (value: NonNullable<typeof selected>) => {mutation.reset();setPassword("");setOffline(false);setSelected(value);};
 const rows = query.data?.records ?? [];
 return <div className="flex flex-col gap-4">
  {!admin && <><h2 className="text-xl font-semibold">Manage your sessions</h2><nav className="flex flex-wrap gap-2" aria-label="Your session categories">{sessionKinds.map(value => <button key={value} className={`btn ${kind === value ? "btn-primary" : "btn-secondary"}`} onClick={() => show({}, value)}>{sessionLabels[value]}</button>)}</nav><h2 className="text-lg font-semibold">{sessionLabels[kind]}</h2></>}
  <p className="text-sm text-ink-muted">These are sessions known to the provider. App-only logout and activity inside an app are not observable here. Last seen means the last provider interaction. Ended records are retained for 30 days.</p>
  {!admin && kind === "op-sessions" && <div className="flex flex-wrap gap-2"><button className="btn btn-secondary" onClick={() => select({scope:"other"})}>Sign out other sessions</button><button className="btn btn-secondary" onClick={() => select({scope:"all"})}>Sign out all sessions</button></div>}
  {message && <p role="status">{message}</p>}
  <section className="card">
   <form className="flex flex-wrap items-end gap-3 mb-4" onSubmit={e => e.preventDefault()}>
    <label className="flex flex-col gap-1">Search<input className="input" type="search" maxLength={254} {...searchBox} placeholder="User, app, or session ID"/></label>
    <label className="flex flex-col gap-1">Status<select className="input" value={filters.status} onChange={e => show({status:e.target.value})}><option value="">All statuses</option>{(kind === "logout-events" ? Object.keys(noticeLabels) : ["active","ended","expired"]).map(s => <option key={s} value={s}>{noticeWord(s, kind)}</option>)}</select></label>
   </form>
   {query.isPending && <p role="status">Loading sessions…</p>}
   {query.error && <p role="alert">{query.error.message}</p>}
   {!query.isPending && !query.error && rows.length === 0 && <p>No matching records.</p>}
   {rows.length > 0 && <div className="overflow-x-auto"><table className="w-full text-sm"><thead><tr><th className="p-2 text-left">Session / application</th><th className="p-2 text-left">State</th><th className="p-2 text-left">Activity</th><th className="p-2 text-left">Actions</th></tr></thead><tbody>{rows.map(row => <tr key={row.id} className="border-t border-line">
    <td className="p-2"><strong>{title(row)}</strong>{row.current && <span className="ml-2">Current session</span>}<p className="text-ink-muted">{kind === "op-sessions" ? browserName(row.device) : row.userName || "Deleted user"}</p><details><summary>Details</summary><dl><dt>ID</dt><dd className="break-all">{row.id}</dd><dt>Provider session</dt><dd className="break-all">{row.opSessionId}</dd><dt>Created</dt><dd>{stamp(row.createdAt)}</dd>{kind !== "logout-events" && <><dt>Expiry</dt><dd>{stamp(row.expiresAt)}</dd><dt>Ended</dt><dd>{stamp(row.endedAt)}</dd></>}{row.device && <><dt>Browser</dt><dd className="break-all">{row.device}</dd></>}{channelLabels[row.channel ?? ""] && <><dt>How the app is told</dt><dd>{channelLabels[row.channel ?? ""]}{!!row.attempts && `, ${row.attempts} ${row.attempts === 1 ? "attempt" : "attempts"}`}</dd></>}{row.errorCode && <><dt>Last problem</dt><dd>{answer(row)}</dd></>}{admin && row.status === "pending" && <><dt>Next attempt</dt><dd>{stamp(row.nextAttempt ?? "")}</dd></>}{row.history?.map((attempt,index) => <div key={index}><dt>Attempt {index+1}</dt><dd>{stamp(attempt.at)} · {answer(attempt)}</dd></div>)}</dl></details></td>
    <td className="p-2">{noticeWord(row.status, kind)}{row.reason && row.status !== "expired" && <p className="text-ink-muted"><SessionEnd reason={row.reason} by={row.endedBy}/></p>}{row.deliveryStatuses.map(status => <p key={status} className="text-ink-muted">{noticeText(status)}</p>)}</td>
    <td className="p-2">{stamp(row.lastSeenAt)}{kind === "op-sessions" && <p>{row.appCount} known app associations</p>}</td>
    <td className="p-2"><div className="flex flex-col gap-2">{kind !== "logout-events" && row.status === "active" && <button className="btn btn-secondary" onClick={() => select({record:row})}>Sign out</button>}{admin && kind === "logout-events" && row.channel === "backchannel" && row.status === "failed" && <button className="btn btn-secondary" onClick={() => select({record:row})}>Retry notification</button>}{!admin && kind === "app-sessions" && <button className="btn btn-secondary" onClick={() => select({record:row,revoke:true})}>Revoke app access</button>}{admin && kind === "op-sessions" && <button className="btn btn-secondary" onClick={() => select({userId:row.userId})}>Sign out user sessions</button>}{kind === "op-sessions" && <button className="btn btn-secondary" onClick={() => show({q:row.id,status:""}, "app-sessions")}>View apps</button>}</div></td>
   </tr>)}</tbody></table></div>}
   <div className="flex items-center gap-3 mt-4"><button className="btn btn-secondary" disabled={(query.data?.page ?? 1) <= 1} onClick={() => show({page:(query.data?.page ?? 1)-1})}>Previous</button><span>Page {query.data?.page ?? 1} · {query.data?.total ?? 0} records</span><button className="btn btn-secondary" disabled={(query.data?.page ?? 1)*10 >= (query.data?.total ?? 0)} onClick={() => show({page:(query.data?.page ?? 1)+1})}>Next</button></div>
  </section>
  <dialog aria-label="Confirm session action" ref={dialog} className="modal max-w-lg" onCancel={() => setSelected(null)}>
   <form onSubmit={e => {e.preventDefault();mutation.mutate();}} className="flex flex-col gap-4"><h2 className="text-lg font-semibold">{selected?.revoke ? "Revoke app access?" : kind === "logout-events" ? "Retry notification?" : "Confirm sign out"}</h2>
    <p>{selected?.revoke ? "This revokes consent and tokens, including approved offline access, for this application." : kind === "app-sessions" ? "End this app association. Provider SSO remains available, so a later sign-in may restore access. Offline grants are preserved." : kind === "logout-events" ? "Retry the server logout notification within its delivery window." : `End ${selected?.userId ? "all provider sessions for this user" : selected?.scope === "all" ? "all your provider sessions" : selected?.scope === "other" ? "your other provider sessions" : "this provider session"} and request logout from their connected apps. Remote browser-only logout cannot be confirmed.`}</p>
    {(selected?.scope || selected?.userId) && <label><input type="checkbox" checked={offline} onChange={e => setOffline(e.target.checked)}/> Also revoke all approved offline access</label>}
    {(selected?.scope || selected?.revoke || selected?.userId) && <label className="flex flex-col gap-1">Confirm your password<input className="input" type="password" autoComplete="current-password" required value={password} onChange={e => setPassword(e.target.value)}/></label>}
    {mutation.error && <p role="alert">{mutation.error.message}</p>}
    <div className="flex gap-2"><button className="btn btn-primary" type="submit" disabled={mutation.isPending}>Confirm</button><button className="btn btn-secondary" type="button" onClick={() => setSelected(null)}>Cancel</button></div>
   </form>
  </dialog>
 </div>;
}
