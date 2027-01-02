import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import Badge from "../components/Badge";
import CopyButton from "../components/CopyButton";
import Detail from "../components/Detail";
import { useToast } from "../context/ToastContext";
import { activityDate, refreshActivity } from "../lib/activity";
import { api } from "../lib/api";
import { isExpired, keyName, neededUntil, purposeLabel, signingPurposes, type EncryptionKey, type KeyList, type SigningKey, type SigningPurpose } from "../lib/keys";
import { prettyJson } from "../lib/metadata";

type Action =
  | { what: "create"; kind: "signing" | "encryption" }
  | { what: "rotate-signing" | "assign-signing" | "delete-signing"; key: SigningKey }
  | { what: "rotate-encryption" | "use-encryption" | "delete-encryption"; key: EncryptionKey };

const secrets = (n: number) => `${n} client secret${n === 1 ? "" : "s"}`;

/** The keys that sign tokens and encrypt client secrets. Their private parts never leave the server. */
export default function KeysPage() {
  const query = useQuery({ queryKey: ["keys"], queryFn: ({ signal }) => api.keys(signal) });
  const [action, setAction] = useState<Action>();
  if (query.isPending) return <p role="status" className="text-ink-muted">Loading keys…</p>;
  if (!query.data) return <p role="alert" className="text-err">{query.error?.message} <button type="button" className="underline" onClick={() => void query.refetch()}>Retry</button></p>;
  const { signing, encryption } = query.data;
  return <div className="flex flex-col gap-10">
    <p className="max-w-prose text-ink-muted">The keys that this server works with. Each job has one key at a time, and you can prepare others to take over. Changes apply immediately. Private and secret keys stay on the server and are never shown.</p>

    <Section title="Signing keys" hint="Apps use the public half to check that a token comes from this server." add={signing.enabled ? () => setAction({ what: "create", kind: "signing" }) : undefined}>
      {signing.enabled
        ? <ul aria-label="Signing keys" className="border-b border-line">{signing.keys.map((key) => <SigningEntry key={key.kid} signingKey={key} onAction={(what) => setAction({ what, key })} />)}</ul>
        : <p className="py-4 text-ink-muted">OpenID Connect is off, so nothing is signed.</p>}
    </Section>

    <Section title="Encryption keys" hint="Protect the client secrets in this server’s storage. Apps never see these keys." add={() => setAction({ what: "create", kind: "encryption" })}>
      {encryption.unencrypted > 0 && <Unencrypted count={encryption.unencrypted} active={encryption.keys.find((key) => key.active)} />}
      {encryption.keys.length
        ? <ul aria-label="Encryption keys" className="border-b border-line">{encryption.keys.map((key) => <EncryptionEntry key={key.id} encryptionKey={key} onAction={(what) => setAction({ what, key })} />)}</ul>
        : <p className="py-4 text-ink-muted">None yet. The server creates one when it first stores a client secret.</p>}
    </Section>
    {action && <ActionDialog action={action} keys={query.data} onClose={() => setAction(undefined)} />}
  </div>;
}

function Section({ title, hint, add, children }: { title: string; hint: string; add?: () => void; children: ReactNode }) {
  return <section aria-label={title}>
    <div className="mb-3 flex flex-wrap items-end justify-between gap-4">
      <div><h2 className="text-lg font-bold tracking-tight">{title}</h2><p className="text-sm text-ink-muted">{hint}</p></div>
      {add && <button type="button" className="btn btn-primary" onClick={add}>Add {title.toLowerCase().replace(/s$/, "")}</button>}
    </div>
    {children}
  </section>;
}

function Entry({ name, badges, summary, actions, children }: { name: string; badges: ReactNode; summary: ReactNode; actions: ReactNode; children: ReactNode }) {
  return <li className="border-t border-line py-5">
    <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
      <div className="min-w-0 flex-1 basis-72">
        <h3 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-semibold"><span className="min-w-0 [overflow-wrap:anywhere]">{name}</span>{badges}</h3>
        <p className="mt-0.5 text-sm text-ink-muted">{summary}</p>
      </div>
      <div className="flex flex-wrap gap-2">{actions}</div>
    </div>
    <details className="mt-1 text-sm text-ink-muted">
      <summary className="w-fit cursor-pointer py-1">Details</summary>
      <dl>{children}</dl>
    </details>
  </li>;
}

