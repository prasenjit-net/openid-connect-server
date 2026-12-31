export const activityKinds = ["transactions", "codes", "tokens", "consents", "refresh"] as const;
export type ActivityKind = typeof activityKinds[number];
export const activityLabels: Record<ActivityKind, string> = { transactions: "Transactions", codes: "Authorization codes", tokens: "Access tokens", consents: "Consents", refresh: "Refresh tokens" };
export interface ActivityRecord {
 grantType?: string; audience?: string; subjectKind?: string; familyId?: string; absoluteExpiry?: string; idleExpiry?: string;
 id: string; kind: ActivityKind; status: string; clientId: string; clientName: string;
 userId?: string; userName?: string; userEmail?: string; scopes: string[];
 createdAt: string | null; expiresAt: string | null; idTokenExpiresAt?: string; canRevoke: boolean;
 /** How often a refresh token was replaced by a newer one, and when last. */
 renewed?: number; renewedAt?: string;
}
export interface ActivityList { records: ActivityRecord[]; total: number; page: number; pageSize: number; }
export interface ActivityCounts { total: number; active: number; revoked: number; expired: number; completed: number; refused: number; consumed: number; }
export interface ActivityOverview { sessions?: Record<string, number>; generatedAt: string; protocolEnabled: boolean; users: number; clients: number; counts: Record<ActivityKind, ActivityCounts>; recent: ActivityRecord[]; signingKeyExpiresAt?: string; brokenClients?: { id: string; name: string }[]; failedLogouts?: number; tokenReuse?: number; }
export function activityDate(value?: string | null) { return value ? new Date(value).toLocaleString() : "—"; }

/** `live` counts a service's live tokens, of which the step is the newest. */
export interface AccessStep extends Omit<ActivityRecord, "kind"> { kind: ActivityKind | "session" | "id-token"; device?: string; live?: number }
/** `audience` is the API that a service uses, and absent for people. */
export interface SignInAccess { id: string; clientId: string; clientName: string; userId?: string; userName?: string; userEmail?: string; audience?: string; startedAt: string | null; steps: AccessStep[] }
export interface SignInAccessList { signIns: SignInAccess[]; total: number; page: number; pageSize: number }
/** `renewedBy` is a refresh token that stays and can replace the access token that ends. */
export interface RevocationPreview { ends: ActivityRecord[]; appSessions: number; renewedBy?: ActivityRecord }
export interface ClientUse { clientId: string; clientName: string; tokens: number; people: number }
/** Counts for 24 clock hours, the first beginning at `from`. */
export interface SignInHistory { from: string; succeeded: number[]; failed: number[] }

export const stepLabels: Record<AccessStep["kind"], string> = { consents: "Consent", session: "Provider session", transactions: "Sign-in request", codes: "Authorization code", "id-token": "ID token", tokens: "Access token", refresh: "Refresh token" };

/** "1 consent, 2 access tokens and 1 refresh token" */
export function countKinds(records: ActivityRecord[]): string {
 const parts = (["consents", "transactions", "codes", "tokens", "refresh"] as const).flatMap(kind => {
  const count = records.filter(record => record.kind === kind).length;
  return count ? [`${count} ${stepLabels[kind].toLowerCase()}${count === 1 ? "" : "s"}`] : [];
 });
 return parts.length < 2 ? parts.join("") : `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`;
}

export function timeLeft(until: string, now = Date.now()): string {
 const minutes = Math.ceil((new Date(until).getTime() - now) / 60_000);
 if (minutes <= 0) return "Expired";
 if (minutes < 60) return `${minutes} min left`;
 if (minutes < 48 * 60) return `${Math.floor(minutes / 60)} h left`;
 return `${Math.floor(minutes / 1440)} days left`;
}
