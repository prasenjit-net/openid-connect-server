import type { ClientMetadata } from "./clients";

/** Text inside a quoted string of JavaScript, Go or JSON. */
const quoted = (text: string) => JSON.stringify(text);
/** One argument for a POSIX shell. */
const shell = (text: string) => `'${text.replace(/'/g, `'\\''`)}'`;

export interface Snippet { name: string; code: string }

/** Code a developer can paste to use this client, or nothing for settings it does not cover. */
export function snippets(id: string, client: ClientMetadata, issuer: string, tokenEndpoint: string): Snippet[] {
  const method = client.token_endpoint_auth_method ?? "client_secret_basic";
  if (!["none", "client_secret_basic", "client_secret_post"].includes(method)) return [];
  if (!client.grant_types?.includes("authorization_code")) {
    if (!client.grant_types?.includes("client_credentials") || method === "none") return [];
    const auth = method === "client_secret_basic" ? `-u ${shell(`${id}:`)}"$CLIENT_SECRET"` : `-d client_id=${shell(id)} \\\n  -d client_secret="$CLIENT_SECRET"`;
    return [{ name: "curl", code: `curl ${shell(tokenEndpoint)} \\\n  ${auth} \\\n  -d grant_type=client_credentials \\\n  -d resource=https://api.example.com` }];
  }
  const redirect = client.redirect_uris?.[0] ?? "https://app.example.com/callback";
  const nodeAuth = { none: "client.None()", client_secret_basic: "client.ClientSecretBasic(process.env.CLIENT_SECRET)", client_secret_post: "client.ClientSecretPost(process.env.CLIENT_SECRET)" }[method];
  return [
    { name: "Node", code: `import * as client from 'openid-client'

const config = await client.discovery(
  new URL(${quoted(issuer)}),
  ${quoted(id)},
  undefined,
  ${nodeAuth},
)

// Keep these two in the visitor's session until they return.
const verifier = client.randomPKCECodeVerifier()
const state = client.randomState()

const signInURL = client.buildAuthorizationUrl(config, {
  redirect_uri: ${quoted(redirect)},
  scope: 'openid profile email',
  code_challenge: await client.calculatePKCECodeChallenge(verifier),
  code_challenge_method: 'S256',
  state,
})` },
    { name: "Go", code: `provider, err := oidc.NewProvider(ctx, ${quoted(issuer)})
if err != nil {
	return err
}
config := oauth2.Config{
	ClientID:     ${quoted(id)},${method === "none" ? "" : `\n	ClientSecret: os.Getenv("CLIENT_SECRET"),`}
	RedirectURL:  ${quoted(redirect)},
	Endpoint:     provider.Endpoint(),
	Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
}

// Keep these two in the visitor's session until they return.
verifier, state := oauth2.GenerateVerifier(), rand.Text()

signInURL := config.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))` },
  ];
}
