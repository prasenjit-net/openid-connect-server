import { useId, useState } from "react";
import { useConfig } from "../context/ConfigContext";
import type { User } from "../lib/api";
import type { ScopeInfo } from "../lib/oidc";
import AuthLayout, { AuthTitle, FormError } from "./AuthLayout";
import Logo from "./Logo";
import Seal from "./Seal";

const PROFILE_CLAIMS: [keyof User, string][] = [
  ["given_name", "given name"], ["family_name", "family name"], ["middle_name", "middle name"], ["nickname", "nickname"],
  ["preferred_username", "username"], ["profile", "profile page"], ["picture", "picture"], ["website", "website"],
  ["gender", "gender"], ["birthdate", "date of birth"], ["zoneinfo", "time zone"], ["locale", "language"],
];

/** What the app would receive, so that people decide about their own details and not about a category. */
function shared(scope: string, user: User): string {
  switch (scope) {
    case "openid": return "Always shared, so the app can recognise you.";
    case "profile": {
      const also = PROFILE_CLAIMS.filter(([claim]) => user[claim]).map(([, label]) => label);
      return also.length ? `${user.name}. Also your ${also.join(", ")}.` : user.name;
    }
    case "email": return user.email;
    case "phone": return user.phone_number || "You have not added one.";
    case "address": {
      const { formatted, ...parts } = user.address ?? {};
      return formatted || Object.values(parts).filter(Boolean).join(", ") || "You have not added one.";
    }
    case "offline_access": return "You can end this on the “Your sessions” page.";
    default: return scope;
  }
}

function Pair({ app, user }: { app: { id: string; name: string }; user: User }) {
  return <div aria-hidden="true" className="mb-6 flex items-center gap-3">
    <Seal id={user.id} name={user.name} kind="person" size={56} />
    <span className="h-0 w-14 border-t-2 border-dotted border-line-strong" />
    <Seal id={app.id} name={app.name} size={56} />
  </div>;
}

export default function ConsentScreen({ app, user, returnTo, selfRegistered, scopes, busy, leaving, error, onDecide }: {
  app: { id: string; name: string };
  user: User;
  returnTo?: string;
  /** The app added itself, so nobody here has checked it. */
  selfRegistered?: boolean;
  scopes: ScopeInfo[];
  busy: boolean;
  /** The decision is made and the browser is on its way back. */
  leaving: boolean;
  error: string;
  onDecide: (approve: boolean, scopes: string[]) => void;
}) {
  const { ui } = useConfig();
  const key = useId();
  const [declined, setDeclined] = useState<string[]>([]);
  const chosen = scopes.map((s) => s.scope).filter((scope) => !declined.includes(scope));
  const cover = { lead: leaving ? "Returning you to" : "Signing in to", app };
  if (leaving) return <AuthLayout cover={cover}>
    <Pair app={app} user={user} />
    <div role="status"><AuthTitle hint="If nothing happens, go back to the app yourself.">Returning you to {app.name}</AuthTitle></div>
  </AuthLayout>;
  return <AuthLayout cover={cover}>
    <p className="mb-7 flex items-center gap-2.5 text-sm font-semibold"><Logo size={28} />{ui.appName}</p>
    <Pair app={app} user={user} />
    <AuthTitle hint={<>Signed in as <strong className="text-ink [overflow-wrap:anywhere]">{user.email}</strong>.</>}>Share your details with {app.name}?</AuthTitle>
    {selfRegistered && <p className="mb-5 rounded-[10px] bg-warn-soft px-3.5 py-3 text-sm leading-relaxed text-warn"><strong>This app registered itself.</strong> Its name has not been checked. {returnTo ? <>Continue only if you recognise <strong className="[overflow-wrap:anywhere]">{returnTo}</strong>.</> : "Continue only if you trust it."}</p>}
    <ul className="mb-5 border-t border-line">
      {scopes.map(({ scope, description }) => <li key={scope} className="border-b border-line">
        <label className="flex cursor-pointer items-center gap-4 py-3.5">
          <span className="min-w-0 flex-1 leading-snug">
            <strong id={`${key}${scope}`} className="block font-semibold [overflow-wrap:anywhere]">{description || scope}</strong>
            <span id={`${key}${scope}-value`} className="text-sm text-ink-muted [overflow-wrap:anywhere]">{shared(scope, user)}</span>
          </span>
          <input type="checkbox" role="switch" className="switch" aria-labelledby={`${key}${scope}`} aria-describedby={`${key}${scope}-value`} disabled={busy || scope === "openid"} checked={!declined.includes(scope)} onChange={(e) => setDeclined(e.target.checked ? declined.filter((s) => s !== scope) : [...declined, scope])} />
        </label>
      </li>)}
    </ul>
    {returnTo && <p className="mb-5 text-sm text-ink-muted">You will be sent to <strong className="text-ink [overflow-wrap:anywhere]">{returnTo}</strong>.</p>}
    <FormError>{error}</FormError>
    <div className="mt-5 flex gap-3">
      <button type="button" className="btn btn-secondary flex-1" disabled={busy} onClick={() => onDecide(false, chosen)}>Deny</button>
      <button type="button" className="btn btn-primary flex-1" disabled={busy} onClick={() => onDecide(true, chosen)}>{busy ? "Working…" : "Approve"}</button>
    </div>
  </AuthLayout>;
}
