import { ClientOAuthPermissions } from "../components/OAuthPermissions";
import ClientRegistrationAccess from "../components/ClientRegistrationAccess";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useParams, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState, type ReactNode } from "react";
import AccessCard from "../components/AccessCard";
import Badge from "../components/Badge";
import Banner from "../components/Banner";
import ClientConnect from "../components/ClientConnect";
import CopyButton from "../components/CopyButton";
import PageTitle from "../components/PageTitle";
import Seal from "../components/Seal";
import ClientEditor from "../components/ClientEditor";
import { useClientSearch } from "../context/ClientSearchContext";
import { useToast } from "../context/ToastContext";
import { refreshActivity } from "../lib/activity";
import { api } from "../lib/api";
import { clientKind, clientTabs, type ClientTab, type ClientMetadata, type ClientResult } from "../lib/clients";

export default function ClientDetailPage() {
 const { clientId } = useParams({ from: "/authenticated/clients/$clientId" });
 const search = useSearch({ from: "/authenticated/clients/$clientId" });
 const cache = useQueryClient();
 const navigate = useNavigate();
 const { updateResult, removeResult, secret, setSecret } = useClientSearch();
 const { push } = useToast();
 const [action, setAction] = useState<"delete" | "rotate" | null>(null);
 const [busy, setBusy] = useState(false);
 const [error, setError] = useState("");
 const query = useQuery({ queryKey: ["client",clientId], queryFn: () => api.client(clientId) });
 const accept = (result: ClientResult) => {
  const { client_secret, ...client } = result;
  cache.setQueryData(["client",clientId],client);
  updateResult(client);
  if (client_secret) setSecret({ id: clientId, value: client_secret });
  else if (!client.has_client_secret) setSecret(null);
  void refreshActivity(cache);
 };
 const save = async (input: ClientMetadata) => { accept(await api.updateClient(clientId,input)); push("success","Client updated."); };
 const confirm = async () => {
  if (busy) return; setBusy(true); setError("");
  try {
   if (action === "delete") {
    await api.deleteClient(clientId); removeResult(clientId); setSecret(null);
    await navigate({ to: "/clients", replace: true });
    cache.removeQueries({ queryKey: ["client",clientId] });
    push("success","Client deleted.");
   } else {
    accept(await api.rotateClientSecret(clientId));
    setAction(null); push("success","Client secret rotated.");
   }
  } catch (error) { setError(error instanceof Error ? error.message : "Unable to complete the action."); }
  finally { setBusy(false); }
 };
 const data = query.data;
 if (query.isPending || query.isError || !data) return <>
  <Link to="/clients" className="link self-start text-sm">← Back to client search</Link>
  <PageTitle>Client</PageTitle>
  {query.isError ? <section role="alert" className="card"><p className="mb-3 text-err">{query.error.message}</p><button className="btn btn-secondary" onClick={() => void query.refetch()}>Retry</button></section> : <p role="status" className="card">Loading client…</p>}
 </>;
 const name = data.client_name || "Unnamed client";
 const tab = search.tab ?? (data.protocol_compatible ? "connect" : "setup");
 return <>
  <Link to="/clients" className="link self-start text-sm">← Back to client search</Link>
  <Banner seal={<Seal id={clientId} name={name} size={112} />} title={name} actions={<Link className="btn btn-secondary" to="/activity/sessions" search={{ q: clientId }}>View sessions</Link>}>
   <p className="flex flex-wrap items-center gap-x-3 gap-y-1"><Badge tone={data.protocol_compatible ? "ok" : "err"}>{data.protocol_compatible ? "Ready" : "Needs changes"}</Badge>{clientKind(data)}<span className="text-ink-muted">{data.registration_origin === "dynamic" ? "Registered itself" : "Added by an admin"}</span></p>
   <p className="mt-2 font-mono text-sm break-all">{data.client_id}</p>
   <p className="mt-2 text-sm text-ink-muted">Created {new Date(data.client_id_issued_at*1000).toLocaleString()} · Updated {new Date(data.updated_at*1000).toLocaleString()}</p>
   {data.registration_initial_token_id && <p className="mt-1 text-sm [overflow-wrap:anywhere] text-ink-muted">Registered with the initial access token <Link to="/clients/initial-access-tokens" search={{ q: data.registration_initial_token_id }} className="link">{data.registration_initial_token_label ?? data.registration_initial_token_id}</Link></p>}
  </Banner>
  {secret?.id === clientId && <section className="card border-mark" aria-label="New client secret">
   <h2 className="text-lg font-bold tracking-tight">Save your client secret</h2>
   <p className="my-3 text-sm text-ink-muted">Copy this secret now. It will not be shown again after you leave this page or dismiss it.</p>
   <div className="flex items-center gap-2 rounded-[10px] bg-surface-2 p-3"><span className="min-w-0 flex-1 font-mono text-sm break-all">{secret.value}</span><CopyButton value={secret.value} label="client secret" /></div>
   <button className="btn btn-secondary mt-3" onClick={() => setSecret(null)}>Dismiss secret</button>
  </section>}
  {!data.protocol_compatible && <section role="alert" className="card border-err">
   <h2 className="text-lg font-bold tracking-tight">Nobody can sign in to this app yet</h2>
   <p className="my-3 text-sm text-ink-muted">Its settings ask for things this server does not support. Change them under Setup. API access is controlled separately, under Permissions.</p>
   <ul className="list-inside list-disc text-sm">{data.protocol_incompatibilities?.map((reason) => <li key={reason}>{reason}</li>)}</ul>
  </section>}
  <Tabs current={tab} />
  <Panel key={`connect-${clientId}`} shown={tab === "connect"}><ClientConnect client={data} /></Panel>
  <Panel key={`setup-${clientId}`} shown={tab === "setup"}><ClientEditor client={data} onSave={save} onCancel={() => { void navigate({ to: "/clients" }); }} /></Panel>
  <Panel key={`permissions-${clientId}`} shown={tab === "permissions"}><ClientOAuthPermissions id={clientId} grants={data.grant_types ?? []} confidential={["client_secret_basic", "client_secret_post"].includes(data.token_endpoint_auth_method ?? "client_secret_basic")} /></Panel>
  <Panel key={`credentials-${clientId}`} shown={tab === "credentials"}><div className="flex flex-col gap-5">
   <section className="card">
    <h2 className="mb-3 font-semibold">Client credentials and deletion</h2>
    <p className="mb-3 text-sm text-ink-muted">{data.has_client_secret ? "A client secret is configured and does not expire. Rotation immediately replaces it, ends the app’s live tokens, and asks everyone to approve it again." : "This client does not use a shared secret."}</p>
    {action ? <div role="alertdialog" aria-labelledby="client-action-title">
     <h3 id="client-action-title" className="mb-3 font-medium">{action === "delete" ? "Permanently delete this client?" : "Replace the current client secret?"}</h3>
     {error && <p role="alert" className="mb-3 text-err">{error}</p>}
     <div className="flex gap-2"><button className="btn btn-danger" disabled={busy} onClick={() => void confirm()}>{action === "delete" ? "Confirm delete" : "Confirm rotation"}</button><button className="btn btn-secondary" disabled={busy} onClick={() => setAction(null)}>Cancel</button></div>
    </div> : <div className="flex gap-2">{data.has_client_secret && <button className="btn btn-secondary" onClick={() => { setError(""); setAction("rotate"); }}>Rotate secret</button>}<button className="btn btn-danger" onClick={() => { setError(""); setAction("delete"); }}>Delete client</button></div>}
   </section>
   <ClientRegistrationAccess clientId={clientId} active={data.registration_token_active === true} onChanged={(active) => cache.setQueryData(["client", clientId], { ...data, registration_token_active: active })} />
  </div></Panel>
  <Panel key={`access-${clientId}`} shown={tab === "access"}><AccessCard about="app" id={clientId} /></Panel>
 </>;
}

