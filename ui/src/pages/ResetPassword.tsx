import { Link, useLocation, useNavigate, useSearch } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import AuthCard from "../components/AuthCard";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";
import { api, ApiError } from "../lib/api";

export default function ResetPasswordPage() {
  const auth = useAuth();
  const { push } = useToast();
  const { redirect } = useSearch({ from: "/reset-password" });
  const navigate = useNavigate();
  // The token is in the fragment so that browsers never send it in a page request.
  const token = useLocation().hash;
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [invalid, setInvalid] = useState(!token);
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return; setError("");
    if (password !== confirm) { setError("Passwords do not match."); return; }
    setBusy(true);
    try {
      await api.resetPassword(token, password);
      await auth.refresh();
      push("success", "Password changed. Sign in with your new password.");
      await navigate({ to: "/login", search: { redirect }, replace: true });
    } catch (error) {
      if (error instanceof ApiError && error.code === "INVALID_RESET_LINK") setInvalid(true);
      else setError(error instanceof Error ? error.message : "Unable to change the password.");
    } finally { setBusy(false); }
  };
  if (invalid) return <AuthCard title="This link no longer works">
    <p role="alert" className="mb-6 text-sm leading-relaxed text-ink-muted">Reset links work once and expire quickly. Request a new one to continue.</p>
    <div className="flex flex-col gap-3"><Link to="/forgot-password" search={{ redirect }} className="btn btn-primary">Request a new link</Link></div>
  </AuthCard>;
  return <AuthCard title="Choose a new password">
    <form onSubmit={submit} className="flex flex-col gap-4">
      <p className="text-sm text-ink-muted">Use 12–128 characters. This signs you out of all devices.</p>
      <label className="flex flex-col gap-1.5 text-sm font-medium">New password<input className="input" type="password" autoComplete="new-password" required minLength={12} maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-medium">Confirm new password<input className="input" type="password" autoComplete="new-password" required minLength={12} maxLength={128} value={confirm} onChange={(e) => setConfirm(e.target.value)} /></label>
      {error && <p role="alert" className="rounded-lg bg-err-soft p-3 text-sm text-err">{error}</p>}
      <button type="submit" className="btn btn-primary mt-1" disabled={busy}>{busy ? "Changing…" : "Change password"}</button>
    </form>
  </AuthCard>;
}
