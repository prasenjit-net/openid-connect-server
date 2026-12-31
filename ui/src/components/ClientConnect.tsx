import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { api } from "../lib/api";
import type { OIDCClient } from "../lib/clients";
import { snippets } from "../lib/snippets";
import CopyButton from "./CopyButton";

function Value({ label, value, children }: { label: string; value: string; children?: ReactNode }) {
  return <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 border-b border-line py-3 sm:grid-cols-[9rem_minmax(0,1fr)_auto]">
    <dt className="col-span-2 text-sm text-ink-muted sm:col-span-1">{label}</dt>
    <dd className="font-mono text-sm break-all">{value}{children}</dd>
    <dd><CopyButton value={value} label={label} /></dd>
  </div>;
}

/** What the app's developer needs to use this client. */
export default function ClientConnect({ client }: { client: OIDCClient }) {
  const metadata = useQuery({ queryKey: ["server-metadata", "openid"], queryFn: api.openidMetadata });
  const [chosen, setChosen] = useState(0);
  const issuer = metadata.data?.issuer as string | undefined;
  const code = issuer ? snippets(client.client_id, client, issuer, String(metadata.data?.token_endpoint ?? `${issuer}/token`)) : [];
  const shown = code[Math.min(chosen, code.length - 1)];
  return <div className="grid gap-x-10 gap-y-7 xl:grid-cols-2">
    <dl className="min-w-0 self-start border-t border-line">
      <Value label="Client ID" value={client.client_id} />
      {issuer && <><Value label="Issuer" value={issuer} /><Value label="Discovery URL" value={`${issuer.replace(/\/$/, "")}/.well-known/openid-configuration`} /></>}
      {client.redirect_uris?.map((uri, i) => <Value key={uri} label={i === 0 ? "Redirect URI" : `Redirect URI ${i + 1}`} value={uri} />)}
      {metadata.isError && <div className="py-3 text-sm text-ink-muted">The server's addresses are not available. OpenID Connect may be turned off.</div>}
    </dl>
    {shown && <section className="min-w-0" aria-labelledby="snippet-title">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <h2 id="snippet-title" className="text-lg font-bold tracking-tight">Add it to your app</h2>
        <div className="flex items-center gap-2">
          {code.length > 1 && <div className="segments">{code.map(({ name }, i) => <button key={name} type="button" aria-pressed={code[i] === shown} onClick={() => setChosen(i)}>{name}</button>)}</div>}
          <CopyButton value={shown.code} label={`${shown.name} code`} />
        </div>
      </div>
      <pre className="overflow-x-auto rounded-xl bg-petrol p-4 font-mono text-[0.8rem] leading-relaxed text-on-petrol" tabIndex={0}>{shown.code}</pre>
      {client.grant_types?.includes("authorization_code") && <p className="mt-3 text-sm text-ink-muted">While you test it, <Link to="/activity/sign-in-requests" search={{ q: client.client_id }} className="link">sign-in requests</Link> shows what became of each attempt.</p>}
    </section>}
  </div>;
}
