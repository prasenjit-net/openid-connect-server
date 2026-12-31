import { and } from "./format";
import type { SessionEnder } from "./sessions";

/** What a request waits for: someone to sign in, their answer, or the app to use it. Or how it ended. */
export type SignInStatus = "signing_in" | "approving" | "collecting" | "signed_in" | "refused" | "uncollected" | "cancelled" | "expired";
/** One time that an app sent someone here to sign in, and what became of it. */
export interface SignInRequest {
 id: string; status: SignInStatus; clientId: string; clientName: string; userId?: string; userName?: string; userEmail?: string;
 /** Whom the app expects to sign in. */
 loginHint?: string;
 startedAt: string; approvedAt?: string;
 /** Until when it waits, if it does. */
 waitsUntil?: string;
 /** What the app asked for, and what of that it was not given. */
 scopes: string[]; declined?: string[];
 /** What else the app demanded. A sign-in that asks nobody anything has the prompt "none". */
 prompt?: string[]; maxAge?: number; redirectUri: string;
 codeId?: string; sessionId?: string; accessId?: string;
 /** Who cancelled it and why, if that is known. */
 endedBy?: SessionEnder; reason?: string;
}
/** `keptSeconds` is how long the server keeps a request. */
export interface SignInRequestList { requests: SignInRequest[]; total: number; page: number; pageSize: number; keptSeconds: number }

export const signInFilters: Record<string, string> = { waiting: "Waiting", signed_in: "Signed in", refused: "Refused", unfinished: "Not finished" };

export const signInLabels: Record<SignInStatus, { label: string; tone?: "ok" | "err" | "info" }> = {
 signing_in: { label: "waiting for sign-in", tone: "info" },
 approving: { label: "waiting for approval", tone: "info" },
 collecting: { label: "waiting for the app", tone: "info" },
 signed_in: { label: "signed in", tone: "ok" },
 refused: { label: "refused" },
 uncollected: { label: "not used by the app", tone: "err" },
 cancelled: { label: "cancelled" },
 expired: { label: "timed out" },
};

export const requestApp = (request: SignInRequest) => request.clientName || request.clientId;
export const requestPerson = (request: SignInRequest) => request.userName || request.userEmail;

/** What a request waits for or how it ended, in a sentence or two. */
export function signInOutcome(request: SignInRequest): string {
 const app = requestApp(request), declined = request.declined ?? [];
 switch (request.status) {
  case "signing_in": return `Nobody has signed in yet.${request.loginHint ? ` ${app} expects ${request.loginHint}.` : ""}`;
  case "approving": return `They have not answered yet whether ${app} may have ${and(request.scopes)}.`;
  case "collecting": return `${app} got the answer, but not its tokens yet.`;
  case "signed_in": return `${app} got ${and(request.scopes.filter((scope) => !declined.includes(scope)))}${request.prompt?.includes("none") ? ", without asking them" : ""}.${declined.length ? ` They declined ${and(declined)}.` : ""}`;
  case "refused": return `They did not allow ${app} to sign them in.`;
  case "uncollected": return `${app} got the answer, but never exchanged it for tokens. Check what it does at its redirect address.`;
  case "cancelled":
   if (!request.reason) return "An administrator cancelled it, or their session ended.";
   if (request.reason === "revoked") return `${request.endedBy?.name || "An administrator"} cancelled it.`;
   return request.reason === "access_revoked" ? `The access of ${app} was withdrawn before they finished.` : "Their session ended before they finished.";
  case "expired": return "Nobody finished it in time.";
 }
}

/** What else the app demanded of the sign-in. */
export function signInDemands({ prompt = [], maxAge }: SignInRequest): string {
 return [
  prompt.includes("none") && "no questions",
  prompt.includes("login") && "a new sign-in",
  maxAge !== undefined && `a sign-in at most ${maxAge} ${maxAge === 1 ? "second" : "seconds"} old`,
  prompt.includes("consent") && "approval again",
 ].filter(Boolean).join(", ");
}
