import type { QueryClient } from "@tanstack/react-query";
import { and } from "./format";
import type { SessionEnder } from "./sessions";

export const activityKinds = ["transactions", "codes", "tokens", "consents", "refresh"] as const;
export type ActivityKind = typeof activityKinds[number];
export const activityLabels: Record<ActivityKind, string> = { transactions: "Sign-in requests", codes: "Authorization codes", tokens: "Access tokens", consents: "Consents", refresh: "Refresh tokens" };
export interface ActivityRecord {
 grantType?: string; audience?: string; subjectKind?: string; familyId?: string; absoluteExpiry?: string; idleExpiry?: string;
 id: string; kind: ActivityKind; status: string; clientId: string; clientName: string;
 userId?: string; userName?: string; userEmail?: string; scopes: string[];
 createdAt: string | null; expiresAt: string | null; idTokenExpiresAt?: string; canRevoke: boolean;
 /** How often a refresh token was replaced by a newer one, and when last. */
 renewed?: number; renewedAt?: string;
 /** The browser session it belongs to. */
 sessionId?: string;
 /** When, by whom and why it ended before its time was up, if that is known. */
 endedAt?: string; endedBy?: SessionEnder; reason?: string;
 /** The records that made this one possible and are still there, and the number of those that have this one in theirs. */
 cameFrom?: { kind: ActivityKind; id: string }[]; ledTo?: number;
}
export interface ActivityList { records: ActivityRecord[]; total: number; page: number; pageSize: number; }
export interface ActivityCounts { total: number; active: number; revoked: number; expired: number; completed: number; refused: number; consumed: number; }
export interface ActivityOverview { sessions?: Record<string, number>; generatedAt: string; protocolEnabled: boolean; users: number; clients: number; counts: Record<ActivityKind, ActivityCounts>; recent: ActivityRecord[]; signingKeyExpiresAt?: string; brokenClients?: { id: string; name: string }[]; failedLogouts?: number; tokenReuse?: number; }
export function activityDate(value?: string | null) { return value ? new Date(value).toLocaleString() : "—"; }

/** A person's session with an app, in one browser. `id` is that of the provider session. */
export interface AccessSession { id: string; device?: string; startedAt: string; expiresAt?: string; endedAt?: string; reason?: string; endedBy?: SessionEnder }
/** What an app can do for one person, or what a service can do at one API, its `audience`. */
export interface Access {
 id: string; clientId: string; clientName: string; userId?: string; userName?: string; userEmail?: string; audience?: string;
 active: boolean; lastAt: string | null; approval?: ActivityRecord;
 /** The newest open session, or the one that ended last. `sessions` counts the open ones. */
 session?: AccessSession; sessions: number;
 /** Live refresh tokens, the longest-lasting first. */
 refresh: ActivityRecord[];
 /** The refresh token that was revoked last, if none is live. */
 endedRefresh?: ActivityRecord;
 /** The number of live access tokens, and the newest of them. */
 tokens: number; token?: ActivityRecord;
}
/** `selected` is the entry with the ID that was asked for, also if the filters leave it out. */
export interface AccessList { access: Access[]; selected?: Access; total: number; page: number; pageSize: number; refreshEnabled: boolean }
/** What can be ended at once: everything, or the refresh tokens with what they got. */
export type AccessPart = "access" | "offline";
/** `renewedBy` is a refresh token that stays and can replace the access token that ends. */
export interface RevocationPreview { ends: ActivityRecord[]; appSessions: number; renewedBy?: ActivityRecord }
export interface ClientUse { clientId: string; clientName: string; tokens: number; people: number }
/** Counts for 24 clock hours, the first beginning at `from`. */
export interface SignInHistory { from: string; succeeded: number[]; failed: number[] }

export const recordNames: Record<ActivityKind, string> = { consents: "consent", transactions: "sign-in request", codes: "authorization code", tokens: "access token", refresh: "refresh token" };

/** Loads everything that shows access and sessions again, after a change that can end them. */
export const refreshActivity = (cache: QueryClient) => Promise.all([["activity"], ["activity-overview"], ["clients-in-use"], ["session-activity"]].map((queryKey) => cache.invalidateQueries({ queryKey })));

/** "1 consent, 2 access tokens and 1 refresh token" */
export function countKinds(records: ActivityRecord[]): string {
 const parts = (["consents", "transactions", "codes", "tokens", "refresh"] as const).flatMap(kind => {
  const count = records.filter(record => record.kind === kind).length;
  return count ? [`${count} ${recordNames[kind]}${count === 1 ? "" : "s"}`] : [];
 });
 return and(parts);
}

export function timeLeft(until: string, now = Date.now()): string {
 const minutes = Math.ceil((new Date(until).getTime() - now) / 60_000);
 if (minutes <= 0) return "Expired";
 if (minutes < 60) return `${minutes} min left`;
 if (minutes < 48 * 60) return `${Math.floor(minutes / 60)} h left`;
 return `${Math.floor(minutes / 1440)} days left`;
}
