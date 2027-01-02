import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import Badge from "../components/Badge";
import { useToast } from "../context/ToastContext";
import { useFilterDraft } from "../hooks/useFilterDraft";
import { activityDate } from "../lib/activity";
import { api } from "../lib/api";
import { auditActionLabels, localDay, localTime, retentionText, type AuditEntry, type AuditFilters, type AuditParty } from "../lib/audit";
import { toSearch } from "../lib/filters";

const columns = [["Time", "w-[19%]"], ["Event", "w-[25%]"], ["Actor", "w-[18%]"], ["Target", "w-[17%]"], ["IP address", "w-[21%]"]];
const labelClass = "flex flex-col gap-1.5 text-sm font-medium";

function Party({ party, linked }: { party: AuditParty; linked: boolean }) {
  const name = party.name || party.id || "—";
  const linkClass = "break-words text-accent [overflow-wrap:anywhere] hover:underline";
  if (linked && party.id && party.kind === "user") return <Link to="/users/$userId" params={{ userId: party.id }} className={linkClass}>{name}</Link>;
  if (linked && party.id && party.kind === "client") return <Link to="/clients/$clientId" params={{ clientId: party.id }} className={linkClass}>{name}</Link>;
  if (linked && party.id && party.kind === "registration_token") return <Link to="/clients/initial-access-tokens" search={{ q: party.id }} className={linkClass}>{name}</Link>;
  if (linked && (party.kind === "signing_key" || party.kind === "encryption_key")) return <Link to="/keys" className={linkClass}>{name}</Link>;
  if (linked && party.kind === "resource") return <Link to="/resources" className={linkClass}>{name}</Link>;
  return <span className="break-words [overflow-wrap:anywhere]">{name}</span>;
}

function Row({ entry }: { entry: AuditEntry }) {
  const self = entry.actor.kind === entry.target.kind && entry.actor.id === entry.target.id;
  return (
    <tr className="border-t border-line align-top hover:bg-surface-2">
      <td className="px-4 py-3 text-xs">{activityDate(entry.at)}</td>
      <td className="px-4 py-3">
        <span className="font-medium">{auditActionLabels[entry.action] ?? entry.action}</span>
        {entry.result === "failure" && <span className="ml-2"><Badge tone="err">failed</Badge></span>}
        {entry.detail && <p className="mt-1 text-xs break-words text-ink-muted [overflow-wrap:anywhere]">{entry.detail}</p>}
      </td>
      <td className="px-4 py-3"><Party party={entry.actor} linked /></td>
      {/* A deleted record has no page to link to. */}
      <td className="px-4 py-3">{self ? <span className="text-ink-faint">Same as actor</span> : <Party party={entry.target} linked={!entry.action.endsWith(".delete")} />}</td>
      <td className="px-4 py-3 text-xs">
        <span className="font-mono [overflow-wrap:anywhere]">{entry.address || "—"}</span>
        <div className="mt-1 flex flex-wrap gap-x-3">
          {entry.sessionId && <Link to="/activity/sessions" search={{ q: entry.sessionId }} className="text-accent hover:underline">View session</Link>}
          {entry.requestId && <details className="text-ink-muted"><summary className="cursor-pointer">Request ID</summary><p className="mt-1 font-mono break-all">{entry.requestId}</p></details>}
        </div>
      </td>
    </tr>
  );
}

