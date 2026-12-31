import { Link, useLocation, useNavigate, useSearch } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import AuthLayout, { AuthTitle, FormError } from "../components/AuthLayout";
import PasswordField from "../components/PasswordField";
import SubmitButton from "../components/SubmitButton";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";
import { useRetryAfter } from "../hooks/useRetryAfter";
import { api, ApiError } from "../lib/api";

const cover = { lead: "Reset your password for" };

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
  const retry = useRetryAfter(() => setError(""));
  const [invalid, setInvalid] = useState(!token);
  const submit = async (event: FormEvent) => {
    event.preventDefault(); if (busy || retry.wait) return; setError("");
    if (password !== confirm) { setError("Passwords do not match."); return; }
    setBusy(true);
    try {
      await api.resetPassword(token, password);
      await auth.refresh();
      push("success", "Password changed. Sign in with your new password.");
      await navigate({ to: "/login", search: { redirect }, replace: true });
    } catch (error) {
      if (error instanceof ApiError && error.code === "INVALID_RESET_LINK") setInvalid(true);
      else { retry.start(error); setError(error instanceof Error ? error.message : "Unable to change the password."); }
    } finally { setBusy(false); }
  };
  if (invalid) return <AuthLayout cover={cover}>
    <AuthTitle>This link no longer works</AuthTitle>
    <p role="alert" className="mb-6 text-sm leading-relaxed text-ink-muted">Reset links work once and expire quickly. Request a new one to continue.</p>
    <div className="flex flex-col gap-3"><Link to="/forgot-password" search={{ redirect }} className="btn btn-primary">Request a new link</Link></div>
  </AuthLayout>;
  return <AuthLayout cover={cover}>
    <AuthTitle>Choose a new password</AuthTitle>
    <form onSubmit={submit} className="flex flex-col gap-5">
      <p className="text-sm text-ink-muted">This signs you out of all devices.</p>
      <PasswordField label="New password" value={password} onChange={setPassword} isNew />
      <PasswordField label="Confirm new password" value={confirm} onChange={setConfirm} isNew confirms />
      <FormError>{error}</FormError>
      <SubmitButton label="Change password" busyLabel="Changing…" busy={busy} wait={retry.wait} />
    </form>
  </AuthLayout>;
}
