import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import { FormError } from "../components/AuthLayout";
import ClientEditor from "../components/ClientEditor";
import ListField from "../components/ListField";
import { useClientSearch } from "../context/ClientSearchContext";
import { useToast } from "../context/ToastContext";
import { IconCode, IconGlobe, IconPhone, IconServer } from "../icons";
import { api } from "../lib/api";
import { clientMetadata, clientTemplates, type ClientMetadata } from "../lib/clients";

const icons = { web: IconGlobe, browser: IconCode, native: IconPhone, service: IconServer };

export default function ClientCreatePage() {
  const cache = useQueryClient();
  const navigate = useNavigate();
  const { setSecret, reset } = useClientSearch();
  const { push } = useToast();
  const [full, setFull] = useState(false);
  const save = async (input: ClientMetadata, service = false) => {
    const { client_secret, ...client } = await api.createClient(input);
    cache.setQueryData(["client", client.client_id], client);
    setSecret(client_secret ? { id: client.client_id, value: client_secret } : null);
    reset();
    push("success", "Client created.");
    // A service can do nothing until it is given permissions.
    await navigate({ to: "/clients/$clientId", params: { clientId: client.client_id }, search: service ? { tab: "permissions" } : {}, replace: true });
  };
  return <>
    <Link to="/clients" className="link self-start text-sm">← Back to client search</Link>
    {full
      ? <ClientEditor onSave={(input) => save(input)} onCancel={() => { void navigate({ to: "/clients" }); }} />
      : <QuickStart onSave={save} onFull={() => setFull(true)} />}
  </>;
}

function QuickStart({ onSave, onFull }: { onSave: (input: ClientMetadata, service: boolean) => Promise<void>; onFull: () => void }) {
  const [chosen, setChosen] = useState<typeof clientTemplates[number]>(clientTemplates[0]);
  const [name, setName] = useState("");
  const [redirects, setRedirects] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const service = chosen.id === "service";
  const { settings } = chosen;
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return; setBusy(true); setError("");
    try {
      await onSave({
        ...clientMetadata(), ...settings, grant_types: [...settings.grant_types], response_types: [...settings.response_types], client_name: name.trim(),
        redirect_uris: service ? [] : [...new Set(redirects.split("\n").map((uri) => uri.trim()).filter(Boolean))],
      }, service);
    } catch (error) { setError(error instanceof Error ? error.message : "Unable to create the client."); setBusy(false); }
  };
  return <form onSubmit={submit} className="flex flex-col gap-7">
    <fieldset>
      <legend className="mb-4 text-ink-muted">Pick what you are building. The protocol settings follow from that, and you can change any of them later.</legend>
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        {clientTemplates.map((template) => {
          const Icon = icons[template.id];
          return <label key={template.id} className="flex cursor-pointer flex-col gap-1 rounded-xl border border-line-strong bg-surface p-4 has-checked:border-mark has-checked:bg-field has-checked:ring-1 has-checked:ring-mark has-focus-visible:outline-3 has-focus-visible:outline-offset-2 has-focus-visible:outline-mark">
            <input type="radio" name="template" className="sr-only" checked={template === chosen} onChange={() => setChosen(template)} />
            <Icon size={20} className="mb-1.5" /><strong>{template.name}</strong><span className="text-sm text-ink-muted">{template.hint}</span>
          </label>;
        })}
      </div>
    </fieldset>
    <div className="grid gap-x-10 gap-y-7 lg:grid-cols-2">
      <div className="flex flex-col gap-5">
        <label className="flex flex-col gap-1.5 text-sm font-semibold">Client name<input className="input font-normal" required maxLength={2048} value={name} onChange={(e) => setName(e.target.value)} /></label>
        {!service && <div><ListField label="Redirect URIs" value={redirects} onChange={setRedirects} required type={chosen.id === "native" ? "text" : "url"} placeholder={chosen.id === "native" ? "com.example.app:/callback" : "https://app.example.com/callback"} /><p className="mt-2 text-sm text-ink-muted">Where people return after they sign in. It must match exactly.</p></div>}
        {service && <p className="text-sm text-ink-muted">After this, choose which APIs it may call.</p>}
        {chosen.id === "browser" && <p className="text-sm text-ink-muted">To exchange codes from the browser, also add the app’s address to <code>oidc.allowedOrigins</code> in the server configuration.</p>}
        <FormError>{error}</FormError>
        <div className="flex flex-wrap items-center gap-x-5 gap-y-3"><button type="submit" className="btn btn-primary" disabled={busy}>{busy ? "Creating…" : "Create client"}</button><button type="button" className="link cursor-pointer text-sm" onClick={onFull}>Set everything myself</button></div>
      </div>
      <dl className="self-start border-t border-line" aria-label="Settings that follow">
        {([["Grant", settings.grant_types.join(", ")], ["Response", settings.response_types.join(", ") || "None"], ["Client authentication", settings.token_endpoint_auth_method], ["Application type", settings.application_type]] as const).map(([label, value]) =>
          <div key={label} className="flex gap-4 border-b border-line py-3"><dt className="w-40 shrink-0 text-sm text-ink-muted">{label}</dt><dd className="font-mono text-sm break-all">{value}</dd></div>)}
      </dl>
    </div>
  </form>;
}