const Copied = ({ value, label }: { value: string; label: string }) => <span className="flex items-start gap-2"><code className="min-w-0 break-all">{value}</code><CopyButton value={value} label={label} /></span>;
const History = ({ id }: { id: string }) => <Detail label="History"><Link to="/audit" search={{ q: id }} className="link">Entries in the audit log</Link></Detail>;

function SigningEntry({ signingKey: key, onAction }: { signingKey: SigningKey; onAction: (what: "rotate-signing" | "assign-signing" | "delete-signing") => void }) {
  const name = keyName(key, key.kid), inUse = key.purposes.length > 0, expired = isExpired(key);
  const everything = key.purposes.length === signingPurposes.length;
  return <Entry name={name}
    badges={<>
      {key.purposes.map((purpose) => <Badge key={purpose} tone="ok">{purposeLabel(purpose)}</Badge>)}
      {expired ? <Badge tone="err">Expired</Badge> : !inUse && <Badge>{key.retired ? "Retired" : "Ready"}</Badge>}
    </>}
    summary={<>{key.retired ? "Signs nothing new. Apps can still check what it signed." : !inUse && "Published, but signs nothing yet."} {expired ? "Expired" : "Expires"} {activityDate(key.notAfter)}</>}
    actions={<>
      {inUse && <button type="button" className="btn btn-secondary btn-sm" aria-label={`Rotate ${name}`} onClick={() => onAction("rotate-signing")}>Rotate</button>}
      {!everything && !expired && <button type="button" className="btn btn-secondary btn-sm" aria-label={`Assign ${name}`} onClick={() => onAction("assign-signing")}>Assign</button>}
      {!inUse && <button type="button" className="btn btn-danger btn-sm" aria-label={`Delete ${name}`} onClick={() => onAction("delete-signing")}>Delete</button>}
    </>}>
    <Detail label="Key ID"><Copied value={key.kid} label="key ID" /></Detail>
    <Detail label="Type">RSA, {key.bits} bits, {key.algorithm}</Detail>
    <Detail label="Created">{activityDate(key.createdAt)}</Detail>
    {key.retiredAt && <Detail label="Retired">{activityDate(key.retiredAt)}</Detail>}
    <Detail label="Public key"><span className="flex flex-wrap gap-x-5 gap-y-1">
      {([["PEM", key.publicKey], ["JWK", prettyJson(key.jwk)], ["Certificate", key.certificate]] as const).map(([format, value]) => <span key={format} className="flex items-center gap-1">{format}<CopyButton value={value} label={`public key as ${format}`} /></span>)}
    </span></Detail>
    <History id={key.kid} />
  </Entry>;
}

function EncryptionEntry({ encryptionKey: key, onAction }: { encryptionKey: EncryptionKey; onAction: (what: "rotate-encryption" | "use-encryption" | "delete-encryption") => void }) {
  const name = keyName(key, key.id);
  return <Entry name={name}
    badges={key.active ? <Badge tone="ok">Client secrets</Badge> : <Badge>{key.retiredAt ? "Retired" : "Ready"}</Badge>}
    summary={key.active || key.secrets > 0 ? `Encrypts ${secrets(key.secrets)}` : "Encrypts nothing"}
    actions={<>
      {key.active ? <button type="button" className="btn btn-secondary btn-sm" aria-label={`Rotate ${name}`} onClick={() => onAction("rotate-encryption")}>Rotate</button>
        : <button type="button" className="btn btn-secondary btn-sm" aria-label={`Assign ${name}`} onClick={() => onAction("use-encryption")}>Assign</button>}
      {!key.active && key.secrets === 0 && <button type="button" className="btn btn-danger btn-sm" aria-label={`Delete ${name}`} onClick={() => onAction("delete-encryption")}>Delete</button>}
    </>}>
    <Detail label="Key ID"><Copied value={key.id} label="key ID" /></Detail>
    <Detail label="Type">AES-256-GCM</Detail>
    <Detail label="Created">{activityDate(key.createdAt)}</Detail>
    {key.retiredAt && <Detail label="Retired">{activityDate(key.retiredAt)}</Detail>}
    <History id={key.id} />
  </Entry>;
}

