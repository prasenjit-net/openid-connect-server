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
  "client.create": "Client created",
  "client.update": "Client changed",
  "client.delete": "Client deleted",
  "client.secret_rotate": "Client secret rotated",
  "client.permissions": "Client permissions changed",
  "registration_token.issue": "Registration token issued",
  "registration_token.revoke": "Registration token revoked",
  "token.revoke": "Token revoked",
  "consent.revoke": "Consent revoked",
  "authorization.revoke": "Authorization revoked",
  "signing_key.create": "Signing key created",
  "signing_key.rotate": "Signing key rotated",
};
export interface AuditParty { kind: string; id?: string; name?: string; }
export interface AuditEntry {
  id: string; at: string; action: string; result: "success" | "failure";
  actor: AuditParty; target: AuditParty; detail?: string; address?: string; requestId?: string;
}
export interface AuditList { entries: AuditEntry[]; total: number; page: number; pageSize: number; retentionHours: number; }
/** Dates are inclusive calendar days in the browser's time zone. */
export interface AuditFilters { q: string; action: string; result: string; from: string; to: string; }

function localMidnight(day: string, offsetDays = 0): string {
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

export function retentionText(hours: number): string {
  if (hours === 0) return "Entries are kept forever.";
  const days = Math.floor(hours / 24);
  return `Entries are deleted after ${days === 1 ? "1 day" : `${days} days`}.`;
}
