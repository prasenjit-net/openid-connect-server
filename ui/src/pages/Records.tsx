import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import ActivityTable from "../components/ActivityTable";
import Pager from "../components/Pager";
import { useToast } from "../context/ToastContext";
import { useSearchBox } from "../hooks/useSearchBox";
import { activityKinds, activityLabels, countKinds, refreshActivity, type ActivityKind, type ActivityRecord } from "../lib/activity";
import { api, ApiError } from "../lib/api";
import { toSearch } from "../lib/filters";

const consequences: Record<ActivityKind, string> = {
  refresh: "This ends the app's offline access: the refresh token, however often it was renewed, and all access tokens it got.",
  transactions: "This cancels the sign-in request, so it cannot be completed.",
  codes: "This prevents this unused authorization code from being exchanged.",
  tokens: "This immediately makes this access token inactive. Resource servers must check introspection to enforce revocation. Already-issued ID tokens remain valid until expiry.",
  consents: "This revokes consent, pending requests, authorization codes, and access tokens for this user and client. A future sign-in requires consent again.",
};
const statuses: Record<string, ActivityKind[]> = { active: [...activityKinds], revoked: [...activityKinds], expired: [...activityKinds], completed: ["transactions"], refused: ["transactions"], consumed: ["codes"] };
const canBe = (status: string, kind: ActivityKind | "") => !kind || statuses[status]?.includes(kind);
const hasGrant = (kind: string) => kind === "tokens" || kind === "refresh";