/** Loads again what shows keys. */
function useRefresh() {
  const cache = useQueryClient();
  return () => {
    void cache.invalidateQueries({ queryKey: ["server-metadata", "jwks"] });
    void refreshActivity(cache);
    return cache.invalidateQueries({ queryKey: ["keys"] });
  };
}

function Unencrypted({ count, active }: { count: number; active?: EncryptionKey }) {
  const refresh = useRefresh(), { push } = useToast();
  const encrypt = useMutation({
    mutationFn: () => active ? api.assignEncryptionKey(active.id) : api.createEncryptionKey({ label: "", use: true }),
    onSuccess: () => push("success", "All client secrets are encrypted."),
    onError: (error) => push("error", error.message),
    onSettled: refresh,
  });
  return <div role="note" className="mb-4 flex flex-wrap items-center gap-x-4 gap-y-3 rounded-lg bg-warn-soft p-4">
    <p className="min-w-0 flex-1 basis-72"><strong>{secrets(count)} {count === 1 ? "is" : "are"} not encrypted.</strong> An earlier version saved {count === 1 ? "it" : "them"} in the database as plain text. Update all servers that share the database first: older versions cannot read encrypted secrets.</p>
    <button type="button" className="btn btn-secondary" disabled={encrypt.isPending} onClick={() => encrypt.mutate()}>Encrypt now</button>
  </div>;
}

/** What the dialog of an action says and does. */
function describe(action: Action, { signing }: KeyList): { title: string; text: ReactNode; button: string; done: string; danger?: boolean } {
  switch (action.what) {
    case "create":
      return action.kind === "signing"
        ? { title: "Add a signing key", button: "Add key", done: "Signing key added.", text: "It is published at once. Leave it without a job for now if some apps need time to learn about it." }
        : { title: "Add an encryption key", button: "Add key", done: "Encryption key added.", text: "Assign it later, or let it take over now. Taking over encrypts all client secrets again. The secrets themselves do not change." };
    case "rotate-signing":
      return { title: `Rotate ${keyName(action.key, action.key.kid)}?`, button: "Rotate", done: "Signing key rotated.", text: `A new key takes over its work: ${action.key.purposes.map(purposeLabel).join(" and ")}. The old one stays published, so tokens it signed stay valid. Apps normally load the new key by themselves. If one has a fixed copy of the keys, add a key and give it to that app first.` };
    case "assign-signing":
      return { title: `Assign ${keyName(action.key, action.key.kid)}`, button: "Assign", done: "Signing key assigned.", text: "It takes over the jobs that you choose. The key that has a job now stays published, so tokens it signed stay valid." };
    case "delete-signing": {
      const until = neededUntil(action.key, signing.tokenSeconds);
      return {
        title: `Delete ${keyName(action.key, action.key.kid)}?`, button: "Delete", done: "Signing key deleted.", danger: true,
        text: <>{until && <strong className="mb-2 block">ID tokens that it signed can be valid until {activityDate(until.toISOString())}. Apps will refuse them.</strong>}Apps can no longer check anything that it signed. This cannot be undone.</>,
      };
    }
    case "rotate-encryption":
      return { title: `Rotate ${keyName(action.key, action.key.id)}?`, button: "Rotate", done: "Encryption key rotated.", text: "A new key takes over, and all client secrets are encrypted again with it. The secrets themselves do not change, so apps notice nothing." };
    case "use-encryption":
      return { title: `Assign ${keyName(action.key, action.key.id)}?`, button: "Assign", done: "Encryption key assigned.", text: "All client secrets are encrypted again with this key. The secrets themselves do not change, so apps notice nothing." };
    case "delete-encryption":
      return { title: `Delete ${keyName(action.key, action.key.id)}?`, button: "Delete", done: "Encryption key deleted.", danger: true, text: "No client secret needs it now, but older backups of the storage might. Without this key, the client secrets in them are lost. This cannot be undone." };
  }
}

