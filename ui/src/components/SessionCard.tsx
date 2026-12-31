import { Link } from "@tanstack/react-router";
import { activityDate } from "../lib/activity";
import { browserName } from "../lib/browser";
import { timeAgo } from "../lib/format";
import { channelLabels, noticeProblem, noticeText, outcomes, type LogoutNotice, type SessionApp, type SessionRecord } from "../lib/sessions";
import Badge from "./Badge";
import Detail from "./Detail";
import Seal from "./Seal";
import type { SessionAction } from "./SessionDialog";
import SessionEnd from "./SessionEnd";

const badges = { active: <Badge tone="ok">signed in</Badge>, ended: <Badge>signed out</Badge>, expired: <Badge>expired</Badge> };
const appName = (app: SessionApp) => app.clientName || app.clientId;
const attempts = (count: number) => `${count} ${count === 1 ? "attempt" : "attempts"}`;

interface Props {
  session: SessionRecord;
  /** Whether an administrator looks at it, or the person signed in. */
  admin: boolean;
  onAction: (action: SessionAction) => void;
  onRetry: (notice: LogoutNotice) => void;
}

/** A browser in which someone signed in, with its apps, what each was told at the end, and what it keeps. */
export default function SessionCard({ session, admin, onAction, onRetry }: Props) {
  const browser = browserName(session.device), apps = session.apps ?? [];
  const action = (label: string, action: SessionAction) => <button type="button" className="btn btn-secondary btn-sm" onClick={() => onAction(action)}>{label}</button>;
  return <li className="border-t border-line py-5">
    <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
      {admin && <Seal id={session.userId} name={session.userName || "?"} kind="person" size={40} />}
      <div className="min-w-0 flex-1 basis-72">
        <h2 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-semibold">
          {admin && (session.userName ? <Link to="/users/$userId" params={{ userId: session.userId }} className="hover:underline">{session.userName}</Link> : <span>Deleted user</span>)}
          <span className={admin ? "font-normal text-ink-muted" : ""}>{browser}</span>
          {badges[session.status]}{session.current && <Badge tone="info">this browser</Badge>}
        </h2>
        <p className="mt-0.5 text-sm text-ink-muted">
          {session.status === "active" ? <>Since {activityDate(session.createdAt)}, last seen {timeAgo(new Date(session.lastSeenAt).getTime())}{session.address && ` from ${session.address}`}. Ends {activityDate(session.expiresAt)} at the latest.</>
            : session.status === "expired" ? <>Reached its time limit on {activityDate(session.expiresAt)}. Signed in since {activityDate(session.createdAt)}.</>
            : <><SessionEnd reason={session.reason} by={session.endedBy} /> on {activityDate(session.endedAt)}. Signed in since {activityDate(session.createdAt)}.</>}
        </p>
      </div>
      <div className="flex flex-wrap gap-2">
        {session.status === "active" && action("Sign out", { what: "session", session })}
        {admin && session.userName && action("Sign out everywhere", { what: "person", userId: session.userId, userName: session.userName })}
      </div>
    </div>
    <ul className={admin ? "mt-3 sm:ml-14" : "mt-3"} aria-label="Apps">
      {apps.length === 0 && <li className="text-sm text-ink-muted">No apps.</li>}
      {apps.map((app) => <li key={app.id} className="grid items-start gap-x-6 gap-y-1 border-t border-line py-2.5 text-sm sm:grid-cols-[11rem_minmax(0,1fr)_auto]">
        <span className="font-semibold [overflow-wrap:anywhere]">{admin ? <Link to="/clients/$clientId" params={{ clientId: app.clientId }} className="hover:underline">{appName(app)}</Link> : appName(app)}</span>
        <AppState app={app} session={session} onRetry={onRetry} />
        <div className="flex flex-wrap gap-2 sm:justify-end">
          {app.status === "active" && action("Sign out", { what: "app", session, app })}
          {!admin && (app.status === "active" || app.offlineUntil) && action("End access", { what: "access", app })}
        </div>
      </li>)}
    </ul>
    <Details session={session} apps={apps} admin={admin} className={admin ? "sm:ml-14" : ""} />
  </li>;
}

function AppState({ app, session, onRetry }: { app: SessionApp; session: SessionRecord; onRetry: Props["onRetry"] }) {
  const results = outcomes(app.notices);
  const offline = app.offlineUntil && `offline access until ${new Date(app.offlineUntil).toLocaleDateString()}`;
  return <div className="flex min-w-0 flex-col gap-1">
    {app.status === "active" && <p>Signed in since {activityDate(app.createdAt)}</p>}
    {app.status === "ended" && app.endedAt !== session.endedAt && <p><SessionEnd reason={app.reason} by={app.endedBy} /> on {activityDate(app.endedAt)}</p>}
    {app.status === "expired" && <p>Ended with the session</p>}
    {results.map((notice) => <div key={notice.id} className="flex flex-wrap items-center gap-x-3 gap-y-1">
      <p>
        <span className={notice.status === "failed" ? "font-semibold text-err" : ""}>{noticeText(notice, results.length > 1)}</span>
        {notice.status !== "acknowledged" && noticeProblem(notice) && <span className="text-ink-muted">. {noticeProblem(notice)}{!!notice.attempts && `, ${attempts(notice.attempts)}`}{notice.nextAttempt && `, next one ${activityDate(notice.nextAttempt)}`}.</span>}
      </p>
      {notice.canRetry && <button type="button" className="btn btn-secondary btn-sm" onClick={() => onRetry(notice)}>Try again</button>}
    </div>)}
    {offline && <p className="text-ink-muted">{app.status === "active" ? "Has" : "Keeps"} {app.accessId ? <Link to="/activity/access" search={{ id: app.accessId }} className="link">{offline}</Link> : offline}{app.status === "active" && ", which outlasts the session"}</p>}
  </div>;
}

function Details({ session, apps, admin, className }: { session: SessionRecord; apps: SessionApp[]; admin: boolean; className: string }) {
  return <details className={`mt-1 text-sm text-ink-muted ${className}`}>
    <summary className="w-fit cursor-pointer py-1">Details</summary>
    <dl>
      <Detail label="Session ID">{session.id}</Detail>
      {session.device && <Detail label="Browser">{session.device}</Detail>}
      {session.address && <Detail label="Last IP address">{session.address}</Detail>}
      {admin && <Detail label="Records"><Link to="/activity/records" search={{ q: session.id }} className="link">Requests and tokens of this session</Link></Detail>}
      {admin && <Detail label="History"><Link to="/audit" search={{ q: session.id }} className="link">Entries in the audit log</Link></Detail>}
      {apps.map((app) => <Detail key={app.id} label={appName(app)}>
        Session with the app: {app.id}
        {app.notices.map((notice) => channelLabels[notice.channel] && <p key={notice.id}>{noticeText(notice, true)} ({activityDate(notice.at)}{!!notice.attempts && `, ${attempts(notice.attempts)}`})
          {notice.history?.map((attempt, index) => <span key={index} className="block">{activityDate(attempt.at)}: {noticeProblem(attempt) ?? "The app confirmed"}</span>)}
        </p>)}
      </Detail>)}
    </dl>
  </details>;
}
