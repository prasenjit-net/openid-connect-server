import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { useToast } from "../context/ToastContext";
import { accessEnds, accessHistory, accessSearch, app, approved } from "../lib/access";
import { activityDate, countKinds, refreshActivity, timeLeft, type Access, type AccessPart } from "../lib/activity";
import { api } from "../lib/api";
import { browserName } from "../lib/browser";
import Badge from "./Badge";
import SessionEnd from "./SessionEnd";

const day = (value?: string | null) => value ? new Date(value).toLocaleDateString() : "—";
const times = (count: number, one: string, many = `${one}s`) => `${count} ${count === 1 ? one : many}`;

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return <div className="grid gap-x-6 gap-y-1 border-b border-line py-3.5 sm:grid-cols-[9rem_minmax(0,1fr)]">
    <dt className="font-semibold">{label}</dt>
    <dd className="min-w-0 [overflow-wrap:anywhere]">{children}</dd>
  </div>;
}

const Note = ({ children }: { children: ReactNode }) => <p className="mt-0.5 text-sm text-ink-muted">{children}</p>;

function SignedIn({ access: { session, sessions } }: { access: Access }) {
  if (!session) return <>No session in the last 30 days.</>;
  const link = <Link to="/activity/sessions" search={{ q: session.id }} className="link">View session</Link>;
  if (session.endedAt) return <>No. <SessionEnd reason={session.reason} by={session.endedBy} /> on {activityDate(session.endedAt)}.<Note>{link}</Note></>;
  return <>
    Yes, since {activityDate(session.startedAt)} with {browserName(session.device)}{sessions > 1 && `, and in ${times(sessions - 1, "other browser")}`}.
    <Note>{session.expiresAt && `Until ${activityDate(session.expiresAt)} at the latest (${timeLeft(session.expiresAt)}). `}{link}</Note>
  </>;
}

function Offline({ access, refreshEnabled }: { access: Access; refreshEnabled: boolean }) {
  const longest = access.refresh[0];
  const last = access.endedRefresh;
  if (!longest) return <>None.{access.sessions > 0 && " Access ends when they sign out."}{last && <Note>The last refresh token ended on {activityDate(last.endedAt)}: <SessionEnd reason={last.reason} by={last.endedBy} />.</Note>}</>;
  const { absoluteExpiry, idleExpiry, renewed, renewedAt } = longest;
  const idles = !!idleExpiry && !!absoluteExpiry && Date.parse(idleExpiry) < Date.parse(absoluteExpiry);
  return <>
    {access.refresh.length > 1 ? `From ${access.refresh.length} sign-ins. The longest lasts until ` : "Until "}{day(absoluteExpiry)}{idles && `, or ${day(idleExpiry)} if the app does not use it before then`}.
    <Note>It keeps working after they sign out. {renewed ? `Renewed ${times(renewed, "time")}, last on ${activityDate(renewedAt)}.` : "Not renewed yet."}</Note>
    {!refreshEnabled && <Note>Refresh tokens are turned off on this server, so it does not work at the moment.</Note>}
  </>;
}

function Approval({ access: { approval } }: { access: Access }) {
  switch (approval?.status) {
    case "active": return <>{approval.scopes.join(", ") || "No scopes"}<Note>On {activityDate(approval.createdAt)}.</Note></>;
    case "expired": return <>Out of date. The app changed after they approved it, so they are asked again.</>;
    case "revoked": return <>{approval.endedAt ? <><SessionEnd reason={approval.reason} by={approval.endedBy} /> on {activityDate(approval.endedAt)}</> : "Withdrawn"}. They are asked again next time.</>;
    default: return <>Not on record.</>;
  }
}

interface Props { access: Access; refreshEnabled: boolean; onEnded?: () => void }

