import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useConfig } from "../context/ConfigContext";
import { useToast } from "../context/ToastContext";
import { refreshActivity } from "../lib/activity";
import { api, type User } from "../lib/api";

export default function SendPasswordReset({ user }: { user: User }) {
  const { ui } = useConfig();
  const { push } = useToast();
  const cache = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const unavailable = !ui.passwordReset ? "Configure email on the server to send password resets." : !user.active ? "This account is disabled. Enable it before sending a password reset." : "";
  const send = async () => {
    if (busy) return;
    setBusy(true); setError("");
    try {
      await api.sendPasswordReset(user.id);
      setConfirming(false);
      void refreshActivity(cache);
      push("success", `${user.name} was signed out. A reset link is being emailed to ${user.email}.`);
    } catch (error) { setError(error instanceof Error ? error.message : "Unable to send a password reset."); }
    finally { setBusy(false); }
  };
  return <section className="card">
    <h2 className="mb-3 font-semibold">Password reset</h2>
    {confirming && !unavailable ? <div role="alertdialog" aria-labelledby="reset-title" aria-describedby="reset-description">
      <h3 id="reset-title" className="font-medium">Send {user.name} a password reset?</h3>
      <p id="reset-description" className="my-3 text-sm text-ink-muted">This signs them out of all devices and revokes connected app access right away, then emails a link to <span className="break-all">{user.email}</span>. Their current password works until they choose a new one.</p>
      {error && <p role="alert" className="mb-3 text-sm text-err">{error}</p>}
      <div className="flex gap-2"><button type="button" className="btn btn-primary" disabled={busy} onClick={() => void send()}>{busy ? "Sending…" : "Sign out and send link"}</button><button type="button" className="btn btn-secondary" disabled={busy} onClick={() => setConfirming(false)}>Cancel</button></div>
    </div> : <>
      <p id="reset-help" className="mb-3 text-sm text-ink-muted">{unavailable || "Email this user a link to choose a new password."}</p>
      <button type="button" className="btn btn-secondary" aria-describedby="reset-help" disabled={!!unavailable} onClick={() => { setError(""); setConfirming(true); }}>Send password reset</button>
    </>}
  </section>;
}
