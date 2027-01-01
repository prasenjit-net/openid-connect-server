import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react";
import Badge from "../components/Badge";
import Detail from "../components/Detail";
import ListField from "../components/ListField";
import { useToast } from "../context/ToastContext";
import { activityDate, refreshActivity } from "../lib/activity";
import { api } from "../lib/api";
import { and } from "../lib/format";
import type { ResourceInfo } from "../lib/oauth";

type Action = { what: "create" } | { what: "scopes" | "disable" | "delete"; resource: ResourceInfo };

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

/** Loads again what depends on the resources. Permission forms must start from what is left. */
function useRefresh() {
  const cache = useQueryClient();
  return () => {
    for (const key of ["oauth-settings", "oauth-policy", "oauth-access", "oauth-resource"]) cache.removeQueries({ queryKey: [key] });
    void refreshActivity(cache);
    return cache.invalidateQueries({ queryKey: ["oauth-resources"] });
  };
}

/** The APIs that clients can get access tokens for. */
export default function ApiResourcesPage() {
  const query = useQuery({ queryKey: ["oauth-resources"], queryFn: ({ signal }) => api.resources(signal) });
  const [action, setAction] = useState<Action>();
  const close = () => setAction(undefined);
  const resources = query.data?.resources;
  return <>
    <div className="flex flex-wrap items-end justify-between gap-4">
      <p className="max-w-prose text-ink-muted">The APIs that clients can request access tokens for, and the scopes of each. Then choose on a client’s Permissions tab what it may use. Changes apply immediately.</p>
      <button type="button" className="btn btn-primary" onClick={() => setAction({ what: "create" })}>Add API resource</button>
    </div>
    {query.isPending && <p role="status" className="text-ink-muted">Loading API resources…</p>}
    {query.error && <p role="alert" className="text-err">{query.error.message} <button type="button" className="underline" onClick={() => void query.refetch()}>Retry</button></p>}
    {resources?.length === 0 && <p className="py-4 text-ink-muted">None yet. Add the first API that your clients call.</p>}
    {!!resources?.length && <ul aria-label="API resources" className="border-b border-line">{resources.map((resource) => <Resource key={resource.id} resource={resource} onAction={(what) => setAction({ what, resource })} />)}</ul>}
    {action?.what === "create" && <CreateDialog onClose={close} />}
    {action?.what === "scopes" && <ScopesDialog resource={action.resource} onClose={close} />}
    {(action?.what === "disable" || action?.what === "delete") && <EndDialog what={action.what} resource={action.resource} onClose={close} />}
  </>;
}

function Resource({ resource, onAction }: { resource: ResourceInfo; onAction: (what: "scopes" | "disable" | "delete") => void }) {
  const { id, audience, scopes, enabled, managed, overridden, clientCount, userCount } = resource;
  const refresh = useRefresh(), { push } = useToast();
  const enable = useMutation({
    mutationFn: () => api.updateResource(id, { enabled: true }),
    onSuccess: () => push("success", "API resource enabled."),
    onError: (error) => push("error", error.message),
    onSettled: refresh,
  });
  return <li className="border-t border-line py-5">
    <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
      <div className="min-w-0 flex-1 basis-72">
        <h2 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-semibold">
          <span className="min-w-0 [overflow-wrap:anywhere]">{audience}</span>
          {overridden ? <Badge tone="warn">Not in use</Badge> : <Badge tone={enabled ? "ok" : "neutral"}>{enabled ? "Enabled" : "Disabled"}</Badge>}
          {managed && <Badge>Managed in configuration</Badge>}
        </h2>
        <p className="mt-0.5 [overflow-wrap:anywhere]">{scopes.length === 1 ? "Scope" : "Scopes"}: {scopes.join(", ")}</p>
        <p className="mt-0.5 text-sm text-ink-muted">{overridden ? "The server’s configuration file has the same audience and is used instead." : `Used by ${count(clientCount, "client")} and ${count(userCount, "user")}`}</p>
      </div>
      {!managed && <div className="flex flex-wrap gap-2">
        {!overridden && <>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => onAction("scopes")}>Edit scopes</button>
          {enabled ? <button type="button" className="btn btn-secondary btn-sm" onClick={() => onAction("disable")}>Disable</button>
            : <button type="button" className="btn btn-secondary btn-sm" disabled={enable.isPending} onClick={() => enable.mutate()}>Enable</button>}
        </>}
        <button type="button" className="btn btn-danger btn-sm" onClick={() => onAction("delete")}>Delete</button>
      </div>}
    </div>
    {!overridden && <Uses resource={resource} />}
  </li>;
}

