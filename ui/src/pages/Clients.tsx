import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import Badge from "../components/Badge";
import IssueInitialTokenDialog from "../components/IssueInitialTokenDialog";
import Pager from "../components/Pager";
import Seal from "../components/Seal";
import { useClientSearch } from "../context/ClientSearchContext";
import { api } from "../lib/api";
import { clientKind } from "../lib/clients";

export default function ClientsPage() {
  const [issuing, setIssuing] = useState(false);
  const { draft, setDraft, result, pending, error, search, goToPage, show } = useClientSearch();
  const use = useQuery({ queryKey: ["clients-in-use"], queryFn: ({ signal }) => api.clientsInUse(signal) });
  // Only on arrival: the list survives a visit to a client.
  useEffect(show, []); // eslint-disable-line react-hooks/exhaustive-deps
  return <>
    <div className="flex flex-wrap items-end justify-between gap-4">
      <p className="max-w-prose text-ink-muted">The apps that sign people in or call your APIs. Each has a seal drawn from its client ID, so a copy with the same name looks different. Developers can register their own with <Link to="/clients/initial-access-tokens" className="link">initial access tokens</Link>.</p>
      <div className="flex flex-wrap gap-2"><button className="btn btn-secondary" onClick={() => setIssuing(true)}>Issue initial access token</button><Link to="/clients/new" className="btn btn-primary">Add client</Link></div>
    </div>
    {issuing && <IssueInitialTokenDialog onClose={() => setIssuing(false)} />}
    <section className="card flex flex-col gap-4">
      <form onSubmit={(e) => { e.preventDefault(); search(); }}>
        <input className="input max-w-md" type="search" aria-label="Search clients" maxLength={254} value={draft.q} onChange={(e) => setDraft({ q: e.target.value })} placeholder="Name or client ID" />
      </form>
      {error && <p role="alert" className="text-sm text-err">{error}</p>}
      {!result && !error && <p role="status" className="py-10 text-center text-sm text-ink-muted">Loading clients…</p>}
      {result && <>
        <div className="overflow-x-auto" aria-busy={pending}>
          <table className="table min-w-[800px]">
            <thead><tr><th>Client</th><th>Type</th><th>Origin</th><th>People</th><th>Live tokens</th><th>Status</th></tr></thead>
            <tbody>
              {result.clients.map((client) => {
                const name = client.client_name || "Unnamed client";
                // Clients that nobody uses are not in the answer.
                const { people, tokens } = use.data?.clients.find((entry) => entry.clientId === client.client_id) ?? { people: 0, tokens: 0 };
                return <tr key={client.client_id}>
                  <td><div className="flex items-center gap-3"><Seal id={client.client_id} name={name} size={38} /><div className="min-w-0"><Link to="/clients/$clientId" params={{ clientId: client.client_id }} className="font-semibold [overflow-wrap:anywhere] hover:underline">{name}</Link><p className="font-mono text-xs break-all text-ink-muted">{client.client_id}</p></div></div></td>
                  <td>{clientKind(client)}</td>
                  <td>{client.registration_origin !== "dynamic" ? "Added by an admin" : client.registration_initial_token_id ? <Link to="/clients/initial-access-tokens" search={{ q: client.registration_initial_token_id }} className="underline underline-offset-3">Registered itself</Link> : "Registered itself"}</td>
                  <td className="tabular-nums">{use.data ? people : "–"}</td>
                  <td className="tabular-nums">{use.data ? tokens : "–"}</td>
                  <td>{client.protocol_compatible ? <Badge tone="ok">Ready</Badge> : <Badge tone="err">Needs changes</Badge>}</td>
                </tr>;
              })}
              {result.clients.length === 0 && <tr><td colSpan={6} className="py-10 text-center text-ink-muted">{draft.q.trim() ? "No clients match." : "No clients yet. Add the first one."}</td></tr>}
            </tbody>
          </table>
        </div>
        <Pager page={result.page} pages={Math.ceil(result.total / 10)} total={result.total} noun={["client", "clients"]} busy={pending} onPage={goToPage} />
      </>}
    </section>
  </>;
}
