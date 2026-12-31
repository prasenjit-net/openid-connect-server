import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import AccessDetails from "../components/AccessDetails";
import Pager from "../components/Pager";
import Seal from "../components/Seal";
import { useSearchBox } from "../hooks/useSearchBox";
import { accessSummary, app, what, who } from "../lib/access";
import type { Access } from "../lib/activity";
import { api } from "../lib/api";
import { toSearch } from "../lib/filters";
import { timeAgo } from "../lib/format";

export default function AccessPage() {
  const { id, q = "", subject = "", show = "", page = 1 } = useSearch({ from: "/authenticated/activity/access" });
  const filters = { q, subject, show, page };
  const navigate = useNavigate();
  const go = (next: Partial<typeof filters> & { id?: string }, replace = false) => void navigate({ to: "/activity/access", search: toSearch({ ...filters, page: 1, ...next }), replace, resetScroll: false });
  const searchBox = useSearchBox(q, (q) => go({ q }, true));
  const query = useQuery({ queryKey: ["activity", "access", filters, id], queryFn: ({ signal }) => api.access({ ...filters, id }, signal), refetchInterval: 15_000, placeholderData: keepPreviousData });
  const { data } = query;
  // Until one is chosen, show the first, and stay with it when another becomes the first.
  const [first, setFirst] = useState<string>();
  const listed = data?.access.find((access) => access.id === (id ?? first));
  const current = listed ?? (!id ? data?.access[0] : data?.selected?.id === id ? data.selected : undefined);
  if (!id && current && current.id !== first) setFirst(current.id);
  return <div className="flex flex-col gap-5">
    <p className="max-w-prose text-ink-muted">Who can reach what right now: people through an app, and services at an API. A session, an access token or a refresh token is enough.</p>
    {query.error && <p role="alert" className="text-err">{query.error.message}</p>}
    <div className="grid items-start gap-x-10 gap-y-7 lg:grid-cols-[minmax(0,21rem)_minmax(0,1fr)]">
      <section aria-label="Access" className="flex min-w-0 flex-col gap-3">
        <input className="input" type="search" aria-label="Search access" placeholder="Person, app or API" maxLength={254} {...searchBox} />
        <div className="grid grid-cols-2 gap-3">
          <select className="input" aria-label="Who" value={subject} onChange={(event) => go({ subject: event.target.value })}>
            <option value="">Everyone</option><option value="user">People</option><option value="client">Services</option>
          </select>
          <select className="input" aria-label="Show" value={show} onChange={(event) => go({ show: event.target.value })}>
            <option value="">Access now</option><option value="approved">Approval only</option><option value="all">All, ended too</option>
          </select>
        </div>
        {query.isPending && <p role="status" className="text-ink-muted">Loading access…</p>}
        {data?.access.length === 0 && <p className="py-4 text-ink-muted">{q || subject || show ? "Nothing matches." : "Nobody has access to an app now."}</p>}
        <ul aria-busy={query.isFetching}>{data?.access.map((access) => <li key={access.id} className="border-b border-line">
          <button type="button" aria-pressed={access.id === current?.id} onClick={() => go({ page, id: access.id }, true)} className="flex w-full cursor-pointer items-center gap-3 rounded-lg px-2 py-2.5 text-left hover:bg-surface-2 aria-pressed:bg-field">
            <Seal id={access.clientId} name={app(access)} size={36} />
            <span className="min-w-0 flex-1"><span className="block truncate font-semibold">{who(access)}</span><span className="block truncate text-sm text-ink-muted">{what(access)}</span><span className="block truncate text-sm text-ink-muted">{accessSummary(access)}</span></span>
            {access.lastAt && <span className="text-sm whitespace-nowrap text-ink-muted">{timeAgo(new Date(access.lastAt).getTime())}</span>}
          </button>
        </li>)}</ul>
        {data && data.total > 0 && <Pager page={data.page} pages={Math.ceil(data.total / data.pageSize)} total={data.total} noun={["entry", "entries"]} busy={query.isFetching} onPage={(page) => go({ page })} />}
      </section>
      {current && data ? <Selected key={current.id} access={current} refreshEnabled={data.refreshEnabled} linked={!!id} onEnded={() => go({ page, id: current.id }, true)} />
        : id && data && !query.isFetching && <p>There is no record of this access anymore.</p>}
    </div>
  </div>;
}

function Selected({ access, refreshEnabled, linked, onEnded }: { access: Access; refreshEnabled: boolean; linked: boolean; onEnded: () => void }) {
  const title = useRef<HTMLHeadingElement>(null);
  // On a phone the details are below the list.
  useEffect(() => { if (linked && window.matchMedia("(max-width: 1023px)").matches) title.current?.scrollIntoView(); }, [linked]);
  const client = <Link to="/clients/$clientId" params={{ clientId: access.clientId }} className="hover:underline">{app(access)}</Link>;
  return <section aria-labelledby="access-title" className="min-w-0">
    <h2 ref={title} id="access-title" className="mb-1 scroll-mt-20 text-xl font-bold tracking-tight [overflow-wrap:anywhere]">
      {access.audience ? client : access.userName ? <Link to="/users/$userId" params={{ userId: access.userId! }} className="hover:underline">{who(access)}</Link> : who(access)}
      <span className="font-normal text-ink-muted"> to </span>
      {access.audience ?? client}
    </h2>
    <AccessDetails access={access} refreshEnabled={refreshEnabled} onEnded={onEnded} />
  </section>;
}
