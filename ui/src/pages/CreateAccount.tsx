import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import PasswordField from "../components/PasswordField";
import SubmitButton from "../components/SubmitButton";
import { useAuth } from "../context/AuthContext";
import { useConfig } from "../context/ConfigContext";
import { useRetryAfter } from "../hooks/useRetryAfter";
import { api } from "../lib/api";

const cover = { lead: "Create an account for" };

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
  const retry = useRetryAfter(() => setError(""));
  const [sent, setSent] = useState(false);
  // Leave only once the new session is visible to the page we go to.
  useEffect(() => {
    if (auth.user) void navigate({ to: redirect, replace: true });
  }, [auth.user, redirect, navigate]);
  if (auth.user) return null;
  const back = <Link to="/login" search={{ redirect }} className="btn btn-secondary">Back to sign in</Link>;
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy || retry.wait) return; setError("");
    if (password !== confirm) { setError("Passwords do not match."); return; }
    setBusy(true);
    try {
      const result = await api.createAccount({ name, email, password, redirect });
      setPassword(""); setConfirm("");
      if ("user" in result) await auth.adopt(result);
      else setSent(true);
    } catch (error) { retry.start(error); setError(error instanceof Error ? error.message : "Unable to create the account."); }
    finally { setBusy(false); }
  };
  if (!ui.selfRegistration) return <AuthLayout cover={cover}>
    <AuthTitle>Create an account</AuthTitle>
    <p className="mb-6 text-sm leading-relaxed text-ink-muted">You cannot create an account here yourself. Contact your administrator.</p>
    <div className="flex flex-col gap-3">{back}</div>
  </AuthLayout>;
  if (sent) return <AuthLayout cover={cover}>
    <AuthTitle>Check your email</AuthTitle>
    <p role="status" className="mb-6 text-sm leading-relaxed text-ink-muted">We sent an email to <strong className="break-all text-ink">{email}</strong>. Open the link in it, in this browser, to finish creating your account. It can take a few minutes to arrive.</p>
    <div className="flex flex-col gap-3">{back}</div>
  </AuthLayout>;
  return <AuthLayout cover={cover}>
    <AuthTitle>Create an account</AuthTitle>
    <form onSubmit={submit} className="flex flex-col gap-5">
      <label className="flex flex-col gap-1.5 text-sm font-semibold">Name<input className="input font-normal" autoComplete="name" required maxLength={100} value={name} onChange={(e) => setName(e.target.value)} /></label>
      <label className="flex flex-col gap-1.5 text-sm font-semibold">Email<input className="input font-normal" type="email" autoComplete="username" required maxLength={254} value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      <PasswordField label="Password" value={password} onChange={setPassword} isNew />
      <PasswordField label="Confirm password" value={confirm} onChange={setConfirm} isNew confirms />
      <FormError>{error}</FormError>
      <SubmitButton label="Create account" busyLabel="Creating…" busy={busy} wait={retry.wait} />
      {back}
    </form>
  </AuthLayout>;
}