export default function AuditLogPage() {
  const { q = "", action = "", result: outcome = "", from = "", to = "", page = 1 } = useSearch({ from: "/authenticated/audit" });
  const filters: AuditFilters = { q, action, result: outcome, from, to };
  const [draft, setDraft] = useFilterDraft(filters);
  const navigate = useNavigate();
  const show = (next: AuditFilters, page: number) => void navigate({ to: "/audit", search: toSearch({ ...next, page }), resetScroll: false });
  const { push } = useToast();
  const query = useQuery({
    queryKey: ["audit", filters, page],
    queryFn: ({ signal }) => api.auditLog(filters, page, signal),
    placeholderData: keepPreviousData,
  });
  const exporting = useMutation({
    mutationFn: (format: "csv" | "json") => api.exportAuditLog(filters, format),
    onSuccess: ({ blob, filename }) => {
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = filename;
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    },
    onError: error => push("error", error.message),
  });
  const result = query.data;
  const pages = Math.max(1, Math.ceil((result?.total ?? 0) / (result?.pageSize ?? 1)));
  const change = (key: keyof AuditFilters) => (event: { target: { value: string } }) => setDraft({ ...draft, [key]: event.target.value });

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-ink-muted">Sign-ins and security changes, newest first. {result && retentionText(result.retentionHours)}</p>
        <div className="flex gap-2">
          {(["csv", "json"] as const).map(format => (
            <button key={format} type="button" className="btn btn-secondary" disabled={!result || exporting.isPending} onClick={() => exporting.mutate(format)}>Export {format.toUpperCase()}</button>
          ))}
        </div>
      </div>
      <section className="card">
        <form className="mb-4 flex flex-wrap items-end gap-3" onSubmit={event => { event.preventDefault(); show(draft, 1); }}>
          <label className={`${labelClass} min-w-48 flex-1`}>Search audit log<input type="search" className="input" placeholder="User, client, IP address, or an ID" maxLength={254} value={draft.q} onChange={change("q")} /></label>
          <label className={labelClass}>Action<select className="input" value={draft.action} onChange={change("action")}><option value="">All actions</option>{Object.entries(auditActionLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
          <label className={labelClass}>Result<select className="input" value={draft.result} onChange={change("result")}><option value="">All results</option><option value="success">Success</option><option value="failure">Failed</option></select></label>
          <label className={labelClass}>From {localTime(draft.from)}<input type="date" className="input" max={localDay(draft.to) || undefined} value={localDay(draft.from)} onChange={change("from")} /></label>
          <label className={labelClass}>To {localTime(draft.to)}<input type="date" className="input" min={localDay(draft.from) || undefined} value={localDay(draft.to)} onChange={change("to")} /></label>
          <button type="submit" className="btn btn-primary" disabled={query.isFetching}>Search</button>
          <button type="button" className="btn btn-secondary" disabled={query.isFetching} onClick={() => void query.refetch()}>Refresh</button>
        </form>
        {query.isPending && <p role="status">Loading audit log…</p>}
        {query.error && <p role="alert" className="mb-4 text-err">{query.error.message}</p>}
        {result && <>
          {result.entries.length === 0 ? <p className="py-10 text-center text-ink-muted">No audit entries match.</p> : <div className="min-w-0 max-w-full overflow-x-auto rounded-lg border border-line" aria-busy={query.isFetching}>
            <table className="w-full min-w-[880px] table-fixed text-left text-sm">
              <thead className="bg-surface-2 font-mono text-xs text-ink-faint"><tr>{columns.map(([label, width]) => <th key={label} className={`${width} px-4 py-3 font-medium`}>{label}</th>)}</tr></thead>
              <tbody>
                {result.entries.map(entry => <Row key={entry.id} entry={entry} />)}
              </tbody>
            </table>
          </div>}
          <div className="mt-4 flex flex-wrap items-center justify-between gap-3 text-sm text-ink-muted">
            <span>{result.total} {result.total === 1 ? "entry" : "entries"} · Page {result.page} of {pages}</span>
            <div className="flex gap-2">
              <button type="button" className="btn btn-secondary btn-sm" disabled={query.isFetching || result.page <= 1} onClick={() => show(filters, result.page - 1)}>Previous</button>
              <button type="button" className="btn btn-secondary btn-sm" disabled={query.isFetching || result.page >= pages} onClick={() => show(filters, result.page + 1)}>Next</button>
            </div>
          </div>
        </>}
      </section>
    </div>
  );
}
