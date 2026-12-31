import { useQuery } from "@tanstack/react-query";
import { Link, linkOptions, type LinkProps, Navigate } from "@tanstack/react-router";
import type { ReactNode } from "react";
import CopyButton from "../components/CopyButton";
import Seal from "../components/Seal";
import SignInChart from "../components/SignInChart";
import { useAuth } from "../context/AuthContext";
import { IconAlertTriangle, IconCheckCircle, IconExternal, IconKey, IconPower, IconShield } from "../icons";
import { accessSearch, app, who } from "../lib/access";
import type { ActivityOverview } from "../lib/activity";
import { api } from "../lib/api";
import { formatNumber, timeAgo } from "../lib/format";

export default function DashboardPage() {
  const { user } = useAuth();
  if (user?.role !== "admin") return <Navigate to="/profile" replace />;
  return <AdminOverview />;
}

const DAY = 86_400_000;
const SHOWN = 3;

function AdminOverview() {
  const overview = useQuery({ queryKey: ["activity-overview"], queryFn: ({ signal }) => api.activityOverview(signal), refetchInterval: 15_000 });
  const history = useQuery({ queryKey: ["sign-in-history"], queryFn: ({ signal }) => api.signInHistory(signal), refetchInterval: 60_000 });
  const use = useQuery({ queryKey: ["clients-in-use"], queryFn: ({ signal }) => api.clientsInUse(signal), refetchInterval: 60_000 });
  const latest = useQuery({ queryKey: ["activity", "access", "people"], queryFn: ({ signal }) => api.access({ subject: "user", show: "all" }, signal), refetchInterval: 15_000 });
  const { data } = overview;
  const signIns = history.data?.succeeded.reduce((sum, count) => sum + count, 0);
  const failures = history.data?.failed.reduce((sum, count) => sum + count, 0);
  const busiest = use.data?.clients.filter(({ tokens }) => tokens > 0).slice(0, 6);
  return <div className="flex flex-col gap-9">
    {overview.isPending && <p role="status">Loading overview…</p>}
    {overview.error && <p role="alert" className="text-err">{overview.error.message}</p>}
    <section aria-label="Last 24 hours" className="grid gap-x-10 gap-y-7 rounded-2xl bg-field px-5 py-6 sm:px-8 lg:grid-cols-[minmax(0,1fr)_13rem]">
      {history.data ? <SignInChart history={history.data} /> : <p role={history.error ? "alert" : "status"} className="text-ink-muted">{history.error ? history.error.message : "Loading sign-ins…"}</p>}
      <div className="grid grid-cols-2 content-between gap-5 lg:grid-cols-1">
        <Figure link={linkOptions({ to: "/audit", search: { action: "user.sign_in", result: "success", from: history.data?.from } })} value={signIns} label="sign-ins in 24 hours" />
        <Figure link={linkOptions({ to: "/audit", search: { action: "user.sign_in", result: "failure", from: history.data?.from } })} value={failures} label="failed" />
        <Figure link={linkOptions({ to: "/activity/sessions", search: { status: "active" } })} value={data && (data.sessions?.["op-sessions"] ?? 0)} label="open sessions" />
        <Figure link={linkOptions({ to: "/activity/records", search: { kind: "tokens", status: "active" } })} value={data?.counts.tokens?.active} label="live access tokens" />
      </div>
    </section>
    {data && <NeedsYou overview={data} />}
    <div className="grid gap-x-12 gap-y-9 lg:grid-cols-2">
      <section aria-labelledby="busiest">
        <h2 id="busiest" className="mb-3 text-lg font-bold tracking-tight">Live access by client</h2>
        {busiest?.length === 0 && <p className="text-ink-muted">No app holds a live access token.</p>}
        <ul>{busiest?.map((client) => <li key={client.clientId} className="grid grid-cols-[minmax(0,10rem)_minmax(0,1fr)_auto] items-center gap-3 border-t border-line py-2.5">
          <Link to="/clients/$clientId" params={{ clientId: client.clientId }} className="truncate font-semibold hover:underline">{client.clientName || client.clientId}</Link>
          <span className="h-2.5 rounded-full bg-chart-1" style={{ width: `${(client.tokens / busiest[0].tokens) * 100}%` }} />
          <span className="text-right font-semibold tabular-nums">{formatNumber(client.tokens)}</span>
        </li>)}</ul>
        {data && <p className="mt-3 text-sm text-ink-muted">Of <Link to="/clients" className="link">{formatNumber(data.clients)} {data.clients === 1 ? "client" : "clients"}</Link>, for <Link to="/users" className="link">{formatNumber(data.users)} {data.users === 1 ? "user" : "users"}</Link>.</p>}
      </section>
      <section aria-labelledby="latest">
        <h2 id="latest" className="mb-3 text-lg font-bold tracking-tight">Latest sign-ins to apps</h2>
        {latest.data?.access.length === 0 && <p className="text-ink-muted">Nobody has signed in to an app recently.</p>}
        <ul>{latest.data?.access.slice(0, 5).map((access) => <li key={access.id} className="border-t border-line">
          <Link to="/activity/access" search={{ q: accessSearch(access), show: "all", id: access.id }} className="flex items-center gap-3 py-2.5 hover:bg-surface-2">
            <Seal id={access.clientId} name={app(access)} size={34} />
            <span className="min-w-0 flex-1"><span className="block truncate font-semibold">{who(access)}</span><span className="block truncate text-sm text-ink-muted">{app(access)}</span></span>
            {access.lastAt && <span className="text-sm whitespace-nowrap text-ink-muted">{timeAgo(new Date(access.lastAt).getTime())}</span>}
          </Link>
        </li>)}</ul>
      </section>
    </div>
  </div>;
}

