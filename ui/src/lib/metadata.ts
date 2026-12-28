/** A published metadata document. Fields depend on the server's configuration. */
export type ServerMetadata = Record<string, unknown>;
export type JsonWebKey = Record<string, unknown> & { kid?: string; kty?: string; alg?: string; use?: string };
export interface JsonWebKeySet { keys: JsonWebKey[] }

const WORDS: Record<string, string> = { uri: "URI", jwks: "JWKS", id: "ID", alg: "algorithm" };

/** "id_token_signing_alg_values_supported" → "ID token signing algorithm values supported" */
export function metadataLabel(field: string): string {
  const text = field.split("_").map((word) => WORDS[word] ?? word).join(" ");
  return text.charAt(0).toUpperCase() + text.slice(1);
}

export const prettyJson = (value: unknown) => JSON.stringify(value, null, 2);
