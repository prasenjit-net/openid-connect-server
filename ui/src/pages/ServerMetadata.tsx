// Admin view of the server's public metadata. It reads the same documents
// that clients do and groups fields by value type, so new fields show up
// here without a UI change.
import { useQuery } from "@tanstack/react-query";
import type { ReactNode } from "react";
import Badge from "../components/Badge";
import CopyButton from "../components/CopyButton";
import { api, ApiError } from "../lib/api";
import { metadataLabel, prettyJson, type JsonWebKey } from "../lib/metadata";

function Section({ title, hint, children }: { title: string; hint: string; children: ReactNode }) {
  return (
    <section className="card" aria-label={title}>
      <div className="card-head"><h2>{title}</h2><span className="card-hint">{hint}</span></div>
      {children}
    </section>
  );
}

function Row({ label, field, copy, children }: { label: string; field?: string; copy?: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 border-b border-line py-2 last:border-b-0 md:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_34px]">
      <dt className="col-span-2 text-sm font-medium md:col-span-1">
        {label}
        {field && <span className="block break-all font-mono text-[0.7rem] font-normal text-ink-faint">{field}</span>}
      </dt>
      <dd className="min-w-0 text-sm">{children}</dd>
      {copy !== undefined && <dd><CopyButton value={copy} label={label} /></dd>}
    </div>
  );
}

const Value = ({ children }: { children: string }) => <span className="break-all font-mono text-[0.8rem]">{children}</span>;

function SigningKey({ jwk }: { jwk: JsonWebKey }) {
  const name = jwk.kid ?? "unnamed key";
  return (
    <div className="flex items-center gap-3 border-b border-line py-2 last:border-b-0">
      <div className="min-w-0 flex-1">
        <Value>{name}</Value>
        <div className="mt-1 flex flex-wrap gap-1.5">
          {[jwk.kty, jwk.alg, jwk.use && `use: ${jwk.use}`].filter(Boolean).map((text) => <Badge key={text}>{text}</Badge>)}
        </div>
      </div>
      <CopyButton value={prettyJson(jwk)} label={`public key ${name}`} />
    </div>
  );
}

function RawDocument({ title, url, query }: { title: string; url: string; query: { data?: unknown; error: Error | null } }) {
  return (
    <div className="border-b border-line py-2 last:border-b-0">
      <div className="flex items-start gap-3">
        <details className="min-w-0 flex-1">
          <summary className="cursor-pointer py-1.5 text-sm font-medium">{title}</summary>
          <a className="break-all font-mono text-xs text-accent hover:underline" href={url} target="_blank" rel="noreferrer">{url}</a>
          {query.data !== undefined && <pre className="mt-2 max-h-96 overflow-auto rounded-lg bg-surface-2 p-3 font-mono text-xs">{prettyJson(query.data)}</pre>}
        </details>
        {query.data !== undefined && <CopyButton value={prettyJson(query.data)} label={`${title} JSON`} />}
      </div>
      {query.error && <p role="alert" className="text-sm text-err">Unable to load this document. {query.error.message}</p>}
    </div>
  );
}

export default function ServerMetadataPage() {
  const discovery = useQuery({ queryKey: ["server-metadata", "openid"], queryFn: api.openidMetadata, retry: false });
  const oauth = useQuery({ queryKey: ["server-metadata", "oauth"], queryFn: api.oauthMetadata, retry: false });
  const jwks = useQuery({ queryKey: ["server-metadata", "jwks"], queryFn: api.jwks, retry: false });

  if (discovery.isPending) return <p role="status">Loading server metadata…</p>;
  if (!discovery.data) {
    const disabled = discovery.error instanceof ApiError && discovery.error.status === 404;
    return (
      <section className="card" role="alert">
        <h2 className="font-semibold">{disabled ? "OpenID Connect is disabled" : "Unable to load server metadata"}</h2>
        <p className="my-3 text-sm text-ink-muted">{disabled ? "The server publishes no metadata until OpenID Connect is enabled in its configuration." : discovery.error?.message}</p>
        <button type="button" className="btn btn-secondary" disabled={discovery.isFetching} onClick={() => void discovery.refetch()}>Retry</button>
      </section>
    );
  }

  const fields = Object.entries(discovery.data).sort(([a], [b]) => a.localeCompare(b));
  const flags = fields.filter(([, value]) => typeof value === "boolean");
  const lists = fields.filter((entry): entry is [string, unknown[]] => Array.isArray(entry[1]));
  // The issuer identifies the server, so it leads the addresses.
  const values = fields
    .filter(([, value]) => typeof value !== "boolean" && !Array.isArray(value))
    .map(([field, value]) => [field, typeof value === "string" ? value : JSON.stringify(value)] as const)
    .sort(([a], [b]) => Number(b === "issuer") - Number(a === "issuer"));
  const issuer = String(discovery.data.issuer ?? window.location.origin);
  const openidUrl = `${issuer}/.well-known/openid-configuration`;
  const oauthUrl = `${issuer}/.well-known/oauth-authorization-server`;
  const jwksUrl = String(discovery.data.jwks_uri ?? `${issuer}/jwks`);

  return (
    <div className="flex flex-col gap-4">
      <p className="text-sm text-ink-muted">What this server publishes to client applications. Use these values to configure a client that can’t read the metadata itself.</p>

      <Section title="Metadata URLs" hint="for automatic client setup">
        <dl>
          <Row label="OpenID Connect discovery URL" copy={openidUrl}><Value>{openidUrl}</Value></Row>
          <Row label="OAuth 2.0 metadata URL" copy={oauthUrl}><Value>{oauthUrl}</Value></Row>
        </dl>
      </Section>

      <Section title="Issuer and endpoints" hint="for manual client setup">
        <dl>{values.map(([field, value]) => <Row key={field} label={metadataLabel(field)} field={field} copy={value}><Value>{value}</Value></Row>)}</dl>
      </Section>

      <Section title="Supported values" hint="copied as JSON arrays">
        <dl>{lists.map(([field, items]) => (
          <Row key={field} label={metadataLabel(field)} field={field} copy={JSON.stringify(items)}>
            <span className="flex flex-wrap gap-1.5">{items.map((item) => <code key={String(item)}>{String(item)}</code>)}</span>
          </Row>
        ))}</dl>
      </Section>

      <Section title="Features" hint="optional protocol features">
        <dl>{flags.map(([field, value]) => <Row key={field} label={metadataLabel(field)} field={field}><Badge tone={value ? "ok" : "neutral"}>{value ? "Yes" : "No"}</Badge></Row>)}</dl>
      </Section>

      <Section title="Signing keys" hint="public keys only">
        {jwks.isPending && <p role="status" className="text-sm">Loading signing keys…</p>}
        {jwks.error && <p role="alert" className="text-sm text-err">Unable to load signing keys. {jwks.error.message}</p>}
        {jwks.data?.keys.map((jwk, index) => <SigningKey key={jwk.kid ?? index} jwk={jwk} />)}
      </Section>

      <Section title="Raw documents" hint="exactly as clients receive them">
        <RawDocument title="OpenID Connect discovery" url={openidUrl} query={discovery} />
        <RawDocument title="OAuth 2.0 authorization server metadata" url={oauthUrl} query={oauth} />
        <RawDocument title="JSON Web Key Set" url={jwksUrl} query={jwks} />
      </Section>
    </div>
  );
}
