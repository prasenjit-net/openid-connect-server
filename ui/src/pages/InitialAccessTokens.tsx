import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { Fragment, useEffect, useRef, useState } from "react";
import Badge from "../components/Badge";
import Detail from "../components/Detail";
import IssueInitialTokenDialog from "../components/IssueInitialTokenDialog";
import Pager from "../components/Pager";
import { useToast } from "../context/ToastContext";
import { useSearchBox } from "../hooks/useSearchBox";
import { activityDate, timeLeft } from "../lib/activity";
import { api } from "../lib/api";
import { toSearch } from "../lib/filters";
import type { InitialToken } from "../lib/registration";

/** How many clients of a token its first lines name. */
const NAMED = 5;

/** The tokens that let developers register clients, and what came from each. */
export default function InitialAccessTokensPage() {
  const { q = "", page = 1 } = useSearch({ from: "/authenticated/clients/initial-access-tokens" });
  const navigate = useNavigate();
  const go = (next: { q: string; page: number }, replace = false) => void navigate({ to: "/clients/initial-access-tokens", search: toSearch(next), replace, resetScroll: false });
  const searchBox = useSearchBox(q, (q) => go({ q, page: 1 }, true));
  const [issuing, setIssuing] = useState(false);
  const [revoking, setRevoking] = useState<InitialToken>();
  const query = useQuery({ queryKey: ["initial-access-tokens", q, page], queryFn: ({ signal }) => api.registrationTokens(q, page, signal), refetchInterval: 15_000, placeholderData: keepPreviousData });
  const { data } = query;
  return <>
    <Link to="/clients" className="link self-start text-sm">← Back to client search</Link>
    <div className="flex flex-wrap items-end justify-between gap-4">
      <p className="max-w-prose text-ink-muted">With one of these, a developer can register clients without an administrator. Here is who issued each, and which clients came from it.</p>
      <button type="button" className="btn btn-primary" onClick={() => setIssuing(true)}>Issue initial access token</button>
    </div>
    <input className="input max-w-sm" type="search" aria-label="Search tokens" placeholder="Label, client, or status" maxLength={254} {...searchBox} />
    {query.isPending && <p role="status" className="text-ink-muted">Loading initial access tokens…</p>}
    {query.error && <p role="alert" className="text-err">{query.error.message}</p>}
    {data?.tokens.length === 0 && <p className="py-4 text-ink-muted">{q ? "Nothing matches." : "None yet. Issue one to let a developer register clients."}</p>}
    {!!data?.tokens.length && <ul aria-label="Initial access tokens" aria-busy={query.isFetching} className="border-b border-line">{data.tokens.map((token) => <Token key={token.id} token={token} onRevoke={() => setRevoking(token)} />)}</ul>}
    {data && data.total > 0 && <Pager page={data.page} pages={Math.ceil(data.total / data.pageSize)} total={data.total} noun={["token", "tokens"]} busy={query.isFetching} onPage={(page) => go({ q, page })} />}
    {issuing && <IssueInitialTokenDialog onClose={() => setIssuing(false)} />}
    {revoking && <RevokeDialog token={revoking} onClose={() => setRevoking(undefined)} />}
  </>;
}

function Clients({ clients }: Pick<InitialToken, "clients">) {
  return clients.map(({ id, name }, i) => <Fragment key={id}>{i > 0 && ", "}<Link to="/clients/$clientId" params={{ clientId: id }} className="link">{name}</Link></Fragment>);
}

function Token({ token, onRevoke }: { token: InitialToken; onRevoke: () => void }) {
  const { clients, status } = token;
  const active = status === "active", deleted = token.uses - clients.length;
  return <li className="border-t border-line py-5">
    <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
      <div className="min-w-0 flex-1 basis-72">
        <h2 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-semibold"><span className="min-w-0 [overflow-wrap:anywhere]">{token.label}</span><Badge tone={active ? "ok" : "neutral"}>{status}</Badge></h2>
        <p className="mt-0.5 [overflow-wrap:anywhere]">
          {token.uses} of {token.maxUses} registrations used{clients.length > 0 && <>: <Clients clients={clients.slice(0, NAMED)} />{clients.length > NAMED && ` and ${clients.length - NAMED} more`}</>}{deleted > 0 && <span className="text-ink-muted"> ({deleted} deleted since)</span>}
        </p>
        <p className="mt-0.5 text-sm text-ink-muted">Issued {activityDate(token.issuedAt)} by {token.issuedByName ? <Link to="/users/$userId" params={{ userId: token.issuedBy }} className="link">{token.issuedByName}</Link> : "a deleted user"}{active && `, ${timeLeft(token.expiresAt)}`}</p>
      </div>
      {active && <button type="button" className="btn btn-secondary btn-sm" onClick={onRevoke}>Revoke</button>}
    </div>
    <details className="mt-1 text-sm text-ink-muted">
      <summary className="w-fit cursor-pointer py-1">Details</summary>
      <dl>
        {clients.length > NAMED && <Detail label="Clients"><Clients clients={clients} /></Detail>}
        <Detail label="Valid until">{activityDate(token.expiresAt)}</Detail>
        <Detail label="Token ID">{token.id}</Detail>
        <Detail label="History"><Link to="/audit" search={{ q: token.id }} className="link">Entries in the audit log</Link></Detail>
      </dl>
    </details>
  </li>;
}

function RevokeDialog({ token, onClose }: { token: InitialToken; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const cache = useQueryClient(), { push } = useToast();
  useEffect(() => { dialog.current?.showModal(); }, []);
  const revoke = useMutation({
    mutationFn: () => api.revokeRegistrationToken(token.id),
    onSuccess: () => { onClose(); push("success", "Token revoked."); },
    onSettled: () => cache.invalidateQueries({ queryKey: ["initial-access-tokens"] }),
  });
  return <dialog ref={dialog} aria-labelledby="revoke-token" className="modal max-w-lg" onClose={onClose}>
    <h2 id="revoke-token" className="text-lg font-semibold [overflow-wrap:anywhere]">Revoke {token.label}?</h2>
    <p className="my-4">Nobody can register a client with it anymore.{token.clients.length > 0 && " The clients that came from it stay."}</p>
    {revoke.error && <p role="alert" className="mb-4 text-err">{revoke.error.message}</p>}
    <div className="flex justify-end gap-2">
      <button type="button" className="btn btn-secondary" onClick={onClose}>Cancel</button>
      <button type="button" className="btn btn-danger" disabled={revoke.isPending} onClick={() => revoke.mutate()}>Revoke token</button>
    </div>
  </dialog>;
}
