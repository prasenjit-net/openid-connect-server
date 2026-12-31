import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import Badge from "../components/Badge";
import Pager from "../components/Pager";
import Seal from "../components/Seal";
import { useToast } from "../context/ToastContext";
import { useDebounced } from "../hooks/useDebounced";
import { activityDate, countKinds, stepLabels, timeLeft, type AccessStep, type ActivityKind, type SignInAccess } from "../lib/activity";
import { api } from "../lib/api";
import { browserName } from "../lib/browser";
import { timeAgo } from "../lib/format";

const app = (signIn: SignInAccess) => signIn.clientName || signIn.clientId;
/** Who got access, and to what: a person to an app, or a service to an API. */
const who = (signIn: SignInAccess) => signIn.audience ? app(signIn) : signIn.userName || signIn.userEmail || signIn.userId || "Not signed in yet";
const what = (signIn: SignInAccess) => signIn.audience ?? app(signIn);

export default function AccessPage() {
  const [text, setText] = useState("");
  const [page, setPage] = useState(1);
  const q = useDebounced(text.trim());
  const { id } = useSearch({ from: "/authenticated/activity/access" });
  const navigate = useNavigate();
  const query = useQuery({ queryKey: ["activity", "access", q, page], queryFn: ({ signal }) => api.accessBySignIn({ q, page }, signal), refetchInterval: 15_000, placeholderData: keepPreviousData });
  const { data } = query;
  const current = data?.signIns.find((signIn) => signIn.id === id) ?? data?.signIns[0];
  return <div className="flex flex-col gap-5">
    <p className="max-w-prose text-ink-muted">Follow one sign-in from consent to token. Choose a step to see what ending it would take down.</p>
    {query.error && <p role="alert" className="text-err">{query.error.message}</p>}
    <div className="grid items-start gap-x-10 gap-y-7 lg:grid-cols-[minmax(0,19rem)_minmax(0,1fr)]">
      <section aria-label="Sign-ins" className="flex min-w-0 flex-col gap-3">
        <input className="input" type="search" aria-label="Search sign-ins" placeholder="Person or app" maxLength={254} value={text} onChange={(event) => { setText(event.target.value); setPage(1); }} />
        {query.isPending && <p role="status" className="text-ink-muted">Loading sign-ins…</p>}
        {data?.signIns.length === 0 && <p className="py-4 text-ink-muted">{q ? "No sign-ins match." : "No sign-ins yet. They appear here when someone signs in to an app."}</p>}
        <ul aria-busy={query.isFetching}>{data?.signIns.map((signIn) => <li key={signIn.id} className="border-b border-line">
          <button type="button" aria-pressed={signIn === current} onClick={() => void navigate({ to: "/activity/access", search: { id: signIn.id }, replace: true })} className="flex w-full cursor-pointer items-center gap-3 rounded-lg px-2 py-2.5 text-left hover:bg-surface-2 aria-pressed:bg-field">
            <Seal id={signIn.clientId} name={app(signIn)} size={36} />
            <span className="min-w-0 flex-1"><span className="block truncate font-semibold">{who(signIn)}</span><span className="block truncate text-sm text-ink-muted">{what(signIn)}</span></span>
            {signIn.startedAt && <span className="text-sm whitespace-nowrap text-ink-muted">{timeAgo(new Date(signIn.startedAt).getTime())}</span>}
          </button>
        </li>)}</ul>
        {data && data.total > 0 && <Pager page={data.page} pages={Math.ceil(data.total / data.pageSize)} total={data.total} noun={["sign-in", "sign-ins"]} busy={query.isFetching} onPage={setPage} />}
      </section>
      {current && <Steps key={current.id} signIn={current} linked={current.id === id} />}
    </div>
  </div>;
}

function detail(step: AccessStep): string {
  switch (step.kind) {
    case "consents": return step.scopes.join(", ");
    case "session": return browserName(step.device);
    case "codes": return step.status === "consumed" ? "Exchanged once" : "";
    case "id-token": return "Signed, so it can’t be recalled";
    case "tokens": return [step.audience === "userinfo" ? "For UserInfo" : step.audience && `For ${step.audience}`, step.live && step.live > 1 && `The newest of ${step.live} live tokens`].filter(Boolean).join(" · ");
    case "refresh": return step.renewed ? `Renewed ${step.renewed} ${step.renewed === 1 ? "time" : "times"}` : "";
    default: return "";
  }
}

const ending: Partial<Record<AccessStep["kind"], string>> = { transactions: "Cancel" };

