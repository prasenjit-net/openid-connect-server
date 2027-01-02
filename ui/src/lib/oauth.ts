export interface OAuthResource { audience: string; scopes: string[]; enabled: boolean; }
/** An API as administrators see it. `managed` ones come from the configuration file, which also replaces `overridden` ones. */
export interface ResourceInfo extends OAuthResource { id: string; managed: boolean; overridden?: boolean; clientCount: number; userCount: number; createdAt?: string; updatedAt?: string; }
export interface ResourceDetail extends ResourceInfo {
 /** The clients that may request tokens with the scopes, or inspect tokens. */
 clients: { id: string; name: string; scopes: string[]; introspects: boolean }[];
 users: { id: string; name: string; email: string; scopes: string[] }[];
}
export interface OAuthSettings { resources: OAuthResource[]; passwordGrantEnabled: boolean; refreshTokensEnabled: boolean; protocolEnabled: boolean; }
export interface ResourceScopes { allowed: string[]; default: string[]; }
export interface OAuthPolicy {
 grants: string[]; resources: Record<string, ResourceScopes>; defaultResource: string;
 introspectionEnabled: boolean; introspectionAudiences: string[]; refreshInspection: boolean;
 refreshEnabled: boolean; passwordEnabled: boolean;
}
export type OAuthAccess = Record<string, string[]>;
