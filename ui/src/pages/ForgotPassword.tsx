import { Link, useSearch } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import AuthCard from "../components/AuthCard";
import { api } from "../lib/api";

export default function ForgotPasswordPage() {
  const { redirect } = useSearch({ from: "/forgot-password" });
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [sent, setSent] = useState(false);
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy) return;
    setBusy(true); setError("");
    try { await api.requestPasswordReset(email, redirect); setSent(true); }
    catch (error) { setError(error instanceof Error ? error.message : "Unable to request a password reset."); }
    finally { setBusy(false); }
  };
  const back = <Link to="/login" search={{ redirect }} className="btn">Back to sign in</Link>;
  if (sent) return <AuthCard title="Check your email">
    <p role="status" className="mb-6 text-sm leading-relaxed text-ink-muted">If an account uses <strong className="break-all text-ink">{email}</strong>, we sent it a link to choose a new password. It can take a few minutes to arrive. Open it in this browser to continue where you left off.</p>
    <div className="flex flex-col gap-3">{back}</div>
  </AuthCard>;
  return <AuthCard title="Reset your password">
    <form onSubmit={submit} className="flex flex-col gap-4">
      <label className="flex flex-col gap-1.5 text-sm font-medium">Email<input className="input" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      {error && <p role="alert" className="rounded-lg bg-err-soft p-3 text-sm text-err">{error}</p>}
      <button type="submit" className="btn btn-primary mt-1" disabled={busy}>{busy ? "Sending…" : "Email me a reset link"}</button>
      {back}
    </form>
  </AuthCard>;
}
