import { useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import AuthCard from "../components/AuthCard";
import { api, ApiError, type SetupStatus } from "../lib/api";

/** Shown in place of the whole app until the server has its first administrator. */
export default function SetupPage({ status, onDone }: { status: SetupStatus; onDone: () => Promise<unknown> }) {
  const client = useQueryClient();
  const [code, setCode] = useState("");
  const [name, setName] = useState("Administrator");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [oidc, setOidc] = useState(status.oidcEnabled);
  const [registration, setRegistration] = useState(false);
  const [refreshTokens, setRefreshTokens] = useState(false);
  const [passwordGrant, setPasswordGrant] = useState(false);
  const [audience, setAudience] = useState("");
  const [scopes, setScopes] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  // The server then answers without its setup status, which opens the app.
  const finish = async () => { await onDone(); await client.refetchQueries({ queryKey: ["config"] }); };
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return; setError("");
    if (password !== confirm) { setError("Passwords do not match."); return; }
    setBusy(true);
    const changed = oidc && (!status.oidcEnabled || registration || refreshTokens || passwordGrant || audience.trim() !== "" || scopes.trim() !== "");
    try {
      await api.setup({
        code, name, email, password,
        ...(status.canSaveSettings && changed ? { settings: { oidc, registration, refreshTokens, passwordGrant, audience: audience.trim(), scopes: scopes.split(/[\s,]+/).filter(Boolean) } } : {}),
      });
      await finish();
    } catch (error) {
      setError(error instanceof Error ? error.message : "Unable to set up the server.");
      // Someone else finished it, so the app may be ready.
      if (error instanceof ApiError && error.code === "ALREADY_SET_UP") await finish();
    } finally { setBusy(false); }
  };
  const option = (label: string, checked: boolean, change: (value: boolean) => void, disabled = false) =>
    <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => change(e.target.checked)} />{label}</label>;
  return <AuthCard title="Set up this server">
    <p className="mb-6 text-sm leading-relaxed text-ink-muted">Create the first administrator to start using this server. The setup code is in the server's log, and changes each time the server starts.</p>
    <form onSubmit={submit} className="flex flex-col gap-4">
      <label className="flex flex-col gap-1.5 text-sm font-medium">Setup code<input className="input font-mono" autoComplete="off" autoCapitalize="characters" spellCheck={false} required maxLength={64} value={code} onChange={(e) => setCode(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Name<input className="input" autoComplete="name" required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Email<input className="input" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Password<input className="input" type="password" autoComplete="new-password" aria-describedby="password-help" required minLength={12} maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} /></label>
      <p id="password-help" className="-mt-2 text-xs text-ink-faint">Use 12–128 characters.</p>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Confirm password<input className="input" type="password" autoComplete="new-password" required minLength={12} maxLength={128} value={confirm} onChange={(e) => setConfirm(e.target.value)} /></label>
      {status.canSaveSettings ? <fieldset className="flex flex-col gap-3">
        <legend className="mb-3 text-sm font-medium">Optional settings</legend>
        {option("OpenID Connect", oidc, setOidc, status.oidcEnabled)}
        {oidc && <>
          {option("Dynamic client registration", registration, setRegistration)}
          {option("Refresh tokens", refreshTokens, setRefreshTokens)}
          {option("Password grant (legacy, not recommended)", passwordGrant, setPasswordGrant)}
          <label className="flex flex-col gap-1.5 text-sm font-medium">API audience<input className="input" type="url" placeholder="https://api.example.com" maxLength={2048} value={audience} onChange={(e) => setAudience(e.target.value)} /></label>
          <label className="flex flex-col gap-1.5 text-sm font-medium">API scopes<input className="input" placeholder="items:read items:write" value={scopes} onChange={(e) => setScopes(e.target.value)} /></label>
        </>}
        <p className="text-xs text-ink-faint">These are saved to a new config.yaml. You can change them there later.</p>
      </fieldset> : <p className="text-xs leading-relaxed text-ink-faint">OpenID Connect is {status.oidcEnabled ? "on" : "off"}. To change this or other settings, edit the server's configuration file or environment variables, then restart it.</p>}
      {error && <p role="alert" className="rounded-lg bg-err-soft p-3 text-sm text-err">{error}</p>}
      <button type="submit" className="btn btn-primary mt-1" disabled={busy}>{busy ? "Setting up…" : "Finish setup"}</button>
    </form>
  </AuthCard>;
}
