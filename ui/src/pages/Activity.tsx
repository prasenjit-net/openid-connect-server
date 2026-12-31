import { useEffect, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { api, ApiError } from "../lib/api";
import { activityLabels, countKinds, type ActivityKind, type ActivityRecord } from "../lib/activity";
import ActivityTable from "../components/ActivityTable";
import { useToast } from "../context/ToastContext";
import { useFilterDraft } from "../hooks/useFilterDraft";
import { toSearch } from "../lib/filters";

const consequences: Record<ActivityKind, string> = {
    refresh: "This ends the app's offline access: the refresh token, however often it was renewed, and all access tokens it got.",
    transactions: "This cancels the active transaction and prevents it from completing.",
    codes: "This prevents this unused authorization code from being exchanged.",
    tokens: "This immediately makes this access token inactive. Resource servers must check introspection to enforce revocation. Already-issued ID tokens remain valid until expiry.",
    consents: "This revokes consent, pending requests, authorization codes, and access tokens for this user and client. A future sign-in requires consent again.",
};
export default function ActivityPage({ kind }: { kind: ActivityKind }) {
    const { q = "", status = "", grantType = "", audience = "", page = 1 } = useSearch({ strict: false });
    const inUse = { q, status, grantType, audience }; const filters = { ...inUse, page };
    const [draft, setDraft] = useFilterDraft(inUse);
    const navigate = useNavigate();
    const show = (next: typeof filters) => void navigate({ to: `/activity/${kind}`, search: toSearch(next), resetScroll: false });
    const [selected, setSelected] = useState<ActivityRecord | null>(null);
    const confirmation = useRef<HTMLElement>(null);
    useEffect(() => { if (selected) confirmation.current?.focus(); }, [selected]);
    const client = useQueryClient(); const { push } = useToast();
    const query = useQuery({ queryKey: ["activity", kind, filters], queryFn: ({ signal }) => api.activity(kind, filters, signal), refetchInterval: selected ? false : 15_000 });
    const preview = useQuery({ queryKey: ["activity", "preview", selected?.kind, selected?.id], queryFn: ({ signal }) => api.previewRevocation(selected!.kind, selected!.id, signal), enabled: !!selected, staleTime: 0, gcTime: 0, retry: false });
    const revoke = useMutation({
        mutationFn: (record: ActivityRecord) => api.revokeActivity(record.kind, record.id), onError: error => {
            if (error instanceof ApiError && error.code === "ACTIVITY_NOT_ACTIVE") {
                void client.invalidateQueries({ queryKey: ["activity"] });
                void client.invalidateQueries({ queryKey: ["activity-overview"] });
            }
        }, onSuccess: async () => {
            setSelected(null); push("success", "Revocation completed.");
            await Promise.all([client.invalidateQueries({ queryKey: ["activity"] }), client.invalidateQueries({ queryKey: ["activity-overview"] })]);
        }
    });
    const renewedBy = selected ? preview.data?.renewedBy : undefined;
    const result = query.data; const pages = Math.max(1, Math.ceil((result?.total ?? 0) / 10));
    return <div className="flex flex-col gap-4">
        <p className="text-sm text-ink-muted">Monitor retained {activityLabels[kind].toLowerCase()}. Refreshes every 15 seconds. Expired records are periodically removed; for a lasting record of security events, see the <Link to="/audit" className="text-accent hover:underline">audit log</Link>.</p>
        {kind === "tokens" && <p className="text-sm text-ink-muted">Access tokens can be revoked. Signed ID tokens cannot be recalled; their expiry is shown in record details when available.</p>}
        <section className="card">
            <form className="mb-4 flex flex-wrap items-end gap-3" onSubmit={e => { e.preventDefault(); show({ ...draft, page: 1 }); }}>
                <label className="flex min-w-48 flex-1 flex-col gap-1.5 text-sm font-medium">Search activity<input type="search" className="input" placeholder="Client, user, email, or record ID" maxLength={254} value={draft.q} onChange={e => setDraft({ ...draft, q: e.target.value })} /></label>
                <label className="flex flex-col gap-1.5 text-sm font-medium">Status<select className="input" value={draft.status} onChange={e => setDraft({ ...draft, status: e.target.value })}><option value="">All statuses</option>{["active", "revoked", "expired", ...(kind === "transactions" ? ["completed", "refused"] : kind === "codes" ? ["consumed"] : [])].map(s => <option key={s} value={s}>{s}</option>)}</select></label>
                {(kind === "tokens" || kind === "refresh") && <><label className="flex flex-col gap-1.5 text-sm font-medium">Grant type<select className="input" value={draft.grantType} onChange={e => setDraft({ ...draft, grantType: e.target.value })}><option value="">All grants</option>{["authorization_code", "client_credentials", "password", "refresh_token"].map(g => <option key={g}>{g}</option>)}</select></label><label className="flex min-w-48 flex-col gap-1.5 text-sm font-medium">Audience<input className="input" value={draft.audience} maxLength={2048} placeholder="Exact resource audience" onChange={e => setDraft({ ...draft, audience: e.target.value })} /></label></>}
                <button type="submit" className="btn btn-primary" disabled={query.isFetching}>Search</button>
                <button type="button" className="btn btn-secondary" disabled={query.isFetching} onClick={() => void query.refetch()}>Refresh</button>
            </form>
            {query.isPending && <p role="status">Loading activity…</p>}
            {query.error && <p role="alert" className="mb-4 text-err">{query.error.message}</p>}
            {result && <><ActivityTable records={result.records} busy={query.isFetching || revoke.isPending} onRevoke={record => { revoke.reset(); setSelected(record); }} />
                <div className="mt-4 flex flex-wrap items-center justify-between gap-3 text-sm text-ink-muted"><span>{result.total} records · Page {result.page} of {pages} · 10 per page</span><div className="flex gap-2"><button type="button" className="btn btn-secondary btn-sm" disabled={query.isFetching || result.page <= 1} onClick={() => show({ ...filters, page: result.page - 1 })}>Previous</button><button type="button" className="btn btn-secondary btn-sm" disabled={query.isFetching || result.page >= pages} onClick={() => show({ ...filters, page: result.page + 1 })}>Next</button></div></div>
            </>}
        </section>
        {selected && <section ref={confirmation} tabIndex={-1} role="dialog" aria-modal="false" aria-labelledby="revoke-title" className="card border border-err">
            <h2 id="revoke-title" className="text-lg font-semibold">Confirm revocation</h2><p className="my-3 text-sm">{consequences[selected.kind]}</p>{preview.data && preview.data.ends.length > 0 && <p className="mb-3 text-sm font-semibold">Right now, that ends {countKinds(preview.data.ends)}.</p>}
            {renewedBy && <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm"><p>{selected.clientName || selected.clientId} still has a refresh token, so it can get a new access token at any time.</p><button type="button" className="btn btn-secondary btn-sm" disabled={revoke.isPending} onClick={() => { revoke.reset(); setSelected(renewedBy); }}>Revoke the refresh token instead</button></div>}
            {selected.subjectKind === "client" && <p className="mb-3 text-sm">{selected.clientName || selected.clientId} can get another one with its own credentials. To stop that, change <Link to="/clients/$clientId" params={{ clientId: selected.clientId }} search={{ tab: "permissions" }} className="link">its permissions</Link>.</p>}
            <p className="mb-3 break-all text-xs text-ink-muted">{selected.clientName || selected.clientId} · {selected.subjectKind === "client" ? "Machine client" : selected.userEmail || selected.userId || "Awaiting sign-in"} · {selected.id}</p>
            {revoke.error && <p role="alert" className="mb-3 text-err">{revoke.error.message}</p>}
            <div className="flex gap-2"><button type="button" className="btn btn-danger" disabled={revoke.isPending || preview.isPending || (revoke.error instanceof ApiError && revoke.error.code === "ACTIVITY_NOT_ACTIVE")} onClick={() => revoke.mutate(selected)}>{revoke.isPending ? "Revoking…" : "Confirm revoke"}</button><button type="button" className="btn btn-secondary" disabled={revoke.isPending} onClick={() => setSelected(null)}>Cancel</button></div>
        </section>}
    </div>;
}
