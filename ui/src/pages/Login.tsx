import { Link, useNavigate, useLocation, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import PasswordField from "../components/PasswordField";
import SubmitButton from "../components/SubmitButton";
import { useAuth } from "../context/AuthContext";
import { useConfig } from "../context/ConfigContext";
import { usePendingApp } from "../hooks/usePendingApp";
import { useRetryAfter } from "../hooks/useRetryAfter";
import { safeRedirect } from "../lib/navigation";

export default function LoginPage() {
  const auth = useAuth();
  const { ui } = useConfig();
  const search = useSearch({ from: "/login" });
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const retry = useRetryAfter(() => setError(""));
  const redirect = safeRedirect(search.redirect);
  const requester = usePendingApp(redirect);
  const navigate = useNavigate();
  const location = useLocation();
  useEffect(() => {
    if (auth.user && location.pathname === "/login") void navigate({ to: redirect, replace: true });
  }, [auth.user, location.pathname, redirect, navigate]);
  if (auth.user || requester.loading) return null;
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy || retry.wait) return;
    setBusy(true); setError("");
    try { await auth.login(email, password); setPassword(""); }
    catch (error) { retry.start(error); setError(error instanceof Error ? error.message : "Unable to sign in."); }
    finally { setBusy(false); }
  };
  // The wait is for this account, so another one can try at once.
  const changeEmail = (value: string) => { setEmail(value); if (retry.wait) { retry.clear(); setError(""); } };
  return <AuthLayout cover={requester.app ? { lead: "Sign in to continue to", app: requester.app, note: `With your ${ui.appName} account` } : { lead: "Sign in to", note: ui.tagline }}>
    <AuthTitle>Sign in</AuthTitle>
    <form onSubmit={submit} className="flex flex-col gap-5">
      <label className="flex flex-col gap-1.5 text-sm font-semibold">Email<input className="input font-normal" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => changeEmail(e.target.value)} /></label>
      <PasswordField label="Password" value={password} onChange={setPassword} />
      <FormError>{error}</FormError>
      <SubmitButton label="Sign in" busyLabel="Signing in…" busy={busy} wait={retry.wait} disabled={auth.loading} />
    </form>
    <div className="mt-6 flex flex-wrap justify-between gap-x-6 gap-y-3 text-sm text-ink-muted">
      {ui.passwordReset && <Link to="/forgot-password" search={{ redirect }} className="link">Forgot password?</Link>}
      <p>{ui.selfRegistration ? <>Need an account? <Link to="/create-account" search={{ redirect }} className="link">Create one</Link></> : "Need an account? Contact your administrator."}</p>
    </div>
  </AuthLayout>;
}
