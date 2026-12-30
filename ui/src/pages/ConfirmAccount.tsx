import { Link, useLocation, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import AuthCard from "../components/AuthCard";
import { useAuth } from "../context/AuthContext";
import { api, ApiError } from "../lib/api";

export default function ConfirmAccountPage() {
  const auth = useAuth();
  const { redirect } = useSearch({ from: "/confirm-account" });
  const navigate = useNavigate();
  // The token is in the fragment so that browsers never send it in a page request.
  const token = useLocation().hash;
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [invalid, setInvalid] = useState(!token);
  const [confirmed, setConfirmed] = useState(false);
  // Leave only once the new session is visible to the page we go to.
  useEffect(() => {
    if (confirmed && auth.user) void navigate({ to: redirect, replace: true });
  }, [confirmed, auth.user, redirect, navigate]);
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return;
    setBusy(true); setError("");
    try {
      await auth.adopt(await api.confirmAccount(token, password));
      setConfirmed(true);
    } catch (error) {
      if (error instanceof ApiError && error.code === "INVALID_CONFIRMATION_LINK") setInvalid(true);
      else setError(error instanceof Error ? error.message : "Unable to confirm the account.");
    } finally { setBusy(false); }
  };
  if (invalid) return <AuthCard title="This link no longer works">
    <p role="alert" className="mb-6 text-sm leading-relaxed text-ink-muted">Confirmation links work once and expire. If you already confirmed your account, sign in. Otherwise, create it again.</p>
    <div className="flex flex-col gap-3"><Link to="/login" search={{ redirect }} className="btn btn-primary">Sign in</Link><Link to="/create-account" search={{ redirect }} className="btn">Create an account</Link></div>
  </AuthCard>;
  return <AuthCard title="Confirm your account">
    <form onSubmit={submit} className="flex flex-col gap-4">
      <p className="text-sm text-ink-muted">Enter the password you chose to finish creating your account.</p>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Password<input className="input" type="password" autoComplete="current-password" required maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} /></label>
      {error && <p role="alert" className="rounded-lg bg-err-soft p-3 text-sm text-err">{error}</p>}
      <button type="submit" className="btn btn-primary mt-1" disabled={busy}>{busy ? "Confirming…" : "Confirm and sign in"}</button>
    </form>
  </AuthCard>;
}
