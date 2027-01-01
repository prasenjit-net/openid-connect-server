import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { SessionEnder } from "../lib/sessions";

/** How a session or record ended, and by whom if that was not the person it belongs to. */
export default function SessionEnd({ reason, by }: { reason?: string; by?: SessionEnder }) {
  const other: ReactNode = by?.kind === "administrator" ? "an administrator"
    : by?.kind !== "user" ? undefined
    : by.id ? <Link to="/users/$userId" params={{ userId: by.id }} className="underline">{by.name || by.id}</Link>
    : "a deleted user";
  switch (reason) {
    case "sign_out": case "browser_logout": return "Signed out";
    case "user_logout": return "Signed out from “Your sessions”";
    case "admin_logout": return other ? <>Signed out by {other}</> : "Signed out";
    case "access_revoked": return other ? <>Access withdrawn by {other}</> : "Access withdrawn";
    case "revoked": return other ? <>Revoked by {other}</> : "Revoked";
    case "client_revoked": return "The app gave it back";
    case "reuse": return "A refresh token or code was used twice";
    case "account_switch": return <>{other ?? "Someone else"} signed in there instead</>;
    case "expired": return "Reached its time limit";
    case "account_security_change": return "The account’s email, password, role or status changed";
    case "client_changed": return "The app was changed or deleted";
    case "resource_changed": return "The API resource was changed or deleted";
    case "access_policy_changed": return "The account’s permissions changed";
    default: return reason;
  }
}
