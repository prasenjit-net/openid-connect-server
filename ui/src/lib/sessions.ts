/** What can be ended or repeated: a browser session, an app's part of it, or telling an app about its end. */
export type SessionKind = "op-sessions" | "app-sessions" | "logout-events";
/** Who ended a session or record: the person it belongs to, this server, the app, someone else, or an administrator the reader may not know. */
export interface SessionEnder { kind: "self" | "server" | "client" | "user" | "administrator"; id?: string; name?: string }
type Status = "active" | "ended" | "expired";
/** One way in which an app is told about a sign-out. Only administrators get the reasons for a failure. */
export interface LogoutNotice {
 id: string; channel: string; status: string; at: string; attempts?: number;
 errorCode?: string; httpStatus?: number; nextAttempt?: string; canRetry?: boolean;
 history?: { at: string; httpStatus?: number; errorCode?: string }[];
}
/** An app that someone signed in to with one browser. */
export interface SessionApp {
 id: string; clientId: string; clientName: string; status: Status; createdAt: string; endedAt?: string; reason?: string; endedBy?: SessionEnder;
 notices: LogoutNotice[];
 /** Until when the app can keep using what it got in this session, also after the sign-out. */
 offlineUntil?: string;
 /** Its entry on the access page, for administrators. */
 accessId?: string;
}
/** A browser in which someone signed in. */
export interface SessionRecord {
 id: string; userId: string; userName: string; status: Status; current: boolean; device?: string;
 /** The IP address from which the browser was last seen. */
 address?: string;
 createdAt: string; lastSeenAt: string; expiresAt: string; endedAt: string; reason?: string; endedBy?: SessionEnder;
 apps?: SessionApp[];
}
export interface SessionList { records: SessionRecord[]; total: number; page: number; pageSize: number }
export interface LogoutResult { operationId?: string; localOutcome: string; deliveryStatus: string; continueTo?: string }

/** The filter of the sessions. The last two are about the apps of a session. */
export const sessionFilters: Record<string, string> = {
 active: "Signed in",
 ended: "Signed out",
 expired: "Time limit reached",
 failed: "An app could not be told",
 pending: "An app is not told yet",
};

/** How telling an app about a sign-out went. The sign-out page has the same outcomes, in words for the person signing out. */
const noticeLabels: Record<string, string> = {
 pending: "Not told yet, still trying",
 delivering: "Being told now",
 acknowledged: "Told, and confirmed",
 failed: "Could not be told",
 unconfirmed: "Asked, but cannot confirm",
 browser_unavailable: "Not asked, needs their browser",
 unsupported: "Has no way to be told",
};
export const channelLabels: Record<string, string> = { backchannel: "From this server", frontchannel: "Through the browser" };
const noticeErrors: Record<string, string> = {
 retry_window_expired: "Gave up after 24 hours",
 destination_changed: "The app’s sign-out address changed in the meantime",
 unsafe_destination: "The app’s sign-out address is not allowed",
 signing_unavailable: "This server could not sign the message",
 delivery_unavailable: "The app could not be reached",
 http_error: "The app answered with an error",
};

/** The results that count. Once an app has confirmed, it does not matter how the other way to tell it went. */
export function outcomes(notices: LogoutNotice[]): LogoutNotice[] {
 const confirmed = notices.filter((notice) => notice.status === "acknowledged");
 return confirmed.length ? confirmed : notices;
}
/** A result in words, with the way in which the app was told if there is more than one. */
export function noticeText({ channel, status }: LogoutNotice, several: boolean): string {
 const text = noticeLabels[status] ?? status;
 return several && channelLabels[channel] ? `${channelLabels[channel]}: ${text.charAt(0).toLowerCase()}${text.slice(1)}` : text;
}
/** Why telling the app did not work, if it did not. */
export const noticeProblem = ({ errorCode, httpStatus }: { errorCode?: string; httpStatus?: number }) => errorCode && `${noticeErrors[errorCode] ?? errorCode}${httpStatus ? ` (HTTP ${httpStatus})` : ""}`;
