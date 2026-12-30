import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import AuthCard from "../components/AuthCard";
import { useAuth } from "../context/AuthContext";
import { useConfig } from "../context/ConfigContext";
import { api } from "../lib/api";

export default function CreateAccountPage() {
  const auth = useAuth();
  const { ui } = useConfig();
  const { redirect } = useSearch({ from: "/create-account" });
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [sent, setSent] = useState(false);
  // Leave only once the new session is visible to the page we go to.
  useEffect(() => {
    if (auth.user) void navigate({ to: redirect, replace: true });
  }, [auth.user, redirect, navigate]);
  if (auth.user) return null;
  const back = <Link to="/login" search={{ redirect }} className="btn">Back to sign in</Link>;
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return; setError("");
    if (password !== confirm) { setError("Passwords do not match."); return; }
    setBusy(true);
    try {
      const result = await api.createAccount({ name, email, password, redirect });
      setPassword(""); setConfirm("");
      if ("user" in result) await auth.adopt(result);
      else setSent(true);
    } catch (error) { setError(error instanceof Error ? error.message : "Unable to create the account."); }
    finally { setBusy(false); }
  };
  if (!ui.selfRegistration) return <AuthCard title="Create an account">
    <p className="mb-6 text-sm leading-relaxed text-ink-muted">You cannot create an account here yourself. Contact your administrator.</p>
    <div className="flex flex-col gap-3">{back}</div>
  </AuthCard>;
  if (sent) return <AuthCard title="Check your email">
    <p role="status" className="mb-6 text-sm leading-relaxed text-ink-muted">We sent an email to <strong className="break-all text-ink">{email}</strong>. Open the link in it, in this browser, to finish creating your account. It can take a few minutes to arrive.</p>
    <div className="flex flex-col gap-3">{back}</div>
  </AuthCard>;
  return <AuthCard title="Create an account">
    <form onSubmit={submit} className="flex flex-col gap-4">
      <label className="flex flex-col gap-1.5 text-sm font-medium">Name<input className="input" autoComplete="name" required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Email<input className="input" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Password<input className="input" type="password" autoComplete="new-password" aria-describedby="password-help" required minLength={12} maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} /></label>
      <p id="password-help" className="-mt-2 text-xs text-ink-faint">Use 12–128 characters.</p>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Confirm password<input className="input" type="password" autoComplete="new-password" required minLength={12} maxLength={128} value={confirm} onChange={(e) => setConfirm(e.target.value)} /></label>
      {error && <p role="alert" className="rounded-lg bg-err-soft p-3 text-sm text-err">{error}</p>}
      <button type="submit" className="btn btn-primary mt-1" disabled={busy}>{busy ? "Creating…" : "Create account"}</button>
      {back}
    </form>
  </AuthCard>;
}
