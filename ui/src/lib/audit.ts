export const auditActionLabels: Record<string, string> = {
  "user.sign_in": "Sign-in",
  "user.sign_out": "Sign-out",
  "session.end": "Sessions ended",
  "user.create": "User created",
  "user.update": "User changed",
  "user.role_change": "Role changed",
  "user.enable": "User enabled",
  "user.disable": "User disabled",
  "user.delete": "User deleted",
  "user.permissions": "User permissions changed",
  "password.change": "Password changed",
  "password.reset_send": "Password reset link sent",
  "password.reset": "Password reset",
  "email.verification_send": "Email verification link sent",
  "email.verify": "Email verified",
  "client.create": "Client created",
  "client.update": "Client changed",
  "client.delete": "Client deleted",
  "client.secret_rotate": "Client secret rotated",
  "client.permissions": "Client permissions changed",
  "registration_token.issue": "Registration token issued",
  "registration_token.revoke": "Registration token revoked",
  "token.revoke": "Token revoked",
  "token.reuse": "Token or code used twice",
  "consent.grant": "Consent given",
  "consent.refuse": "Consent refused",
  "consent.revoke": "Consent revoked",
  "authorization.revoke": "Authorization revoked",
  "resource.create": "API resource created",
  "resource.update": "API resource scopes changed",
  "resource.enable": "API resource enabled",
  "resource.disable": "API resource disabled",
  "resource.delete": "API resource deleted",
  "signing_key.create": "Signing key created",
  "signing_key.rotate": "Signing key rotated",
  "signing_key.assign": "Signing key assigned",
  "signing_key.delete": "Signing key deleted",
  "encryption_key.create": "Encryption key created",
  "encryption_key.rotate": "Encryption key rotated",
  "encryption_key.assign": "Encryption key assigned",
  "encryption_key.delete": "Encryption key deleted",
};
export interface AuditParty { kind: string; id?: string; name?: string; }
export interface AuditEntry {
  id: string; at: string; action: string; result: "success" | "failure";
  actor: AuditParty; target: AuditParty; detail?: string; address?: string; requestId?: string;
  /** The browser session that it is about, or in which it happened. */
  sessionId?: string;
}
export interface AuditList { entries: AuditEntry[]; total: number; page: number; pageSize: number; retentionHours: number; }
/** Dates are inclusive calendar days in the browser's time zone, or exact times. */
export interface AuditFilters { q: string; action: string; result: string; from: string; to: string; }

function localMidnight(day: string, offsetDays = 0): string {
  if (day.includes("T")) return new Date(day).toISOString();
  const [year, month, date] = day.split("-").map(Number);
  return new Date(year, month - 1, date + offsetDays).toISOString();
}

export function auditParams(filters: AuditFilters): URLSearchParams {
  const params = new URLSearchParams();
  for (const key of ["q", "action", "result"] as const) {
    if (filters[key]) params.set(key, filters[key]);
  }
  if (filters.from) params.set("from", localMidnight(filters.from));
  if (filters.to) params.set("to", localMidnight(filters.to, 1));
  return params;
}

/** What a date field shows for a day or an exact time. */
export function localDay(value: string): string {
  if (!value.includes("T")) return value;
  const date = new Date(value);
  return [date.getFullYear(), date.getMonth() + 1, date.getDate()].map((part) => String(part).padStart(2, "0")).join("-");
}
/** The time of day, if the value is an exact time. */
export function localTime(value: string): string {
  return value.includes("T") ? new Date(value).toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" }) : "";
}

export function retentionText(hours: number): string {
  if (hours === 0) return "Entries are kept forever.";
  const days = Math.floor(hours / 24);
  return `Entries are deleted after ${days === 1 ? "1 day" : `${days} days`}.`;
}
