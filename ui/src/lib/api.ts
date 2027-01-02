import type { SessionKind, SessionList, LogoutResult } from "./sessions";
import type { OAuthSettings, OAuthPolicy, OAuthAccess, ResourceDetail, ResourceInfo } from "./oauth";
import type { InitialToken, InitialTokenList, RegistrationSettings } from "./registration";
import type { PaletteId } from "./palettes";
import type { AccessList, AccessPart, ActivityKind, ActivityList, ActivityOverview, ClientUse, RevocationPreview, SignInHistory } from "./activity";
import { auditParams, type AuditFilters, type AuditList } from "./audit";
import type { ClientMetadata, ClientList, ClientResult, OIDCClient } from "./clients";
import type { TransactionView } from "./oidc";
import type { KeyList, SigningPurpose } from "./keys";
import type { JsonWebKeySet, ServerMetadata } from "./metadata";
import type { SignInRequestList } from "./signInRequests";
export interface UiConfig {
  appName: string;
  tagline: string;
  theme?: PaletteId;
  defaultTheme: "light" | "dark" | "auto";
  repoUrl?: string | null;
  /** True when the server can email password reset links. */
  passwordReset?: boolean;
  /** True when the server can email verification links. */
  emailVerification?: boolean;
  /** True when people can create their own accounts. */
  selfRegistration?: boolean;
}

/** Present only while the server has no users. */
export interface SetupStatus { canSaveSettings: boolean; oidcEnabled: boolean; }
export interface SetupInput {
  code: string; name: string; email: string; password: string;
  settings?: { oidc: boolean; registration: boolean; refreshTokens: boolean; passwordGrant: boolean; audience: string; scopes: string[] };
}

export interface ServerConfig {
  setup?: SetupStatus;
  ui: UiConfig;
  version: string;
  startedAtMs: number;
}

export type Role = "user" | "admin";
export interface ProfileClaims {
 given_name?: string; family_name?: string; middle_name?: string; nickname?: string;
 preferred_username?: string; profile?: string; picture?: string; website?: string;
 gender?: string; birthdate?: string; zoneinfo?: string; locale?: string; phone_number?: string;
 address?: { formatted?: string; street_address?: string; locality?: string; region?: string; postal_code?: string; country?: string };
 custom_attributes?: Record<string, unknown>;
}
export interface ProfileInput extends ProfileClaims { name: string; email: string; }
export interface User extends ProfileClaims {
 sub?: string; updated_at?: number; email_verified?: boolean; phone_number_verified?: boolean;
  id: string; name: string; email: string; role: Role; active: boolean;
  createdAt: string; updatedAt: string;
}
export interface Session { user: User; csrfToken: string; expiresAt: string; }
/** Without `email_verified`, the server keeps the current value, or clears it if the email changes. */
export interface UserInput extends ProfileClaims { email_verified?: boolean; phone_number_verified?: boolean; name: string; email: string; role: Role; active: boolean; }
export interface UserList { users: User[]; total: number; page: number; pageSize: number; }
let csrfToken: string | null = null;
export function setCSRFToken(token: string | null) { csrfToken = token; }

export class ApiError extends Error {
  readonly code: string;
  readonly status: number;
  /** Seconds to wait before trying again, when the server said. */
  readonly retryAfter?: number;

  constructor(code: string, status: number, message: string, retryAfter?: number) {
    super(message);
    this.name = "ApiError";
    this.code = code;
    this.status = status;
    this.retryAfter = retryAfter;
  }
}

async function send(path: string, init?: RequestInit): Promise<Response> {
  let res: Response;
  try {
    res = await fetch(path, {
      ...init,
      credentials: "same-origin",
      headers: {
        "Content-Type": "application/json",
        ...(csrfToken && init?.method && init.method !== "GET" ? { "X-CSRF-Token": csrfToken } : {}),
        ...(init?.headers as Record<string, string> | undefined),
      },
    });
  } catch {
    throw new ApiError("NETWORK", 0, "Cannot reach the server");
  }

  if (!res.ok) {
    // Prefer the backend's { error: { code, message } } envelope.
    let code = `HTTP_${res.status}`;
    let message = res.statusText || "Request failed";
    try {
      const body = (await res.json()) as {
        error?: { code?: string; message?: string };
      };
      if (body.error) {
        code = body.error.code ?? code;
        message = body.error.message ?? message;
      }
    } catch {
      /* body was not JSON — keep the status text */
    }
    if (res.status === 401 && path !== "/api/auth/login" && path !== "/api/auth/session") {
      window.dispatchEvent(new Event("session-expired"));
    }
    const retryAfter = Number(res.headers.get("Retry-After"));
    throw new ApiError(code, res.status, message, retryAfter > 0 ? retryAfter : undefined);
  }

  return res;
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await send(path, init);
  if (res.status === 204) {
    return undefined as T;
  }
  return (await res.json()) as T;
}

