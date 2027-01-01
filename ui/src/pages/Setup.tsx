import { useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import PasswordField from "../components/PasswordField";
import SubmitButton from "../components/SubmitButton";
import { useRetryAfter } from "../hooks/useRetryAfter";
import { api, ApiError, type SetupStatus } from "../lib/api";

const LABEL = "flex flex-col gap-1.5 text-sm font-semibold";

/** Shown in place of the whole app until the server has its first administrator. */
export default function SetupPage({ status, onDone }: { status: SetupStatus; onDone: () => Promise<unknown> }) {
  const client = useQueryClient();
  const steps = ["Setup code", "Administrator", ...(status.canSaveSettings ? ["Features"] : [])];
  const last = steps.length - 1;
  const [step, setStep] = useState(0);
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
  const retry = useRetryAfter(() => setError(""));
  // The server then answers without its setup status, which opens the app.
  const finish = async () => { await onDone(); await client.refetchQueries({ queryKey: ["config"] }); };
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy || retry.wait) return; setError("");
    if (step === 1 && password !== confirm) { setError("Passwords do not match."); return; }
    if (step < last) { setStep(step + 1); return; }
    setBusy(true);
    const changed = oidc && (!status.oidcEnabled || registration || refreshTokens || passwordGrant || audience.trim() !== "" || scopes.trim() !== "");
    try {
      await api.setup({
        code, name, email, password,
        ...(status.canSaveSettings && changed ? { settings: { oidc, registration, refreshTokens, passwordGrant, audience: audience.trim(), scopes: scopes.split(/[\s,]+/).filter(Boolean) } } : {}),
      });
      await finish();
    } catch (error) {
      retry.start(error);
      setError(error instanceof Error ? error.message : "Unable to set up the server.");
      // The code is only checked at the end. Nothing else needs entering again.
      if (error instanceof ApiError && error.code === "INVALID_SETUP_CODE") setStep(0);
      // Someone else finished it, so the app may be ready.
      if (error instanceof ApiError && error.code === "ALREADY_SET_UP") await finish();
    } finally { setBusy(false); }
  };
  const option = (label: string, hint: string, checked: boolean, change: (value: boolean) => void, disabled = false) =>
    <label className="flex cursor-pointer items-center gap-4 border-b border-line py-3">
      <span className="min-w-0 flex-1 leading-snug"><span className="block text-[0.95rem] font-semibold">{label}</span><span className="text-sm text-ink-muted">{hint}</span></span>
      <input type="checkbox" role="switch" className="switch" aria-label={label} checked={checked} disabled={disabled} onChange={(e) => change(e.target.checked)} />
    </label>;
  return <AuthLayout cover={{ lead: "Set up", note: "This page is gone once the server has an administrator.", turn: step * 40 }}>
    <ol className="mb-8 flex gap-2 pr-8 text-xs font-semibold lg:pr-0" aria-label="Setup steps">
      {steps.map((name, i) => <li key={name} aria-current={i === step ? "step" : undefined} className={`flex-1 border-t-4 pt-2 ${i <= step ? "border-accent text-ink" : "border-line text-ink-faint"}`}>{name}</li>)}
    </ol>
    <form key={step} onSubmit={submit} className="flex flex-col gap-5">
      {step === 0 && <>
        <AuthTitle hint={<>It proves you run this server. Look for <code>setup_code</code> in the server's log. It changes each time the server starts.</>}>Enter the setup code</AuthTitle>
        <label className={LABEL}>Setup code<input className="input font-mono font-normal tracking-wider" autoFocus autoComplete="off" autoCapitalize="characters" spellCheck={false} required maxLength={64} value={code} onChange={(e) => setCode(e.target.value)} /></label>
      </>}
      {step === 1 && <>
        <AuthTitle hint="This person can manage apps, users and settings. You can add more administrators later.">Create the first administrator</AuthTitle>
        <label className={LABEL}>Name<input className="input font-normal" autoComplete="name" required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} /></label>
        <label className={LABEL}>Email<input className="input font-normal" type="email" autoFocus autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
        <PasswordField label="Password" value={password} onChange={setPassword} isNew />
        <PasswordField label="Confirm password" value={confirm} onChange={setConfirm} isNew confirms />
        {!status.canSaveSettings && <p className="text-sm leading-relaxed text-ink-muted">OpenID Connect is {status.oidcEnabled ? "on" : "off"}. To change this or other settings, edit the server's configuration file or environment variables, then restart it.</p>}
      </>}
      {step === 2 && <>
        <AuthTitle hint="These are saved to a new config.yaml, where you can change them later. The API is not: change it on the API resources page.">Choose what to turn on</AuthTitle>
        <div className="border-t border-line">
          {option("OpenID Connect", "Lets apps sign people in with this server.", oidc, setOidc, status.oidcEnabled)}
          {oidc && <>
            {option("Dynamic client registration", "Lets apps register themselves with a token you issue.", registration, setRegistration)}
            {option("Refresh tokens", "Lets apps stay connected without asking people to sign in again.", refreshTokens, setRefreshTokens)}
            {option("Password grant", "Legacy and not recommended. Apps handle passwords themselves.", passwordGrant, setPasswordGrant)}
          </>}
        </div>
        {oidc && <>
          <label className={LABEL}>API audience<input className="input font-normal" type="url" placeholder="https://api.example.com" maxLength={2048} value={audience} onChange={(e) => setAudience(e.target.value)} /></label>
          <label className={LABEL}>API scopes<input className="input font-normal" placeholder="items:read items:write" value={scopes} onChange={(e) => setScopes(e.target.value)} /></label>
        </>}
      </>}
      <FormError>{error}</FormError>
      <div className="flex gap-3">
        {step > 0 && <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => { setError(""); setStep(step - 1); }}>Back</button>}
        <SubmitButton label={step < last ? "Continue" : "Finish setup"} busyLabel="Setting up…" busy={busy} wait={retry.wait} />
      </div>
    </form>
  </AuthLayout>;
}