/** What an app can do for a person, or a service at an API, for how long, and how to end it. */
export default function AccessDetails({ access, refreshEnabled, onEnded }: Props) {
  const [part, setPart] = useState<AccessPart | null>(null);
  const cache = useQueryClient();
  const { push } = useToast();
  const summary = useRef<HTMLDivElement>(null);
  const preview = useQuery({ queryKey: ["activity", "preview", part, access.id], queryFn: ({ signal }) => api.previewRevocation(part!, access.id, signal), enabled: !!part, staleTime: 0, gcTime: 0, retry: false });
  const end = useMutation({
    mutationFn: (part: AccessPart) => api.revokeActivity(part, access.id),
    onSuccess: () => { setPart(null); push("success", "Access ended."); onEnded?.(); },
    onSettled: () => refreshActivity(cache),
  });
  useEffect(() => { if (part) summary.current?.focus(); }, [part]);
  const service = !!access.audience;
  const until = accessEnds(access, refreshEnabled);
  const ends = part ? preview.data?.ends : undefined;
  const error = end.error ?? preview.error;
  const choose = (next: AccessPart) => ({ "aria-pressed": part === next, disabled: end.isPending, onClick: () => { end.reset(); setPart(next); } });
  return <div className="min-w-0">
    <dl>
      <Fact label="Access now">
        <Badge tone={access.active ? "ok" : "neutral"}>{access.active ? "has access" : "no access"}</Badge>
        {access.active && until && <Note>Ends by {activityDate(until)}, unless {service ? `${app(access)} asks for another token` : "they sign in again"}.</Note>}
        {!access.active && approved(access) && <Note>They approved the app before, so their next sign-in can skip that question.</Note>}
      </Fact>
      {!service && <>
        <Fact label="Signed in"><SignedIn access={access} /></Fact>
        <Fact label="Offline access"><Offline access={access} refreshEnabled={refreshEnabled} /></Fact>
        <Fact label="Approved"><Approval access={access} /></Fact>
      </>}
      <Fact label="Live tokens">
        {access.token ? <>{access.tokens}, newest from {activityDate(access.token.createdAt)}<Note>{service && `For ${access.token.scopes.join(", ") || "no scopes"}. `}<Link to="/activity/records" search={{ kind: "tokens", status: "active", ...(service ? { q: access.clientId, grantType: "client_credentials", audience: access.audience } : { q: accessSearch(access) }) }} className="link">View tokens</Link></Note></> : "None"}
      </Fact>
      <Fact label="History"><Link to="/audit" search={{ q: accessHistory(access) }} className="link">Entries in the audit log</Link></Fact>
    </dl>
    <div className="mt-4 flex flex-wrap gap-3">
      {access.refresh.length > 0 && <button type="button" className="btn btn-secondary" {...choose("offline")}>End offline access</button>}
      {(access.active || access.refresh.length > 0 || approved(access)) && <button type="button" className="btn btn-secondary" {...choose("access")}>{access.active || access.refresh.length > 0 ? "End all access" : "Withdraw approval"}</button>}
    </div>
    {part && <div ref={summary} tabIndex={-1} role="group" aria-label="What this ends" className="sticky bottom-4 mt-5 flex flex-wrap items-center gap-3 rounded-xl border border-line-strong bg-surface p-4 shadow-lg">
      <div className="min-w-0 flex-1 basis-72 text-sm" aria-live="polite">
        {error ? <p role="alert" className="text-err">{error.message}</p> : !ends ? <p>Working out what this ends…</p> : <>
          <p className="font-semibold">Ends {countKinds(ends) || "their session"}.</p>
          {preview.data!.appSessions > 0 && <p>Their session with {app(access)} ends too. The app is told, if it supports that.</p>}
          {service && <p>{app(access)} can get another one with its own credentials. To stop that, change <Link to="/clients/$clientId" params={{ clientId: access.clientId }} search={{ tab: "permissions" }} className="link">its permissions</Link>.</p>}
          {part === "access" && !service && <p className="text-ink-muted">They are asked to approve again next time.</p>}
          {part === "offline" && <p className="text-ink-muted">{access.sessions > 0 ? `They stay signed in to ${app(access)}.` : `${app(access)} has no access then, until they sign in again.`}</p>}
        </>}
      </div>
      <button type="button" className="btn btn-secondary" disabled={end.isPending} onClick={() => setPart(null)}>Keep it</button>
      <button type="button" className="btn btn-danger" disabled={!ends || !!error || end.isPending} onClick={() => end.mutate(part)}>{end.isPending ? "Ending…" : ends && ends.length > 1 ? `End all ${ends.length}` : "End it"}</button>
    </div>}
  </div>;
}