export const api = {
 // The public protocol documents. "no-cache" revalidates, because the server lets clients cache them for up to an hour.
 openidMetadata: () => request<ServerMetadata>("/.well-known/openid-configuration", { cache: "no-cache" }),
 oauthMetadata: () => request<ServerMetadata>("/.well-known/oauth-authorization-server", { cache: "no-cache" }),
 jwks: () => request<JsonWebKeySet>("/jwks", { cache: "no-cache" }),
 endUserSessions: (id: string, password: string, revokeOffline: boolean) => request<LogoutResult>(`/api/admin/users/${encodeURIComponent(id)}/sessions/logout`, {method:"POST", body:JSON.stringify({scope:"all", password, revokeOffline})}),
 /** Everyone's sessions for administrators, or your own. Status can also be "failed" or "pending", for sessions with an app that could not be told or is not told yet. */
 sessions: (admin: boolean, {q = "", status = "", page = 1}: {q?: string; status?: string; page?: number}, signal?: AbortSignal) => request<SessionList>(`/api/${admin ? "admin/activity/op-sessions" : "user/sessions"}?${new URLSearchParams({q, status, page: String(page)})}`, {signal}),
 endSession: (kind: SessionKind, id: string, admin: boolean, input: {scope?: string; password?: string; revokeOffline?: boolean} = {}) => request<LogoutResult>(admin ? `/api/admin/session-activity/${kind}/${encodeURIComponent(id)}/logout` : `/api/user/${kind === "app-sessions" ? "app-sessions" : "sessions"}${id ? "/" + encodeURIComponent(id) : ""}/logout`, {method: "POST", body: JSON.stringify(input)}),
 revokeAppAccess: (id: string, password: string) => request<LogoutResult>(`/api/user/clients/${encodeURIComponent(id)}/revoke-access`, {method: "POST", body: JSON.stringify({password, revokeOffline: true})}),
 prepareLogout: () => request<{continueTo: string}>("/api/auth/logout/prepare", {method: "POST", body: "{}"}),
 oauthSettings: () => request<OAuthSettings>("/api/admin/oauth"),
 resources: (signal?: AbortSignal) => request<{ resources: ResourceInfo[] }>("/api/admin/oauth-resources", { signal }),
 resource: (id: string, signal?: AbortSignal) => request<ResourceDetail>(`/api/admin/oauth-resources/${encodeURIComponent(id)}`, { signal }),
 createResource: (input: { audience: string; scopes: string[] }) => request<ResourceDetail>("/api/admin/oauth-resources", { method: "POST", body: JSON.stringify(input) }),
 updateResource: (id: string, change: { scopes?: string[]; enabled?: boolean }) => request<ResourceDetail>(`/api/admin/oauth-resources/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(change) }),
 deleteResource: (id: string) => request<void>(`/api/admin/oauth-resources/${encodeURIComponent(id)}`, { method: "DELETE", body: "{}" }),
 keys: (signal?: AbortSignal) => request<KeyList>("/api/admin/keys", { signal }),
 /** Without purposes, the key is published but signs nothing yet. */
 createSigningKey: (input: { label: string; purposes: SigningPurpose[] }) => request<{ id: string }>("/api/admin/keys/signing", { method: "POST", body: JSON.stringify(input) }),
 /** Creates a key that takes over everything that this one does. */
 rotateSigningKey: (id: string, label: string) => request<{ id: string }>(`/api/admin/keys/signing/${encodeURIComponent(id)}/rotate`, { method: "POST", body: JSON.stringify({ label }) }),
 assignSigningKey: (id: string, purposes: SigningPurpose[]) => request<{ id: string }>(`/api/admin/keys/signing/${encodeURIComponent(id)}/assign`, { method: "POST", body: JSON.stringify({ purposes }) }),
 deleteSigningKey: (id: string) => request<void>(`/api/admin/keys/signing/${encodeURIComponent(id)}`, { method: "DELETE", body: "{}" }),
 /** With `use`, it replaces the key in use and all client secrets are encrypted again. */
 createEncryptionKey: (input: { label: string; use: boolean }) => request<{ id: string }>("/api/admin/keys/encryption", { method: "POST", body: JSON.stringify(input) }),
 /** Also for the key already in use, to encrypt what is left. */
 assignEncryptionKey: (id: string) => request<{ id: string }>(`/api/admin/keys/encryption/${encodeURIComponent(id)}/assign`, { method: "POST", body: "{}" }),
 deleteEncryptionKey: (id: string) => request<void>(`/api/admin/keys/encryption/${encodeURIComponent(id)}`, { method: "DELETE", body: "{}" }),
 oauthPolicy: (id: string) => request<OAuthPolicy>(`/api/admin/clients/${encodeURIComponent(id)}/oauth-policy`),
 saveOAuthPolicy: (id: string, policy: OAuthPolicy) => request<OAuthPolicy>(`/api/admin/clients/${encodeURIComponent(id)}/oauth-policy`, { method: "PUT", body: JSON.stringify(policy) }),
 oauthAccess: (id: string) => request<OAuthAccess>(`/api/admin/users/${encodeURIComponent(id)}/oauth-access`),
 saveOAuthAccess: (id: string, access: OAuthAccess) => request<OAuthAccess>(`/api/admin/users/${encodeURIComponent(id)}/oauth-access`, { method: "PUT", body: JSON.stringify(access) }),
 registrationSettings: () => request<RegistrationSettings>("/api/admin/registration"),
 registrationTokens: (q: string, page: number, signal?: AbortSignal) => request<InitialTokenList>(`/api/admin/registration-tokens?${new URLSearchParams({q, page: String(page)})}`, { signal }),
 issueRegistrationToken: (input: { label: string; maxUses: number; lifetimeHours: number }) => request<{credential: InitialToken; token: string}>("/api/admin/registration-tokens", {method: "POST", body: JSON.stringify(input)}),
 revokeRegistrationToken: (id: string) => request<void>(`/api/admin/registration-tokens/${encodeURIComponent(id)}/revoke`, {method: "POST", body: "{}"}),
 issueClientRegistrationToken: (id: string) => request<{token: string}>(`/api/admin/clients/${encodeURIComponent(id)}/registration-token`, {method: "POST", body: "{}"}),
 revokeClientRegistrationToken: (id: string) => request<void>(`/api/admin/clients/${encodeURIComponent(id)}/registration-token`, {method: "DELETE"}),
  /** Records of every kind, or of one. A search for the ID of a record also finds what it led to. */
  records: ({ page, ...filters }: { kind: ActivityKind | ""; q: string; status: string; grantType: string; audience: string; page: number }, signal?: AbortSignal) => request<ActivityList>(`/api/admin/activity/records?${new URLSearchParams({ ...filters, page: String(page) })}`, { signal }),
  auditLog: (filters: AuditFilters, page: number, signal?: AbortSignal) => {
    const params = auditParams(filters);
    params.set("page", String(page));
    return request<AuditList>(`/api/admin/audit?${params}`, { signal });
  },
  exportAuditLog: async (filters: AuditFilters, format: "csv" | "json") => {
    const params = auditParams(filters);
    params.set("format", format);
    const res = await send(`/api/admin/audit/export?${params}`);
    const filename = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? `audit-log.${format}`;
    return { blob: await res.blob(), filename };
  },
  activityOverview: (signal?: AbortSignal) => request<ActivityOverview>("/api/admin/activity/overview", { signal }),
  /** Subject is "user" for people or "client" for services. Show is "approved" for people with only an approval, or "all" for ended access too. */
  access: ({ q = "", subject = "", show = "", id = "", page = 1 }: { q?: string; subject?: string; show?: string; id?: string; page?: number }, signal?: AbortSignal) => request<AccessList>(`/api/admin/activity/access?${new URLSearchParams({ q, subject, show, id, page: String(page) })}`, { signal }),
  /** Status is "waiting", "signed_in", "refused" or "unfinished". */
  signInRequests: ({ q = "", status = "", page = 1 }: { q?: string; status?: string; page?: number }, signal?: AbortSignal) => request<SignInRequestList>(`/api/admin/activity/sign-in-requests?${new URLSearchParams({ q, status, page: String(page) })}`, { signal }),
  clientsInUse: (signal?: AbortSignal) => request<{ clients: ClientUse[] }>("/api/admin/activity/clients", { signal }),
  signInHistory: (signal?: AbortSignal) => request<SignInHistory>("/api/admin/activity/sign-ins", { signal }),
  previewRevocation: (kind: ActivityKind | AccessPart, id: string, signal?: AbortSignal) => request<RevocationPreview>(`/api/admin/activity/${kind}/${encodeURIComponent(id)}/revocation`, { signal }),
  /** The app behind a sign-in request, before anyone has signed in. */
  pendingApp: (tx: string) => request<{ clientId: string; clientName: string }>(`/api/public/authorization/${encodeURIComponent(tx)}`),
  revokeActivity: (kind: ActivityKind | AccessPart, id: string) => request<void>(`/api/admin/activity/${kind}/${encodeURIComponent(id)}/revoke`, { method: "POST", body: "{}" }),
  clients: (params: { q: string; page: number }, signal?: AbortSignal) => request<ClientList>(`/api/admin/clients?${new URLSearchParams({ q: params.q, page: String(params.page) })}`, { signal }),
  client: (id: string) => request<OIDCClient>(`/api/admin/clients/${encodeURIComponent(id)}`),
  createClient: (input: ClientMetadata) => request<ClientResult>("/api/admin/clients", { method: "POST", body: JSON.stringify(input) }),
  updateClient: (id: string, input: ClientMetadata) => request<ClientResult>(`/api/admin/clients/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(input) }),
  deleteClient: (id: string) => request<void>(`/api/admin/clients/${encodeURIComponent(id)}`, { method: "DELETE", body: "{}" }),
  rotateClientSecret: (id: string) => request<ClientResult>(`/api/admin/clients/${encodeURIComponent(id)}/secret`, { method: "POST", body: "{}" }),
  session: () => request<Session>("/api/auth/session"),
  login: (email: string, password: string) => request<Session>("/api/auth/login", { method: "POST", body: JSON.stringify({ email, password }) }),
  createAccount: (input: { name: string; email: string; password: string; redirect: string }) => request<Session | { status: "verification_required" }>("/api/auth/accounts", { method: "POST", body: JSON.stringify(input) }),
  confirmAccount: (token: string, password: string) => request<Session>("/api/auth/accounts/confirm", { method: "POST", body: JSON.stringify({ token, password }) }),
  requestPasswordReset: (email: string, redirect: string) => request<{ status: string }>("/api/auth/password-reset", { method: "POST", body: JSON.stringify({ email, redirect }) }),
  resetPassword: (token: string, password: string) => request<void>("/api/auth/password-reset/confirm", { method: "POST", body: JSON.stringify({ token, password }) }),
  logout: () => request<void>("/api/auth/logout", { method: "POST", body: "{}" }),
  updateProfile: (input: ProfileInput) => request<User>("/api/user/profile", { method: "PUT", body: JSON.stringify(input) }),
  changePassword: (currentPassword: string, newPassword: string) => request<void>("/api/user/profile/password", { method: "POST", body: JSON.stringify({ currentPassword, newPassword }) }),
  sendEmailVerification: () => request<{ status: string }>("/api/user/profile/email-verification", { method: "POST", body: "{}" }),
  confirmEmailVerification: (token: string) => request<void>("/api/user/profile/email-verification/confirm", { method: "POST", body: JSON.stringify({ token }) }),
  users: (params: { q: string; role: string; status: string; page: number }, signal?: AbortSignal) => request<UserList>(`/api/admin/users?${new URLSearchParams({ ...params, page: String(params.page), pageSize: "10" })}`, { signal }),
  user: (id: string) => request<User>(`/api/admin/users/${encodeURIComponent(id)}`),
  createUser: (input: UserInput & { password: string }) => request<User>("/api/admin/users", { method: "POST", body: JSON.stringify(input) }),
  updateUser: (id: string, input: UserInput) => request<User>(`/api/admin/users/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify(input) }),
  sendPasswordReset: (id: string) => request<{ status: string }>(`/api/admin/users/${encodeURIComponent(id)}/password-reset`, { method: "POST", body: "{}" }),
  sendUserEmailVerification: (id: string) => request<{ status: string }>(`/api/admin/users/${encodeURIComponent(id)}/email-verification`, { method: "POST", body: "{}" }),
  deleteUser: (id: string) => request<void>(`/api/admin/users/${encodeURIComponent(id)}`, { method: "DELETE", body: "{}" }),
  config: () => request<ServerConfig>("/api/public/config"),
  setup: (input: SetupInput) => request<void>("/api/setup", { method: "POST", body: JSON.stringify(input) }),
  health: () => request<{ status: string; version: string }>("/api/public/health"),
  authorization: (id: string) => request<TransactionView>(`/api/user/authorization/${encodeURIComponent(id)}`),
  decideAuthorization: (id: string, input: { approve: boolean; scopes: string[] }) => request<TransactionView>(`/api/user/authorization/${encodeURIComponent(id)}/decision`, { method: "POST", body: JSON.stringify(input) }),
};