function Uses({ resource }: { resource: ResourceInfo }) {
  const [open, setOpen] = useState(false);
  return <details className="mt-1 text-sm text-ink-muted" onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary className="w-fit cursor-pointer py-1">Details</summary>
    {open && <dl>
      <Affected id={resource.id} />
      {resource.createdAt && <Detail label="Created">{activityDate(resource.createdAt)}</Detail>}
      {resource.updatedAt && <Detail label="Last changed">{activityDate(resource.updatedAt)}</Detail>}
      <Detail label="History"><Link to="/audit" search={{ q: resource.audience }} className="link">Entries in the audit log</Link></Detail>
    </dl>}
  </details>;
}

const useDetail = (id: string) => useQuery({ queryKey: ["oauth-resource", id], queryFn: ({ signal }) => api.resource(id, signal), staleTime: 0, refetchOnMount: "always" });

/** Who uses a resource, or some of its scopes. Goes into a `dl`. */
function Affected({ id, scopes }: { id: string; scopes?: string[] }) {
  const { data, error } = useDetail(id);
  const uses = (entry: { scopes: string[] }) => !scopes || entry.scopes.some((scope) => scopes.includes(scope));
  const list = (items: { id: string; text: ReactNode }[]) => items.length ? <ul className="max-h-40 overflow-y-auto">{items.map((item) => <li key={item.id}>{item.text}</li>)}</ul> : "None";
  if (error) return <Detail label="Clients and users"><span role="alert" className="text-err">{error.message}</span></Detail>;
  if (!data) return <Detail label="Clients and users">Loading…</Detail>;
  return <>
    <Detail label="Clients">{list(data.clients.filter(uses).map((client) => ({ id: client.id, text: <><Link to="/clients/$clientId" params={{ clientId: client.id }} search={{ tab: "permissions" }} className="link">{client.name}</Link> ({[...client.scopes, ...(client.introspects ? ["can inspect tokens"] : [])].join(", ") || "no scopes"})</> })))}</Detail>
    <Detail label="Users">{list(data.users.filter(uses).map((user) => ({ id: user.id, text: <><Link to="/users/$userId" params={{ userId: user.id }} className="link">{user.name}</Link> ({user.scopes.join(", ")})</> })))}</Detail>
  </>;
}

