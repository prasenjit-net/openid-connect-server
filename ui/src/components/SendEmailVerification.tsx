import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useConfig } from "../context/ConfigContext";
import { useToast } from "../context/ToastContext";
import { refreshActivity } from "../lib/activity";
import { api, ApiError, type User } from "../lib/api";

export default function SendEmailVerification({ user, onSent }: { user: User; onSent: () => void }) {
  const { ui } = useConfig();
  const { push } = useToast();
  const cache = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const unavailable = !ui.emailVerification ? "Configure email on the server to send verification emails." : !user.active ? "This account is disabled. Enable it before sending a verification email." : "";
  const reload = async () => { cache.setQueryData(["user", user.id], await api.user(user.id)); };
  // The user may have verified the address since this page loaded, and the
  // warning below depends on it.
  const ask = async () => {
    if (busy) return;
    setBusy(true); setError("");
    try { await reload(); setConfirming(true); }
    catch (error) { setError(error instanceof Error ? error.message : "Unable to check this user."); }
    finally { setBusy(false); }
  };
  const send = async () => {
    if (busy) return;
    setBusy(true); setError("");
    const changed = () => { onSent(); void refreshActivity(cache); return reload().catch(() => undefined); };
    try {
      await api.sendUserEmailVerification(user.id);
      setConfirming(false);
      push("success", `A verification link is being emailed to ${user.email}.`);
      await changed();
    } catch (error) {
      setError(error instanceof Error ? error.message : "Unable to send a verification email.");
      // The address is already unverified, even though no email was sent.
      if (error instanceof ApiError && error.code === "EMAIL_BUSY") await changed();
    }
    finally { setBusy(false); }
  };
  return <section className="card">
    <h2 className="mb-3 font-semibold">Email verification</h2>
    {error && <p role="alert" className="mb-3 text-sm text-err">{error}</p>}
    {confirming && !unavailable ? <div role="alertdialog" aria-labelledby="verification-title" aria-describedby="verification-description">
      <h3 id="verification-title" className="font-medium">Send {user.name} a verification email?</h3>
      <p id="verification-description" className="my-3 text-sm text-ink-muted">{user.email_verified
        ? <><strong className="text-ink">Their verified email becomes unverified right away</strong>, and stays so until they open the link and sign in. Apps that need a verified email may limit their access until then. The link goes to <span className="break-all">{user.email}</span>.</>
        : <>This emails a link to <span className="break-all">{user.email}</span>. The address is verified when they open it and sign in.</>} They stay signed in.</p>
      <div className="flex gap-2"><button type="button" className="btn btn-primary" disabled={busy} onClick={() => void send()}>{busy ? "Sending…" : user.email_verified ? "Mark unverified and send link" : "Send link"}</button><button type="button" className="btn btn-secondary" disabled={busy} onClick={() => { setError(""); setConfirming(false); }}>Cancel</button></div>
    </div> : <>
      <p id="verification-help" className="mb-3 text-sm text-ink-muted">{unavailable || "Email this user a link to prove that they control their address."}</p>
      <button type="button" className="btn btn-secondary" aria-describedby="verification-help" disabled={busy || !!unavailable} onClick={() => void ask()}>Send verification email</button>
    </>}
  </section>;
}
