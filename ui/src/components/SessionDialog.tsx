import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";
import { api } from "../lib/api";
import { browserName } from "../lib/browser";
import type { SessionApp, SessionRecord } from "../lib/sessions";
import PasswordField from "./PasswordField";

/** What to end: a session, one app in it, all sessions of a person, your own others or all of them, or an app's access to you. */
export type SessionAction =
  | { what: "session" | "person"; session: SessionRecord }
  | { what: "app"; session: SessionRecord; app: SessionApp }
  | { what: "others" | "everywhere" }
  | { what: "access"; app: SessionApp };

interface Question { title: string; text: string; offline?: string; confirm: string; password?: boolean }

const and = (names: string[]) => names.length > 1 ? `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}` : names[0];

function question(action: SessionAction, admin: boolean): Question {
  switch (action.what) {
    case "session": {
      const { session } = action, browser = browserName(session.device);
      const keeping = [...new Set((session.apps ?? []).filter((app) => app.offlineUntil).map((app) => app.clientName || app.clientId))];
      return {
        title: admin ? `Sign out ${session.userName || "this person"}?` : session.current ? "Sign out of this browser?" : `Sign out of ${browser}?`,
        text: `Ends ${admin ? "their" : "your"} session in ${browser}${session.apps?.some((app) => app.status === "active") ? ", and tells its apps, as far as they support that" : ""}.`,
        offline: keeping.length ? `Also end the offline access of ${and(keeping)}` : undefined,
        confirm: "Sign out",
      };
    }
    case "app": {
      const name = action.app.clientName || action.app.clientId, person = action.session.userName || "This person";
      return {
        title: admin ? `Sign ${person} out of ${name}?` : `Sign out of ${name}?`,
        text: `${admin ? `${person} stays` : "You stay"} signed in to this server, so ${name} can sign ${admin ? "them" : "you"} in again without a password.`,
        offline: action.app.offlineUntil ? "Also end its offline access" : undefined,
        confirm: "Sign out",
      };
    }
    case "person": return { title: `Sign out ${action.session.userName} everywhere?`, text: "Ends their sessions in every browser.", offline: "Also end the offline access of all their apps", confirm: "Sign out everywhere", password: true };
    case "others": return { title: "Sign out of all other browsers?", text: "You stay signed in here.", offline: "Also end the offline access of all your apps", confirm: "Sign out others", password: true };
    case "everywhere": return { title: "Sign out everywhere?", text: "Ends your sessions in every browser, this one too.", offline: "Also end the offline access of all your apps", confirm: "Sign out everywhere", password: true };
    case "access": {
      const name = action.app.clientName || action.app.clientId;
      return { title: `End the access of ${name}?`, text: `Withdraws your approval, signs you out of ${name} in every browser and ends its offline access. It asks you again next time.`, confirm: "End access", password: true };
    }
  }
}

/** Asks before ending sessions, and for the password where the server wants it. */
export default function SessionDialog({ action, admin, onClose }: { action: SessionAction; admin: boolean; onClose: () => void }) {
  const [password, setPassword] = useState("");
  const [offline, setOffline] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const cache = useQueryClient(), auth = useAuth(), { push } = useToast();
  useEffect(() => { dialog.current?.showModal(); }, []);
  const { title, text, offline: offlineLabel, confirm, password: always } = question(action, admin);
  const end = useMutation({
    mutationFn: () => {
      const input = { password, revokeOffline: offline };
      switch (action.what) {
        case "session": return api.endSession("op-sessions", action.session.id, admin, input);
        case "app": return api.endSession("app-sessions", action.app.id, admin, input);
        case "person": return api.endUserSessions(action.session.userId, password, offline);
        case "access": return api.revokeAppAccess(action.app.clientId, password);
        default: return api.endSession("op-sessions", "", false, { ...input, scope: action.what === "others" ? "other" : "all" });
      }
    },
    onSuccess: async (result) => {
      const endsThis = action.what === "everywhere" || (action.what === "session" && action.session.current) || (action.what === "person" && action.session.userId === auth.user?.id);
      onClose();
      if (result.continueTo || endsThis) auth.forget();
      if (result.continueTo) window.location.assign(result.continueTo); // tells apps through this browser
      if (result.continueTo || endsThis) return;
      push("success", action.what === "access" ? "Access ended." : "Signed out.");
      await Promise.all([["session-activity"], ["activity"], ["activity-overview"]].map((queryKey) => cache.invalidateQueries({ queryKey })));
    },
  });
  return <dialog ref={dialog} aria-labelledby="session-dialog" className="modal max-w-lg" onClose={onClose}>
    <form className="flex flex-col gap-4" onSubmit={(event) => { event.preventDefault(); end.mutate(); }}>
      <h2 id="session-dialog" className="text-lg font-semibold [overflow-wrap:anywhere]">{title}</h2>
      <p>{text}</p>
      {offlineLabel && <label className="flex items-start gap-2.5"><input type="checkbox" className="mt-1" checked={offline} onChange={(event) => setOffline(event.target.checked)} />{offlineLabel}</label>}
      {(always || offline) && <PasswordField label="Confirm your password" value={password} onChange={setPassword} />}
      {end.error && <p role="alert" className="text-err">{end.error.message}</p>}
      <div className="flex justify-end gap-2">
        <button className="btn btn-secondary" type="button" onClick={onClose}>Cancel</button>
        <button className="btn btn-danger" type="submit" disabled={end.isPending}>{confirm}</button>
      </div>
    </form>
  </dialog>;
}
