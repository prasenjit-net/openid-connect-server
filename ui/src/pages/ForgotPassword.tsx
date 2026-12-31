import { Link, useSearch } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import SubmitButton from "../components/SubmitButton";
import { useRetryAfter } from "../hooks/useRetryAfter";
import { api } from "../lib/api";

const cover = { lead: "Reset your password for" };

export default function ForgotPasswordPage() {
  const { redirect } = useSearch({ from: "/forgot-password" });
  const [email, setEmail] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const retry = useRetryAfter(() => setError(""));
  const [sent, setSent] = useState(false);
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy || retry.wait) return;
    setBusy(true); setError("");
    try { await api.requestPasswordReset(email, redirect); setSent(true); }
    catch (error) { retry.start(error); setError(error instanceof Error ? error.message : "Unable to request a password reset."); }
    finally { setBusy(false); }
  };
  const back = <Link to="/login" search={{ redirect }} className="btn btn-secondary">Back to sign in</Link>;
  if (sent) return <AuthLayout cover={cover}>
    <AuthTitle>Check your email</AuthTitle>
    <p role="status" className="mb-6 text-sm leading-relaxed text-ink-muted">If an account uses <strong className="break-all text-ink">{email}</strong>, we sent it a link to choose a new password. It can take a few minutes to arrive. Open it in this browser to continue where you left off.</p>
    <div className="flex flex-col gap-3">{back}</div>
  </AuthLayout>;
  return <AuthLayout cover={cover}>
    <AuthTitle>Reset your password</AuthTitle>
    <form onSubmit={submit} className="flex flex-col gap-5">
      <label className="flex flex-col gap-1.5 text-sm font-semibold">Email<input className="input font-normal" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      <FormError>{error}</FormError>
      <SubmitButton label="Email me a reset link" busyLabel="Sending…" busy={busy} wait={retry.wait} />
      {back}
    </form>
  </AuthLayout>;
}