function Tabs({ current }: { current: ClientTab }) {
 const nav = useRef<HTMLElement>(null);
 // On a phone the row scrolls, so bring the current tab into it.
 useEffect(() => {
  const row = nav.current, tab = row?.querySelector<HTMLElement>("[aria-current]");
  if (row && tab) row.scrollLeft = tab.offsetLeft - row.offsetLeft - (row.clientWidth - tab.offsetWidth) / 2;
 }, [current]);
 return <nav ref={nav} aria-label="Client pages" className="flex gap-1 overflow-x-auto border-b border-line">
   {clientTabs.map((value) => <Link key={value} from="/clients/$clientId" to="." search={{ tab: value }} replace aria-current={value === current ? "page" : undefined} className={`-mb-px border-b-[3px] px-3.5 py-2.5 font-semibold whitespace-nowrap capitalize ${value === current ? "border-mark text-ink" : "border-transparent text-ink-muted hover:text-ink"}`}>{value}</Link>)}
  </nav>;
}

/** Built when first shown, then kept, so that unsaved changes survive a look at another tab. */
function Panel({ shown, children }: { shown: boolean; children: ReactNode }) {
 const [built, setBuilt] = useState(shown);
 if (shown && !built) setBuilt(true);
 return <div hidden={!shown}>{built && children}</div>;
}
