# Postman collections

One collection per OpenID Connect or OAuth flow, with tests on every request. Each collection creates the clients, users and tokens it needs through the server's APIs, and deletes them at the end.

## Configuration

`openid-connect-server.postman_environment.json` holds the only settings:

| Variable | Value |
| --- | --- |
| `issuer` | The server's issuer URL, for example `http://localhost:8080` |
| `admin_username` | Email address of an active administrator |
| `admin_password` | That administrator's password. Don't commit it. |

The admin API must be served from the issuer URL, which is the default setup.

## Run in Postman

1. Import every JSON file in this folder.
2. Select the **OpenID Connect Server** environment and fill in the three values.
3. Open a collection and choose **Run**.

Run whole collections, in order. Later requests use values saved by earlier ones, so a request sent on its own usually fails.

## Run from the command line

With [Newman](https://github.com/postmanlabs/newman), from the repository root:

```sh
read -rs ADMIN_PASSWORD   # type the password, then press Enter
for collection in scripts/postman/*.postman_collection.json; do
  npx newman run "$collection" \
    -e scripts/postman/openid-connect-server.postman_environment.json \
    --env-var "issuer=http://localhost:8080" \
    --env-var "admin_username=admin@example.com" \
    --env-var "admin_password=$ADMIN_PASSWORD" || echo "FAILED: $collection"
done
```

## Collections

| Collection | Covers | Needs |
| --- | --- | --- |
| `01-discovery` | Metadata documents and signing keys | |
| `02-authorization-code-confidential` | Sign-in with a client secret and PKCE, UserInfo, code reuse | |
| `03-authorization-code-public` | Sign-in with PKCE only, wrong verifier, silent sign-in (`prompt=none`) | |
| `04-authorization-responses` | `form_post` responses and denied consent | |
| `05-refresh-token` | Offline access, rotation, refresh token reuse | `oauth.refreshTokensEnabled` |
| `06-client-credentials` | Machine access, scope limits, wrong secret | An enabled `oauth.resources` entry |
| `07-password-grant` | Legacy password grant and user API access | `oauth.passwordGrantEnabled` and an enabled `oauth.resources` entry |
| `08-introspection-revocation` | Introspection permission, active and revoked tokens | |
| `09-dynamic-registration` | Initial access token, registration, reading it back | `oidc.registrationEnabled` |
| `10-logout` | Logout started by an app, session and token end | |

A collection whose feature is turned off reports a skipped test and signs out without creating anything.

## Good to know

- **Sign-in limit:** the server allows 10 sign-ins per account every 15 minutes. A full run uses 9 for the administrator, so wait before repeating it. Restarting a test server also resets the limit.
- **Use a test server.** Cleanup runs even when a test fails, but stopping a run early leaves its data behind. Look for clients starting with `Postman` and users starting with `postman-`.
- **No browser or app is needed.** The redirect address `https://relying-party.test/callback` is never opened; the tests read the redirect itself.
- **Cookies are sent explicitly.** Postman's cookie jar is turned off for each request so the administrator and test user sessions stay separate.
- **ID token signatures are not verified.** The tests check the claims and algorithm only.
