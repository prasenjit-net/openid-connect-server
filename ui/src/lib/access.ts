import type { Access } from "./activity";

export const app = (access: Access) => access.clientName || access.clientId;
/** Who has access, and to what: a person to an app, or a service to an API. */
export const who = (access: Access) => access.audience ? app(access) : access.userName || access.userEmail || "Deleted user";
export const what = (access: Access) => access.audience ?? app(access);

/** A search that finds this person's records with this app. */
export const accessSearch = (access: Access) => `${access.userEmail || access.userId} ${app(access)}`.slice(0, 254);

/** A search for what the audit log has about this access. Any app can copy a name, so it uses the ID. */
export const accessHistory = (access: Access) => (access.audience ? access.clientId : `${access.clientId} ${access.userEmail || access.userId}`).slice(0, 254);

export const approved = (access: Access) => access.approval?.status === "active";

/** "signed in and offline access" */
export function accessSummary(access: Access): string {
  if (access.audience) return access.tokens === 0 ? "no live tokens" : access.tokens === 1 ? "1 live token" : `${access.tokens} live tokens`;
  const has = [access.sessions > 0 && "signed in", access.refresh.length > 0 && "offline access"].filter(Boolean);
  if (has.length) return has.join(" and ");
  return access.tokens ? "access token only" : approved(access) ? "approved only" : "no access";
}

/** When access ends if nobody signs in again and no service asks for another token. */
export function accessEnds(access: Access, refreshEnabled: boolean): string | undefined {
  const ends = [access.sessions > 0 && access.session?.expiresAt, refreshEnabled && access.refresh[0]?.absoluteExpiry, access.token?.expiresAt];
  return ends.filter((end) => typeof end === "string").sort((a, b) => Date.parse(b) - Date.parse(a))[0];
}
