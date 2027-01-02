import type { JsonWebKey } from "./metadata";

export type SigningPurpose = "id_token" | "logout_token";
export const signingPurposes: { id: SigningPurpose; label: string; hint: string }[] = [
  { id: "id_token", label: "ID tokens", hint: "Tell an app who signed in." },
  { id: "logout_token", label: "Logout tokens", hint: "Tell an app that someone signed out." },
];
export const purposeLabel = (id: SigningPurpose) => signingPurposes.find((purpose) => purpose.id === id)?.label ?? id;

interface KeyBase { label?: string; createdAt: string; retiredAt?: string }
/** Never has the private part. */
export interface SigningKey extends KeyBase {
  kid: string; notAfter: string; retired: boolean;
  purposes: SigningPurpose[]; algorithm: string; bits: number;
  jwk: JsonWebKey; publicKey: string; certificate: string;
}
/** `secrets` counts the client secrets that the key encrypts now. */
export interface EncryptionKey extends KeyBase { id: string; active: boolean; secrets: number }
export interface KeyList {
  /** `tokenSeconds` is how long an ID token lasts. */
  signing: { enabled: boolean; keys: SigningKey[]; tokenSeconds: number };
  /** `unencrypted` counts client secrets that an earlier release stored without encryption. */
  encryption: { keys: EncryptionKey[]; unencrypted: number };
}

export const isExpired = (key: SigningKey) => new Date(key.notAfter).getTime() <= Date.now();
export const keyName = (key: { label?: string }, id: string) => key.label || `Key ${id.slice(0, 8)}`;
/** When the last ID token that a retired key signed expires, if that is still to come. */
export function neededUntil(key: SigningKey, tokenSeconds: number): Date | undefined {
  if (!key.retiredAt) return undefined;
  const until = new Date(new Date(key.retiredAt).getTime() + tokenSeconds * 1000);
  return until.getTime() > Date.now() ? until : undefined;
}