/** A count, linked to the records that it counts. */
function Figure({ link, value, label }: { link: LinkProps; value?: number; label: string }) {
  return <Link {...link} className="group block"><strong className="block text-4xl leading-none font-extrabold tracking-tight tabular-nums group-hover:text-mark">{value === undefined ? "–" : formatNumber(value)}</strong><span className="text-sm text-ink-muted">{label}</span></Link>;
}

/** What an administrator should deal with, most urgent first. */
function NeedsYou({ overview }: { overview: ActivityOverview }) {
  const broken = overview.brokenClients ?? [];
  const daysLeft = overview.signingKeyExpiresAt ? Math.floor((new Date(overview.signingKeyExpiresAt).getTime() - Date.now()) / DAY) : Infinity;
  const items: ReactNode[] = [];
  if (!overview.protocolEnabled) items.push(<Item key="off" icon={<IconPower size={20} />} title="OpenID Connect is off" hint="No app can sign anyone in. Set oidc.enabled in the server configuration, then restart." />);
  if (overview.tokenReuse) items.push(<Item key="reuse" icon={<IconShield size={20} />} title={overview.tokenReuse === 1 ? "A refresh token or code was used twice" : `${overview.tokenReuse} refresh tokens or codes were used twice`} hint="In the last 24 hours. A copy may have been stolen, or an app repeated a request. That access has ended." action={<Link to="/audit" search={{ action: "token.reuse", from: new Date(new Date(overview.generatedAt).getTime() - DAY).toISOString() }} className="btn btn-secondary btn-sm">Review</Link>} />);
  if (daysLeft <= 30) items.push(<Item key="key" icon={<IconKey size={20} />} title={daysLeft < 0 ? "The signing key has expired" : daysLeft === 0 ? "The signing key expires today" : `The signing key expires in ${daysLeft} ${daysLeft === 1 ? "day" : "days"}`} hint={<>After that, nobody can sign in to an app. Run <code>keys rotate</code> on the server, then restart it.</>} action={<CopyButton value="openid-connect-server keys rotate" label="command" />} />);
  for (const client of broken.slice(0, SHOWN)) items.push(<Item key={client.id} icon={<IconAlertTriangle size={20} />} title={`Nobody can sign in to ${client.name}`} hint="Its settings ask for something this server does not support." action={<Link to="/clients/$clientId" params={{ clientId: client.id }} search={{ tab: "setup" }} className="btn btn-secondary btn-sm">Fix the client</Link>} />);
  if (broken.length > SHOWN) items.push(<Item key="more" icon={<IconAlertTriangle size={20} />} title={`${broken.length - SHOWN} more clients have the same problem`} hint="They show “Needs changes” in the client list." action={<Link to="/clients" className="btn btn-secondary btn-sm">See clients</Link>} />);
  if (overview.failedLogouts) items.push(<Item key="logouts" icon={<IconExternal size={20} />} title={overview.failedLogouts === 1 ? "An app missed a sign-out notice" : `${overview.failedLogouts} sign-out notices did not arrive`} hint="In the last 24 hours. People may still be signed in there." action={<Link to="/activity/sessions" search={{ status: "failed" }} className="btn btn-secondary btn-sm">Review</Link>} />);
  return <section aria-labelledby="needs-you">
    <h2 id="needs-you" className="mb-3 text-lg font-bold tracking-tight">Needs you</h2>
    {items.length ? <ul>{items}</ul> : <p className="flex items-center gap-2.5 text-ink-muted"><IconCheckCircle size={20} className="text-ok" />Nothing right now.</p>}
  </section>;
}

function Item({ icon, title, hint, action }: { icon: ReactNode; title: string; hint: ReactNode; action?: ReactNode }) {
  return <li className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line py-3.5">
    <span className="text-mark">{icon}</span>
    <div className="min-w-0 flex-1 basis-60"><p className="font-semibold [overflow-wrap:anywhere]">{title}</p><p className="text-sm text-ink-muted">{hint}</p></div>
    {action}
  </li>;
}
