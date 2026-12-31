import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import Badge from "../components/Badge";
import Detail from "../components/Detail";
import Pager from "../components/Pager";
import Seal from "../components/Seal";
import { useToast } from "../context/ToastContext";
import { useSearchBox } from "../hooks/useSearchBox";
import { activityDate, refreshActivity, timeLeft } from "../lib/activity";
import { api, ApiError } from "../lib/api";
import { toSearch } from "../lib/filters";
import { requestApp, requestPerson, signInDemands, signInFilters, signInLabels, signInOutcome, type SignInRequest } from "../lib/signInRequests";

/** Each time an app sent someone here to sign in, and what became of it. */
export default function SignInRequestsPage() {
  const { q = "", status = "", page = 1 } = useSearch({ from: "/authenticated/activity/sign-in-requests" });
  const filters = { q, status, page };
  const navigate = useNavigate();
  const go = (next: Partial<typeof filters>, replace = false) => void navigate({ to: "/activity/sign-in-requests", search: toSearch({ ...filters, page: 1, ...next }), replace, resetScroll: false });
  const searchBox = useSearchBox(q, (q) => go({ q }, true));
  const [cancelling, setCancelling] = useState<SignInRequest>();
  const query = useQuery({ queryKey: ["activity", "sign-in-requests", filters], queryFn: ({ signal }) => api.signInRequests(filters, signal), refetchInterval: 15_000, placeholderData: keepPreviousData });
  const { data } = query;
  const minutes = data && Math.max(1, Math.round(data.keptSeconds / 60));
  return <div className="flex flex-col gap-5">
    <p className="max-w-prose text-ink-muted">Each time an app sent someone here to sign in: what it is waiting for, or how it ended. This is not a history, because a request is removed {minutes ? `about ${minutes === 1 ? "a minute" : `${minutes} minutes`}` : "soon"} after it began. The audit log keeps <Link to="/audit" search={{ action: "consent.grant" }} className="link">approvals</Link> and <Link to="/audit" search={{ action: "consent.refuse" }} className="link">refusals</Link> for longer.</p>
    <div className="flex flex-wrap gap-3">
      <input className="input max-w-sm min-w-56 flex-1" type="search" aria-label="Search sign-in requests" placeholder="Person or app" maxLength={254} {...searchBox} />
      <select className="input w-auto" aria-label="State" value={status} onChange={(event) => go({ status: event.target.value })}>
        <option value="">All requests</option>
        {Object.entries(signInFilters).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
    </div>
    {query.isPending && <p role="status" className="text-ink-muted">Loading sign-in requests…</p>}
    {query.error && <p role="alert" className="text-err">{query.error.message}</p>}
    {data?.requests.length === 0 && <p className="py-4 text-ink-muted">{q || status ? "Nothing matches." : "No app has asked anyone to sign in lately."}</p>}
    {!!data?.requests.length && <ul aria-label="Sign-in requests" aria-busy={query.isFetching} className="border-b border-line">{data.requests.map((request) => <Request key={request.id} request={request} onCancel={() => setCancelling(request)} />)}</ul>}
    {data && data.total > 0 && <Pager page={data.page} pages={Math.ceil(data.total / data.pageSize)} total={data.total} noun={["request", "requests"]} busy={query.isFetching} onPage={(page) => go({ page })} />}
    {cancelling && <CancelDialog request={cancelling} onClose={() => setCancelling(undefined)} />}
  </div>;
}

function Request({ request, onCancel }: { request: SignInRequest; onCancel: () => void }) {
  const app = requestApp(request), person = requestPerson(request);
  const { label, tone } = signInLabels[request.status];
  const demands = signInDemands(request);
  return <li className="border-t border-line py-5">
    <div className="flex flex-wrap items-start gap-x-4 gap-y-3">
      {person ? <Seal id={request.userId!} name={person} kind="person" size={40} /> : <Seal id={request.clientId} name={app} size={40} />}
      <div className="min-w-0 flex-1 basis-72">
        <h2 className="flex flex-wrap items-center gap-x-2.5 gap-y-1 font-semibold">
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {person ? <Link to="/users/$userId" params={{ userId: request.userId! }} className="hover:underline">{person}</Link> : "Someone"}
            <span className="font-normal text-ink-muted"> to </span>
            <Link to="/clients/$clientId" params={{ clientId: request.clientId }} className="hover:underline">{app}</Link>
          </span>
          <Badge tone={tone}>{label}</Badge>
        </h2>
        <p className="mt-0.5 max-w-prose [overflow-wrap:anywhere]">{signInOutcome(request)}</p>
        <p className="mt-0.5 flex flex-wrap gap-x-3 text-sm text-ink-muted">
          <span>Began {activityDate(request.startedAt)}{request.waitsUntil && `, ${timeLeft(request.waitsUntil)}`}</span>
          {request.accessId && <Link to="/activity/access" search={{ id: request.accessId, show: "all" }} className="link">View access</Link>}
          {request.sessionId && <Link to="/activity/sessions" search={{ q: request.sessionId }} className="link">View session</Link>}
        </p>
      </div>
      {request.waitsUntil && <button type="button" className="btn btn-secondary btn-sm" onClick={onCancel}>Cancel</button>}
    </div>
    <details className="mt-1 text-sm text-ink-muted sm:ml-14">
      <summary className="w-fit cursor-pointer py-1">Details</summary>
      <dl>
        <Detail label="Asked for">{request.scopes.join(", ")}</Detail>
        {demands && <Detail label="Demanded">{demands}</Detail>}
        {request.approvedAt && <Detail label="Answered">{activityDate(request.approvedAt)}</Detail>}
        <Detail label="Returns to">{request.redirectUri}</Detail>
        <Detail label="Records"><Link to="/activity/records" search={{ q: request.id }} className="link">The request and what it led to</Link></Detail>
      </dl>
    </details>
  </li>;
}

function CancelDialog({ request, onClose }: { request: SignInRequest; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const cache = useQueryClient(), { push } = useToast();
  useEffect(() => { dialog.current?.showModal(); }, []);
  const cancel = useMutation({
    // Once it is answered, what the app got is a code.
    mutationFn: () => request.status === "collecting" ? api.revokeActivity("codes", request.codeId!) : api.revokeActivity("transactions", request.id),
    onSuccess: () => { onClose(); push("success", "Request cancelled."); },
    onSettled: () => refreshActivity(cache),
  });
  const movedOn = cancel.error instanceof ApiError && cancel.error.code === "ACTIVITY_NOT_ACTIVE";
  return <dialog ref={dialog} aria-labelledby="cancel-request" className="modal max-w-lg" onClose={onClose}>
    <h2 id="cancel-request" className="text-lg font-semibold">Cancel this request?</h2>
    <p className="my-4 [overflow-wrap:anywhere]">{requestApp(request)} cannot finish this sign-in anymore. {requestPerson(request) ?? "The person"} can start again from the app.</p>
    {cancel.error && <p role="alert" className="mb-4 text-err">{movedOn ? "It has moved on in the meantime, so there is nothing left to cancel." : cancel.error.message}</p>}
    <div className="flex justify-end gap-2">
      <button type="button" className="btn btn-secondary" onClick={onClose}>{movedOn ? "Close" : "Keep it"}</button>
      {!movedOn && <button type="button" className="btn btn-danger" disabled={cancel.isPending} onClick={() => cancel.mutate()}>Cancel request</button>}
    </div>
  </dialog>;
}
