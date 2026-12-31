export const sessionKinds = ["op-sessions", "app-sessions", "logout-events"] as const;
export type SessionKind = typeof sessionKinds[number];
export const sessionLabels: Record<SessionKind, string> = { "op-sessions": "Provider sessions", "app-sessions": "Known app sessions", "logout-events": "Logout events" };
/** Who ended a session: the person signed in, this server, someone else, or an administrator the reader may not know. */
export interface SessionEnder { kind: "self" | "server" | "user" | "administrator"; id?: string; name?: string }
export interface SessionRecord {
 id: string; kind: SessionKind; userId: string; userName: string; clientId?: string; clientName?: string;
 opSessionId: string; status: string; current: boolean; device?: string;
 createdAt: string; lastSeenAt: string; expiresAt: string; endedAt: string; reason?: string; endedBy?: SessionEnder;
 errorCode?: string; nextAttempt?: string; history?: {at:string;httpStatus?:number;errorCode?:string}[];
 channel?: string; attempts?: number; httpStatus?: number; appCount: number; deliveryStatuses: string[];
}
export interface SessionList { records: SessionRecord[]; total: number; page: number; pageSize: number }
export interface LogoutResult { operationId?: string; localOutcome: string; deliveryStatus: string; continueTo?: string }

/** How telling an app about a sign-out went. The sign-out page has the same outcomes, in words for the person signing out. */
export const noticeLabels: Record<string, string> = {
 ended: "session ended",
 pending: "not told yet, still trying",
 delivering: "being told now",
 acknowledged: "told, and confirmed",
 failed: "could not be told",
 unconfirmed: "asked, but cannot confirm",
 browser_unavailable: "not asked, needs their browser",
 unsupported: "has no way to be told",
};
export const channelLabels: Record<string, string> = { backchannel: "From this server", frontchannel: "Through the browser" };
export const noticeErrors: Record<string, string> = {
 retry_window_expired: "Gave up after 24 hours",
 destination_changed: "The app’s sign-out address changed in the meantime",
 unsafe_destination: "The app’s sign-out address is not allowed",
 signing_unavailable: "This server could not sign the message",
 delivery_unavailable: "The app could not be reached",
 http_error: "The app answered with an error",
};

/** A channel and a status, such as "backchannel: pending", in words. */
export function noticeText(delivery: string): string {
 const [channel, status = ""] = delivery.split(": ");
 const told = noticeLabels[status] ?? delivery;
 return channelLabels[channel] ? `${channelLabels[channel]}: ${told}` : told;
}