function run(action: Action, label: string, purposes: SigningPurpose[], use: boolean): Promise<unknown> {
  switch (action.what) {
    case "create": return action.kind === "signing" ? api.createSigningKey({ label, purposes }) : api.createEncryptionKey({ label, use });
    case "rotate-signing": return api.rotateSigningKey(action.key.kid, label);
    case "assign-signing": return api.assignSigningKey(action.key.kid, purposes);
    case "delete-signing": return api.deleteSigningKey(action.key.kid);
    case "rotate-encryption": return api.createEncryptionKey({ label, use: true });
    case "use-encryption": return api.assignEncryptionKey(action.key.id);
    case "delete-encryption": return api.deleteEncryptionKey(action.key.id);
  }
}

function ActionDialog({ action, keys, onClose }: { action: Action; keys: KeyList; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const [label, setLabel] = useState("");
  const [purposes, setPurposes] = useState<SigningPurpose[]>([]);
  const [use, setUse] = useState(false);
  const refresh = useRefresh(), { push } = useToast();
  const { title, text, button, done, danger } = describe(action, keys);
  const change = useMutation({
    mutationFn: () => run(action, label.trim(), purposes, use),
    onSuccess: () => { onClose(); push("success", done); },
    onSettled: refresh,
  });
  const names = action.what === "create" || action.what.startsWith("rotate");
  const own = action.what === "assign-signing" ? action.key.purposes : [];
  const jobs = (action.what === "create" && action.kind === "signing") || action.what === "assign-signing";
  const submit = (event: FormEvent) => { event.preventDefault(); change.mutate(); };
  return <dialog ref={dialog} aria-labelledby="key-dialog" className="modal max-w-xl" onClose={onClose}>
    <h2 id="key-dialog" className="text-lg font-semibold [overflow-wrap:anywhere]">{title}</h2>
    <form className="mt-4 flex flex-col gap-4" onSubmit={submit}>
      <p>{text}</p>
      {names && <label className="flex flex-col gap-1.5 text-sm font-medium">{action.what === "create" ? "Name" : "Name of the new key"} (optional)<input className="input font-normal" autoFocus maxLength={100} value={label} onChange={(event) => setLabel(event.target.value)} /></label>}
      {jobs && <fieldset className="flex flex-col gap-2">
        <legend className="mb-1.5 text-sm font-medium">{action.what === "create" ? "Sign with it from now on (optional)" : "Sign with it from now on"}</legend>
        {signingPurposes.filter(({ id }) => !own.includes(id)).map(({ id, label: job, hint }) => <label key={id} className="flex items-start gap-2.5">
          <input type="checkbox" className="mt-1" checked={purposes.includes(id)} onChange={(event) => setPurposes(event.target.checked ? [...purposes, id] : purposes.filter((other) => other !== id))} />
          <span>{job}<span className="block text-sm text-ink-muted">{hint}</span></span>
        </label>)}
      </fieldset>}
      {action.what === "create" && action.kind === "encryption" && <label className="flex items-center gap-2.5"><input type="checkbox" checked={use} onChange={(event) => setUse(event.target.checked)} />Encrypt client secrets with it from now on</label>}
      {change.error && <p role="alert" className="text-err">{change.error.message}</p>}
      <div className="flex justify-end gap-2">
        <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
        <button type="submit" className={`btn ${danger ? "btn-danger" : "btn-primary"}`} disabled={change.isPending || (action.what === "assign-signing" && !purposes.length)}>{button}</button>
      </div>
    </form>
  </dialog>;
}
