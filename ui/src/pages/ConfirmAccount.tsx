import { Link, useLocation, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import PasswordField from "../components/PasswordField";
import SubmitButton from "../components/SubmitButton";
import { useAuth } from "../context/AuthContext";
import { useRetryAfter } from "../hooks/useRetryAfter";
import { api, ApiError } from "../lib/api";

const cover = { lead: "One last step for" };

export default function ConfirmAccountPage() {
  const auth = useAuth();
  const { redirect } = useSearch({ from: "/confirm-account" });
  const navigate = useNavigate();
  // The token is in the fragment so that browsers never send it in a page request.
  const token = useLocation().hash;
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const retry = useRetryAfter(() => setError(""));
  const [invalid, setInvalid] = useState(!token);
  const [confirmed, setConfirmed] = useState(false);
  // Leave only once the new session is visible to the page we go to.
  useEffect(() => {
    if (confirmed && auth.user) void navigate({ to: redirect, replace: true });
  }, [confirmed, auth.user, redirect, navigate]);
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy || retry.wait) return;
    setBusy(true); setError("");
    try {
      await auth.adopt(await api.confirmAccount(token, password));
      setConfirmed(true);
    } catch (error) {
      if (error instanceof ApiError && error.code === "INVALID_CONFIRMATION_LINK") setInvalid(true);
      else { retry.start(error); setError(error instanceof Error ? error.message : "Unable to confirm the account."); }
    } finally { setBusy(false); }
  };
  if (invalid) return <AuthLayout cover={cover}>
    <AuthTitle>This link no longer works</AuthTitle>
    <p role="alert" className="mb-6 text-sm leading-relaxed text-ink-muted">Confirmation links work once and expire. If you already confirmed your account, sign in. Otherwise, create it again.</p>
    <div className="flex flex-col gap-3"><Link to="/login" search={{ redirect }} className="btn btn-primary">Sign in</Link><Link to="/create-account" search={{ redirect }} className="btn btn-secondary">Create an account</Link></div>
  </AuthLayout>;
  return <AuthLayout cover={cover}>
    <AuthTitle>Confirm your account</AuthTitle>
    <form onSubmit={submit} className="flex flex-col gap-5">
      <p className="text-sm text-ink-muted">Enter the password you chose to finish creating your account.</p>
      <PasswordField label="Password" value={password} onChange={setPassword} />
      <FormError>{error}</FormError>
      <SubmitButton label="Confirm and sign in" busyLabel="Confirming…" busy={busy} wait={retry.wait} />
    </form>
  </AuthLayout>;
}