function Dialog({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  return <dialog ref={dialog} aria-labelledby="resource-dialog" className="modal max-w-xl" onClose={onClose}>
    <h2 id="resource-dialog" className="text-lg font-semibold [overflow-wrap:anywhere]">{title}</h2>
    {children}
  </dialog>;
}

const toScopes = (rows: string) => rows.split("\n").map((row) => row.trim()).filter(Boolean);

function CreateDialog({ onClose }: { onClose: () => void }) {
  const [audience, setAudience] = useState("");
  const [rows, setRows] = useState("");
  const refresh = useRefresh(), { push } = useToast();
  const create = useMutation({
    mutationFn: () => api.createResource({ audience: audience.trim(), scopes: toScopes(rows) }),
    onSuccess: () => { onClose(); push("success", "API resource added."); return refresh(); },
  });
  const submit = (event: FormEvent) => { event.preventDefault(); create.mutate(); };
  return <Dialog title="Add an API resource" onClose={onClose}>
    <form className="mt-4 flex flex-col gap-4" onSubmit={submit}>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Audience<input className="input font-normal" type="url" autoFocus required maxLength={2048} placeholder="https://api.example.com" value={audience} onChange={(event) => setAudience(event.target.value)} /><span className="font-normal text-ink-muted">The HTTPS address that identifies the API. It cannot be changed later.</span></label>
      <ListField label="Scopes" value={rows} onChange={setRows} required placeholder="items:read" />
      {create.error && <p role="alert" className="text-err">{create.error.message}</p>}
      <div className="flex justify-end gap-2">
        <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
        <button type="submit" className="btn btn-primary" disabled={create.isPending}>Add API resource</button>
      </div>
    </form>
  </Dialog>;
}

function ScopesDialog({ resource, onClose }: { resource: ResourceInfo; onClose: () => void }) {
  const [rows, setRows] = useState(resource.scopes.join("\n"));
  const [confirming, setConfirming] = useState(false);
  const detail = useDetail(resource.id);
  const refresh = useRefresh(), { push } = useToast();
  const scopes = toScopes(rows), removed = resource.scopes.filter((scope) => !scopes.includes(scope));
  const save = useMutation({
    mutationFn: () => api.updateResource(resource.id, { scopes }),
    onSuccess: () => { onClose(); push("success", "Scopes saved."); return refresh(); },
  });
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (removed.length && !confirming) setConfirming(true); else save.mutate();
  };
  return <Dialog title={confirming ? `Remove ${and(removed)}?` : `Scopes of ${resource.audience}`} onClose={onClose}>
    <form className="mt-4 flex flex-col gap-4" onSubmit={submit}>
      {confirming ? <>
        <p>Access tokens with {removed.length === 1 ? "this scope" : "any of these scopes"} stop working, and these clients and users lose it. Adding it back later does not restore their permissions.</p>
        <dl className="text-sm"><Affected id={resource.id} scopes={removed} /></dl>
      </> : <>
        <ListField label="Scopes" value={rows} onChange={setRows} required placeholder="items:read" />
        <p className="text-sm text-ink-muted">No client can use a new scope until you allow it on its Permissions tab.</p>
      </>}
      {save.error && <p role="alert" className="text-err">{save.error.message}</p>}
      <div className="flex justify-end gap-2">
        <button type="button" className="btn btn-secondary" onClick={confirming ? () => { save.reset(); setConfirming(false); } : onClose}>{confirming ? "Back" : "Cancel"}</button>
        <button key={String(confirming)} type="submit" className={`btn ${confirming ? "btn-danger" : "btn-primary"}`} disabled={save.isPending || (confirming && (!detail.isSuccess || detail.isFetching))}>{confirming ? "Remove and save" : "Save scopes"}</button>
      </div>
    </form>
  </Dialog>;
}

function EndDialog({ what, resource, onClose }: { what: "disable" | "delete"; resource: ResourceInfo; onClose: () => void }) {
  const detail = useDetail(resource.id);
  const refresh = useRefresh(), { push } = useToast();
  const end = useMutation<unknown>({
    mutationFn: () => what === "delete" ? api.deleteResource(resource.id) : api.updateResource(resource.id, { enabled: false }),
    onSuccess: () => { onClose(); push("success", what === "delete" ? "API resource deleted." : "API resource disabled."); return refresh(); },
  });
  return <Dialog title={`${what === "delete" ? "Delete" : "Disable"} ${resource.audience}?`} onClose={onClose}>
    <p className="my-4">{resource.overridden ? "Nothing changes for clients and users, because the configuration file has the same audience."
      : what === "delete" ? "Its access tokens stop working, and these clients and users lose their permissions for it. Creating it again does not restore them."
      : "Clients get no new access tokens for it, and existing ones stop working. Permissions are kept. If you enable it again, they apply again, and so do tokens that have not expired."}</p>
    {!resource.overridden && <dl className="mb-4 text-sm"><Affected id={resource.id} /></dl>}
    {end.error && <p role="alert" className="mb-4 text-err">{end.error.message}</p>}
    <div className="flex justify-end gap-2">
      <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
      <button type="button" className="btn btn-danger" disabled={end.isPending || !detail.isSuccess || detail.isFetching} onClick={() => end.mutate()}>{what === "delete" ? "Delete" : "Disable"}</button>
    </div>
  </Dialog>;
}