function Steps({ signIn, linked }: { signIn: SignInAccess; linked: boolean }) {
  const [chosen, setChosen] = useState<AccessStep | null>(null);
  const cache = useQueryClient();
  const { push } = useToast();
  const summary = useRef<HTMLDivElement>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const preview = useQuery({ queryKey: ["activity", "preview", chosen?.kind, chosen?.id], queryFn: ({ signal }) => api.previewRevocation(chosen!.kind as ActivityKind, chosen!.id, signal), enabled: !!chosen, staleTime: 0, gcTime: 0, retry: false });
  const revoke = useMutation({
    mutationFn: (step: AccessStep) => api.revokeActivity(step.kind as ActivityKind, step.id),
    onSuccess: () => { setChosen(null); push("success", "Access ended."); },
    onSettled: () => Promise.all([["activity"], ["activity-overview"], ["clients-in-use"]].map((queryKey) => cache.invalidateQueries({ queryKey }))),
  });
  useEffect(() => { if (chosen) summary.current?.focus(); }, [chosen]);
  // On a phone the steps are below the list.
  useEffect(() => { if (linked && window.matchMedia("(max-width: 1023px)").matches) title.current?.scrollIntoView(); }, [linked]);
  const ends = chosen ? preview.data?.ends : undefined;
  const renewedBy = chosen ? preview.data?.renewedBy : undefined;
  const doomed = new Set(ends?.map((record) => record.id));
  const elsewhere = ends?.filter((record) => !signIn.steps.some((step) => step.id === record.id)) ?? [];
  const here = ends?.filter((record) => !elsewhere.includes(record)) ?? [];
  const error = revoke.error ?? preview.error;
  const client = <Link to="/clients/$clientId" params={{ clientId: signIn.clientId }} className="hover:underline">{app(signIn)}</Link>;
  return <section aria-labelledby="steps-title" className="min-w-0">
    <h2 ref={title} id="steps-title" className="mb-1 scroll-mt-20 text-xl font-bold tracking-tight [overflow-wrap:anywhere]">
      {signIn.userId ? <Link to="/users/$userId" params={{ userId: signIn.userId }} className="hover:underline">{who(signIn)}</Link> : signIn.audience ? client : who(signIn)}
      <span className="font-normal text-ink-muted"> to </span>
      {signIn.audience ?? client}
    </h2>
    <ol>{signIn.steps.map((step, i) => {
      const live = step.status === "active", ended = doomed.has(step.id);
      const more = detail(step);
      return <li key={step.id} className="grid grid-cols-[1.25rem_minmax(0,1fr)] gap-3.5">
        <span aria-hidden="true" className="relative">
          <i className={`absolute left-[9px] w-0.5 ${i === 0 ? "top-7" : "top-0"} ${i === signIn.steps.length - 1 ? "h-6" : "bottom-0"} ${ended ? "bg-err" : live ? "bg-accent" : "bg-line-strong"}`} />
          <i className={`absolute top-5 left-0 size-5 rounded-full bg-canvas ${ended ? "border-[5px] border-err" : live ? "border-[5px] border-accent" : "border-[3px] border-line-strong"}`} />
        </span>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 border-b border-line py-3.5">
          <div className="min-w-0 flex-1 basis-52">
            <h3 className={`font-semibold ${ended ? "line-through decoration-err" : ""}`}>{stepLabels[step.kind]}</h3>
            <p className="text-sm text-ink-muted [overflow-wrap:anywhere]">{activityDate(step.createdAt)}{more && ` · ${more}`}</p>
          </div>
          {live && step.expiresAt && <span className="text-sm text-ink-muted tabular-nums">{timeLeft(step.expiresAt)}</span>}
          <Badge tone={ended || step.status === "revoked" ? "err" : live ? "ok" : "neutral"}>{ended ? "will end" : step.status}</Badge>
          {step.kind === "session" && <Link className="btn btn-secondary btn-sm" to="/activity/op-sessions" search={{ q: step.id }}>View session</Link>}
          {step.canRevoke && <button type="button" className="btn btn-secondary btn-sm" aria-label={`${ending[step.kind] ?? "Revoke"} ${stepLabels[step.kind].toLowerCase()}`} aria-pressed={chosen?.id === step.id} disabled={revoke.isPending} onClick={() => { revoke.reset(); setChosen(step); }}>{ending[step.kind] ?? "Revoke"}</button>}
        </div>
      </li>;
    })}</ol>
    {chosen && <div ref={summary} tabIndex={-1} role="group" aria-label="What this ends" className="sticky bottom-4 mt-5 flex flex-wrap items-center gap-3 rounded-xl border border-line-strong bg-surface p-4 shadow-lg">
      <div className="min-w-0 flex-1 basis-72 text-sm" aria-live="polite">
        {error ? <p role="alert" className="text-err">{error.message}</p> : !ends ? <p>Working out what this ends…</p> : <>
          <p className="font-semibold">Ends {countKinds(here) || "nothing on this page"}.</p>
          {elsewhere.length > 0 && <p>Also ends {countKinds(elsewhere)} from other sign-ins to {app(signIn)}.</p>}
          {preview.data!.appSessions > 0 && <p>Their session with {app(signIn)} ends too. The app is told, if it supports that.</p>}
          {chosen.kind === "consents" && <p className="text-ink-muted">They are asked to approve again next time.</p>}
          {renewedBy && <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-2">
            <p>{app(signIn)} still has a refresh token, so it can get a new access token at any time.</p>
            <button type="button" className="btn btn-secondary btn-sm" disabled={revoke.isPending} onClick={() => setChosen(renewedBy)}>End the refresh token instead</button>
          </div>}
          {signIn.audience && <p>{app(signIn)} can get another one with its own credentials. To stop that, change <Link to="/clients/$clientId" params={{ clientId: signIn.clientId }} search={{ tab: "permissions" }} className="link">its permissions</Link>.</p>}
          {chosen.kind !== "consents" && !renewedBy && signIn.steps.some((step) => step.kind === "consents" && step.status === "active") && <p className="text-ink-muted">The consent stays, so a new sign-in can bring access back.</p>}
        </>}
      </div>
      <button type="button" className="btn btn-secondary" disabled={revoke.isPending} onClick={() => setChosen(null)}>Keep it</button>
      <button type="button" className="btn btn-danger" disabled={!ends || !!error || revoke.isPending} onClick={() => revoke.mutate(chosen)}>{revoke.isPending ? "Ending…" : ends && ends.length > 1 ? `End all ${ends.length}` : "End it"}</button>
    </div>}
  </section>;
}