/** Everything the server keeps about sign-ins and tokens, one record at a time. */
export default function RecordsPage() {
  const { kind = "" as const, q = "", status = "", grantType = "", audience = "", page = 1 } = useSearch({ from: "/authenticated/activity/records" });
  const filters: { kind: ActivityKind | ""; q: string; status: string; grantType: string; audience: string; page: number } = { kind, q, status, grantType, audience, page };
  const navigate = useNavigate();
  const go = (next: Partial<typeof filters>, replace = false) => void navigate({ to: "/activity/records", search: toSearch({ ...filters, page: 1, ...next }), replace, resetScroll: false });
  const searchBox = useSearchBox(q, (q) => go({ q }, true)), audienceBox = useSearchBox(audience, (audience) => go({ audience }, true));
  const [selected, setSelected] = useState<ActivityRecord | null>(null);
  const confirmation = useRef<HTMLElement>(null);
  useEffect(() => { if (selected) confirmation.current?.focus(); }, [selected]);
  const cache = useQueryClient(), { push } = useToast();
  const query = useQuery({ queryKey: ["activity", "records", filters], queryFn: ({ signal }) => api.records(filters, signal), refetchInterval: selected ? false : 15_000, placeholderData: keepPreviousData });
  const preview = useQuery({ queryKey: ["activity", "preview", selected?.kind, selected?.id], queryFn: ({ signal }) => api.previewRevocation(selected!.kind, selected!.id, signal), enabled: !!selected, staleTime: 0, gcTime: 0, retry: false });
  const revoke = useMutation({
    mutationFn: (record: ActivityRecord) => api.revokeActivity(record.kind, record.id),
    onSuccess: () => { setSelected(null); push("success", "Revocation completed."); },
    onSettled: () => refreshActivity(cache),
  });
  const over = revoke.error instanceof ApiError && revoke.error.code === "ACTIVITY_NOT_ACTIVE";
  const renewedBy = selected ? preview.data?.renewedBy : undefined;
  const { data } = query;
  return <div className="flex flex-col gap-5">
    <p className="max-w-prose text-ink-muted">Everything this server keeps about sign-ins and tokens, one record at a time. Open one to see what it came from and what it led to. Records are removed some time after they end; for a lasting record of security events, see the <Link to="/audit" className="link">audit log</Link>.</p>
    <div className="flex flex-wrap gap-3">
      <select className="input w-auto" aria-label="Kind" value={kind} onChange={(event) => { const next = event.target.value as ActivityKind | ""; go({ kind: next, ...(canBe(status, next) ? {} : { status: "" }), ...(hasGrant(next) ? {} : { grantType: "", audience: "" }) }); }}>
        <option value="">All kinds</option>{activityKinds.map((kind) => <option key={kind} value={kind}>{activityLabels[kind]}</option>)}
      </select>
      <input className="input max-w-sm min-w-56 flex-1" type="search" aria-label="Search records" placeholder="Person, app, or the ID of a record" maxLength={254} {...searchBox} />
      <select className="input w-auto" aria-label="Status" value={status} onChange={(event) => go({ status: event.target.value })}>
        <option value="">All statuses</option>{Object.keys(statuses).filter((status) => canBe(status, kind)).map((status) => <option key={status}>{status}</option>)}
      </select>
      {hasGrant(kind) && <>
        <select className="input w-auto" aria-label="Grant type" value={grantType} onChange={(event) => go({ grantType: event.target.value })}>
          <option value="">All grants</option>{["authorization_code", "client_credentials", "password", "refresh_token"].map((grant) => <option key={grant}>{grant}</option>)}
        </select>
        <input className="input max-w-xs min-w-48 flex-1" aria-label="Audience" placeholder="Exact resource audience" maxLength={2048} {...audienceBox} />
      </>}
    </div>
    {query.isPending && <p role="status" className="text-ink-muted">Loading records…</p>}
    {query.error && <p role="alert" className="text-err">{query.error.message}</p>}
    {data && <ActivityTable key={q} asked={q} records={data.records} busy={query.isFetching || revoke.isPending} onRevoke={(record) => { revoke.reset(); setSelected(record); }} />}
    {data && data.total > 0 && <Pager page={data.page} pages={Math.ceil(data.total / data.pageSize)} total={data.total} noun={["record", "records"]} busy={query.isFetching} onPage={(page) => go({ page })} />}
    {selected && <section ref={confirmation} tabIndex={-1} role="dialog" aria-modal="false" aria-labelledby="revoke-title" className="card border border-err">
      <h2 id="revoke-title" className="text-lg font-semibold">Confirm revocation</h2>
      <p className="my-3 text-sm">{consequences[selected.kind]}</p>
      {preview.data && preview.data.ends.length > 0 && <p className="mb-3 text-sm font-semibold">Right now, that ends {countKinds(preview.data.ends)}.</p>}
      {renewedBy && <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm"><p>{selected.clientName || selected.clientId} still has a refresh token, so it can get a new access token at any time.</p><button type="button" className="btn btn-secondary btn-sm" disabled={revoke.isPending} onClick={() => { revoke.reset(); setSelected(renewedBy); }}>Revoke the refresh token instead</button></div>}
      {selected.subjectKind === "client" && <p className="mb-3 text-sm">{selected.clientName || selected.clientId} can get another one with its own credentials. To stop that, change <Link to="/clients/$clientId" params={{ clientId: selected.clientId }} search={{ tab: "permissions" }} className="link">its permissions</Link>.</p>}
      <p className="mb-3 text-xs break-all text-ink-muted">{selected.clientName || selected.clientId} · {selected.subjectKind === "client" ? "Machine client" : selected.userEmail || selected.userId || "Awaiting sign-in"} · {selected.id}</p>
      {revoke.error && <p role="alert" className="mb-3 text-err">{revoke.error.message}</p>}
      <div className="flex gap-2"><button type="button" className="btn btn-danger" disabled={revoke.isPending || preview.isPending || over} onClick={() => revoke.mutate(selected)}>{revoke.isPending ? "Revoking…" : "Confirm revoke"}</button><button type="button" className="btn btn-secondary" disabled={revoke.isPending} onClick={() => setSelected(null)}>Cancel</button></div>
    </section>}
  </div>;
}
