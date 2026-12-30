import { Link, useNavigate, useLocation, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import AuthCard from "../components/AuthCard";
import { useAuth } from "../context/AuthContext";
import { useConfig } from "../context/ConfigContext";

import { safeRedirect } from "../lib/navigation";

export default function LoginPage() {
  const auth = useAuth();
  const { ui } = useConfig();
  const search = useSearch({ from: "/login" });
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const redirect = safeRedirect(search.redirect);
  const navigate = useNavigate();
  const location = useLocation();
  useEffect(() => {
    if (auth.user && location.pathname === "/login") void navigate({ to: redirect, replace: true });
  }, [auth.user, location.pathname, redirect, navigate]);
  if (auth.user) return null;
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return;
    setBusy(true); setError("");
    try { await auth.login(email, password); setPassword(""); }
    catch (error) { setError(error instanceof Error ? error.message : "Unable to sign in."); }
    finally { setBusy(false); }
  };
  return <AuthCard title="Sign in">
      <form onSubmit={submit} className="flex flex-col gap-4">
        <label className="flex flex-col gap-1.5 text-sm font-medium">Email<input className="input" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
        <label className="flex flex-col gap-1.5 text-sm font-medium">Password<input className="input" type="password" autoComplete="current-password" required maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} /></label>
        {error && <p role="alert" className="rounded-lg bg-err-soft p-3 text-sm text-err">{error}</p>}
        <button type="submit" className="btn btn-primary mt-1" disabled={busy || auth.loading}>{busy ? "Signing in…" : "Sign in"}</button>
        {ui.passwordReset && <Link to="/forgot-password" search={{ redirect }} className="self-center text-sm text-accent hover:underline">Forgot password?</Link>}
      </form>
      <p className="mt-5 text-xs leading-relaxed text-ink-faint">{ui.selfRegistration ? <>Need an account? <Link to="/create-account" search={{ redirect }} className="text-accent hover:underline">Create one</Link></> : "Need an account? Contact your administrator."}</p>
  </AuthCard>;
}
