export interface InitialToken {
 id: string; label: string; issuedAt: string; expiresAt: string;
 /** The name is missing if that account is gone. */
 issuedBy: string; issuedByName?: string;
 maxUses: number; uses: number; status: "active" | "expired" | "consumed" | "revoked";
 /** The clients that came from it and still exist, the newest first. */
 clients: { id: string; name: string }[];
}
export interface InitialTokenList { tokens: InitialToken[]; total: number; page: number; pageSize: number; }
export interface RegistrationSettings { enabled: boolean; endpoint: string; }
