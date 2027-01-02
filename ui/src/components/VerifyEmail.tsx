import { useState } from "react";
import { useAuth } from "../context/AuthContext";
import { useConfig } from "../context/ConfigContext";
import { api, ApiError, type User } from "../lib/api";

/** Lets people prove that they control their own address. */
export default function VerifyEmail({ user }: { user: User }) {
  const auth = useAuth();
  const { ui } = useConfig();
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const [error, setError] = useState("");
  const send = async () => {
    if (busy) return;
    setBusy(true); setSent(false); setError("");
    try { await api.sendEmailVerification(); setSent(true); }
    catch (error) {
      setError(error instanceof Error ? error.message : "Unable to send a verification email.");
      // It was verified in another tab or browser.
      if (error instanceof ApiError && error.code === "EMAIL_ALREADY_VERIFIED") await auth.refresh();
    }
    finally { setBusy(false); }
  };
  return <section className="card">
    <h2 className="mb-3 font-semibold">Verify your email</h2>
    <p id="verify-help" className="mb-3 text-sm text-ink-muted">{ui.emailVerification ? <>Email a link to <span className="break-all">{user.email}</span>, then open it to prove that the address is yours. The link works once, for 24 hours.</> : "Your email is not verified. This server cannot send verification emails because email is not configured."}</p>
    {error && <p role="alert" className="mb-3 text-sm text-err">{error}</p>}
    {sent && <p role="status" className="mb-3 text-sm">A verification link is being emailed to <span className="break-all">{user.email}</span>. If it does not arrive, check your spam folder or send another one, which replaces it.</p>}
    <button type="button" className="btn btn-secondary" aria-describedby="verify-help" disabled={busy || !ui.emailVerification} onClick={() => void send()}>{busy ? "Sending…" : "Verify email"}</button>
  </section>;
}
