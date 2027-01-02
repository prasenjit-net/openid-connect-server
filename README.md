<img src="ui/public/favicon.svg" alt="" width="72" height="72">

# OpenID Connect Server

OpenID Connect Server is a Go application with an embedded React administration console. The console includes cookie-based login, admin user management, profiles, password changes, and appearance settings.

Repository: https://github.com/prasenjit-net/openid-connect-server

## Upgrading from the previous repository name

The repository, Go module, and executable are now named `openid-connect-server`.
Update Git remotes to `https://github.com/prasenjit-net/openid-connect-server.git`
and service definitions or scripts to use the new executable name. Keep the
existing `storage.dataDir`: it contains identity data and encryption/signing keys.
Saved browser theme and sidebar preferences migrate automatically.

The MongoDB default for new installations is now `openid_connect_server`. If an
existing installation used the previous default, explicitly set
`storage.mongodb.database: opened_connect_server` (or
`APP_STORAGE_MONGODB_DATABASE=opened_connect_server`) before upgrading to keep
using that database. Changing the application name does not migrate database
contents. Existing PostgreSQL DSNs remain valid without renaming their databases.

## What You Get

- `serve`, `init`, `keys`, `healthcheck`, and `version` CLI commands
- A small, non-root container image for amd64 and arm64
- `chi`-based API routing under `/api`
- User/admin roles enforced in the API and UI
- Argon2id passwords and expiring, revocable cookie sessions
- Identity storage behind a transactional interface, with JSON file, PostgreSQL, and MongoDB backends
- An OpenID Connect provider (authorization code + PKCE, discovery, JWKS, UserInfo) alongside the management API
- UI configuration at `/api/public/config` and a health check at `/api/public/health`
- Embedded React build via Go `embed`
- Development mode with Vite proxy support
- An audit log of sign-ins and security changes, with filters and export
- Structured logging with `slog`
- Optional Prometheus metrics on a separate address
- GitHub Actions for lint, test, and build

## Folder Structure

```text
.
├── .github/
│   └── workflows/
├── cmd/
│   └── app/
├── docs/                 # design/implementation plans and reviews
├── example-rp/           # standalone OIDC relying-party test harness
├── internal/
│   ├── accountmail/      # password reset, verification and security emails
│   ├── api/
│   ├── config/
│   ├── identity/         # Store interface + FileStore/PostgresStore/MongoStore
│   ├── logging/
│   ├── metrics/          # Prometheus metrics
│   ├── oidc/
│   ├── server/
│   └── version/
├── ui/
│   ├── dist/
│   ├── public/
│   └── src/
├── .env.example
├── compose.yaml          # example container deployment with PostgreSQL
├── config.yaml
├── Dockerfile
├── main.go
├── ui_embed.go
├── Makefile
└── README.md
```

## How Embedding Works

1. The frontend lives in `ui/`.
2. `npm run build` writes the production bundle to `ui/dist`.
3. `ui_embed.go` embeds `ui/dist` into the Go binary.
4. The server mounts API routes under `/api` and serves the React SPA for every other route.

That gives you one deployment artifact: the compiled Go executable.

## Development Workflow

### Prerequisites

- Go 1.23+
- Node.js 22.12+
- npm

### Initial Setup

```bash
cp .env.example .env
make install-deps
make build-ui
go run . init --admin-email admin@example.com
make dev-all
```

Open:

- UI: `http://localhost:8080`
- Login: `http://localhost:8080/login`
- Health: `http://localhost:8080/api/public/health`

### Common Commands

```bash
make dev        # backend only, proxies UI requests to Vite when APP_UI_DEVPROXYURL is set
make dev-ui     # Vite dev server on :5173
make dev-all    # backend + Vite together
make build      # build UI, embed it, compile one binary
make run        # build and run the production binary
make test       # run Go tests
make test-ui    # run frontend tests
make lint       # go vet
make lint-ui    # eslint for the React app
```

## Production Build

```bash
make build
./build/openid-connect-server serve
```

The binary contains the compiled React app. No separate Node.js server is required in production.

## Run in a container

Each release publishes an image for amd64 and arm64 to
`ghcr.io/prasenjit-net/openid-connect-server`, tagged with the full version
(`1.2.3`), the minor version (`1.2`), and `latest`. To build it yourself, run
`docker build -t ghcr.io/prasenjit-net/openid-connect-server .` (requires BuildKit).

The quickest way is to start the server, read the setup code with `docker logs openid`, and finish in the browser at <http://localhost:8080>:

```sh
docker run -d --name openid -v openid-data:/data -e APP_OIDC_ENABLED=true \
  -p 127.0.0.1:8080:8080 ghcr.io/prasenjit-net/openid-connect-server
```

Or create the first administrator from the command line, then start the server with the same volume and settings:

```sh
docker run --rm -it -v openid-data:/data -e APP_OIDC_ENABLED=true \
  ghcr.io/prasenjit-net/openid-connect-server init --skip-config --admin-email admin@example.com

docker run -d --name openid -v openid-data:/data -e APP_OIDC_ENABLED=true \
  -p 127.0.0.1:8080:8080 ghcr.io/prasenjit-net/openid-connect-server
```

`init` prompts for the password. For automation, replace `-it` with `-i`, add
`--password-stdin`, and pipe the password in. It also creates the signing key
when OIDC is enabled. See [Initial administrator](#initial-administrator) for both ways.

- **Data:** everything persistent is in `/data`, including signing and encryption
  keys, so keep and back up this volume even with a database backend. The image
  sets `APP_STORAGE_DATADIR=/data`, which overrides `storage.dataDir` in a
  mounted file. The server runs as user and group 65532; a host directory mounted
  at `/data` must be writable by that user.
- **Configuration:** use `APP_` environment variables, or mount a file with
  `-v "$PWD/config.yaml:/app/config.yaml:ro"`. The file must be readable by user 65532.
  `oauth.resources` can only be set in a file, but administrators can add
  [API resources](#api-resources) in the app.
- **`--skip-config`:** stops `init` from writing `config.yaml` and `.env`. Do not
  mount a whole project directory at `/app`: values in its generated `.env`,
  such as `APP_APP_ENV=development` and `APP_SERVER_PORT=8080`, override `config.yaml`.
- **Port:** to use another public port, change the published port and set
  `APP_APP_URL` to match. The built-in health check requests `/livez` on the
  configured `server.port`, and does not see a port passed as `serve --port`.
- **Production:** set `APP_APP_ENV=production` and an HTTPS `APP_APP_URL`, and
  follow [HTTPS deployment](#https-deployment).

### Compose example with PostgreSQL and test email

[compose.yaml](compose.yaml) runs the server with PostgreSQL and Mailpit, a test mail server, for local evaluation:

```sh
export POSTGRES_PASSWORD="$(openssl rand -hex 24)"  # save this; later runs need the same value
docker compose run --rm server init --skip-config --admin-email admin@example.com
docker compose up -d
```

Open `http://localhost:8080`, or set `HTTP_PORT` to use another port. The password
becomes part of a connection URL, so use only URL-safe characters. The example
connects to PostgreSQL without TLS over its private network, which the server
only allows in development.

The example lets people create their own accounts, which is off by default elsewhere.
Emails, such as confirmation and password reset links, are caught by Mailpit and never delivered.
Read them at `http://localhost:8025`, or set `MAILPIT_PORT` to use another port. To
send real email, replace the `APP_EMAIL_` settings as described in
[Email and password reset](#email-and-password-reset). Email needs a server version
with password reset; add `--build` to `docker compose up` to run the code you have
checked out instead of the published image.

## Configuration

Configuration is loaded in this order:

1. defaults from the Go config package
2. `config.yaml`
3. `.env` and `.env.local`
4. environment variables prefixed with `APP_`
5. CLI flags

Example environment overrides:

```bash
APP_SERVER_PORT=9090
APP_LOGGING_LEVEL=debug
APP_UI_DEVPROXYURL=http://localhost:5173
```

A variable's name is `APP_` plus the setting's path in capitals, with underscores
only in place of dots: `oidc.registrationEnabled` is `APP_OIDC_REGISTRATIONENABLED`,
not `APP_OIDC_REGISTRATION_ENABLED`. The server ignores names it does not know,
without a warning.

Lists such as `oidc.allowedOrigins` take comma-separated values without spaces:
`APP_OIDC_ALLOWEDORIGINS=https://a.example.com,https://b.example.com`.

## Files to Review First

- `main.go`
- `ui_embed.go`
- `cmd/app/root.go`
- `cmd/app/serve.go`
- `internal/config/config.go`
- `internal/server/server.go`
- `internal/oidc/service.go`
- `ui/src/router.tsx`
- `ui/src/components/Layout.tsx`

## UI theme

The UI uses React 19, TanStack Router, and Tailwind CSS 4. Theme tokens and shared styles live in `ui/src/styles/index.css`. The look comes from passport and banknote printing: petrol covers with fine lines in salmon and aqua, in light, dark, and system modes.

Each app and person has a *seal*, an engraved emblem drawn only from its ID (`ui/src/lib/seal.ts`), so it looks the same everywhere. `ui/public/cover.svg` and `cover-broken.svg` are saved copies of the `CoverArt` component; after changing the artwork, run `npm test -- -u` in `ui/`.

The server renders the sign-out and sign-in error pages itself, from `internal/oidc/pages`. Its small style sheet repeats the petrol colours, takes the other themes from `ui/public/palettes.css`, and follows the system's light or dark mode.

Pages load on demand: `ui/src/router.tsx` imports each one when it is first opened, except the sign-in page. Built files in `/assets` have names that change with their content, so browsers keep them for a year. If a page left open during an upgrade asks for a file that is gone, it reloads once.

The fonts, Schibsted Grotesk and Spline Sans Mono, are served from `ui/public/fonts`, so pages load nothing from other sites. Both use the SIL Open Font License; the license files are next to them.

Routes: `/login`, `/` (admin dashboard; other users are redirected to `/profile`), `/users`, `/users/new`, `/users/$userId` (admin only), `/profile`, `/metadata` (admin only; the published OpenID Connect and OAuth metadata and signing keys, with copy buttons), `/keys` (admin only; see [Keys](#keys)), `/settings` (admin only), and a catch-all 404 page. Application pages require login. `/dashboard` redirects to `/` for existing bookmarks. Direct navigation and refresh preserve the requested page.

Set `ui.theme` to `petrol`, `cobalt`, `oxblood`, or `graphite` to choose the colours of every page, including the ones the server renders itself. An administrator can pick other colours on the Settings page; that choice is saved in the browser and changes nothing for anyone else. The sign-out and sign-in error pages always use `ui.theme`. The colours are in `ui/public/palettes.css`; `favicon.ico` and the Apple touch icon stay petrol. The colours other than petrol need a browser from mid-2024 or later.

Set `ui.defaultTheme` to `auto`, `light`, or `dark` and `ui.repoURL` in `config.yaml`. `app.name` and `app.description` supply the visible branding. The server injects the default theme before the first paint; a saved browser preference takes priority.

Unknown API routes return a JSON 404. The old `/api/example` and `/api/meta` endpoints have been removed.

## Initial administrator

There are no default accounts or passwords. Create the first administrator in the browser or with the `init` command.

### In the browser

While the server has no users, `serve` offers a setup page at every address, and everything else except the `/livez` health check answers 503.

1. Start the server and find `setup_code` in its log. The code changes each time the server starts.
2. Open the server in a browser and enter the code, then the administrator's name, email, and password. If the server can save settings, choose which features to turn on.
3. Finish setup. The server creates the signing key if OpenID Connect is on, and starts all its features without a restart. Then sign in.

- **Optional settings:** the page offers the same settings as `init` if it can create `config.yaml`, or the `.yaml` file named by `--config`. It never changes an existing file. Otherwise, change the configuration yourself and restart the server.
- **If setup fails,** no administrator is created, so you can correct the problem and try again.
- **Several servers sharing a database:** each one logs its own code, and you can use any of them. The others start within seconds. With OpenID Connect on, they must share the data directory too, because it holds the signing keys. If you chose optional settings, copy `config.yaml` to the others and restart them.
- **Wrong codes** are slowed down like [failed sign-ins](#failed-sign-ins).
- **To turn the page off,** set `server.browserSetup: false` or `APP_SERVER_BROWSERSETUP=false`. Do this if you automate `init`.

Once a user exists, the page is gone for good. A server with users still refuses to start when OpenID Connect is on and its signing key is missing or expired.

### With the command


```sh
./build/openid-connect-server init --admin-email admin@example.com --admin-name "Administrator"
./build/openid-connect-server serve
```

The command prompts for a password without echoing it, then asks for confirmation. Passwords must contain 12–128 characters. For automation, pass `--password-stdin` and supply the password through stdin from a secret manager. Passwords are never accepted as command-line flags or printed. `--path` selects the project directory; `--data-dir` overrides the storage location on both `init` and `serve`.

For a new project, initialization can also write the first OIDC and OAuth settings:

```sh
./build/openid-connect-server init --admin-email admin@example.com \
  --registration-enabled --refresh-tokens-enabled \
  --audience https://api.example.com \
  --audience-scope items:read --audience-scope items:write
```

These flags enable OIDC when needed and write the chosen values to the generated `config.yaml`, except for the audience. That [API resource](#api-resources) is stored with the server's data, so administrators can change it in the app. `--password-grant-enabled` enables the legacy password grant. An audience requires one or more `--audience-scope` values because a resource without permitted scopes is invalid. To change an existing configuration, edit `config.yaml` directly; initialization refuses to silently overwrite it.

Initialization refuses to modify any existing user store, even with `--force`. The force flag only applies to generated configuration files. Use the Users screen for subsequent accounts. The list loads when you open the page and follows your typing, with role/status filters and 10 results per page. Clicking a user opens a detail screen for editing attributes, role changes, disabling, and confirmed deletion. Returning to search preserves the filters, current page, and results without another request. Add user opens a separate creation screen; saving opens the new user’s detail, and Back returns to search. The last active administrator cannot be demoted, disabled, or deleted.

## Email and password reset

Self-service password reset is off until a mail server is configured. The sign-in page then shows **Forgot password?**, and users are emailed whenever their password changes.

```yaml
email:
  host: smtp.example.com
  port: 587
  username: identity@example.com
  from: Example Identity <identity@example.com>
  tls: starttls # starttls, tls (usually port 465), or none
auth:
  passwordResetTTL: 15m # 5m to 1h
```

Set the mail password through `APP_EMAIL_PASSWORD`. Every setting has an environment variable, such as `APP_EMAIL_HOST` and `APP_EMAIL_FROM`. The server signs in with SMTP `PLAIN` authentication, or without authentication when `username` is empty. `starttls` fails rather than sending in plain text; `none` is accepted outside development only for a mail server on the same machine. Links use `app.url`, so it must be the address users open.

- A link works once and expires after `auth.passwordResetTTL`. Any password, email, role, or status change also cancels a user's outstanding links. Only a hash of the link's token is stored.
- A reset ends all of the user's sessions and revokes their connected app access, like a password change.
- Administrators can send a link from a user's detail page. This immediately ends that user's sessions and revokes their connected app access, without waiting for the link to be used or the email to arrive. Their old password keeps working until they choose a new one, so disable an account that may be compromised. Each user can be sent 3 links every 15 minutes.
- Self-service requests get the same answer whether or not the account exists. They are limited to 3 per email address and 20 per IP address every 15 minutes, counted in memory by each server process.
- When the user was signing in to an application, that request stays valid while they reset their password, up to 90 minutes after it began. They must open the link in the same browser to return to the application.
- Emails are sent in the background and are not retried. Failures are logged as `send email failed`; the user can request another link.

To try it locally, run a test mail server such as Mailpit (`docker run -p 1025:1025 -p 8025:8025 axllent/mailpit`), then set `APP_EMAIL_HOST=localhost`, `APP_EMAIL_PORT=1025`, `APP_EMAIL_TLS=none`, and `APP_EMAIL_FROM=identity@example.com`. Read the emails at `http://localhost:8025`.

PostgreSQL gains a `password_resets` table on the first start after upgrading. Earlier releases do not start against the upgraded database, so back it up first if you may need to downgrade.

## Email verification

Applications can read the `email_verified` claim to see whether a user has proved that they control their address. When [email is configured](#email-and-password-reset), a link can be sent to an existing account at any time:

| Started by | For | Email not verified | Email already verified |
| --- | --- | --- | --- |
| Any user, with **Verify email** on their profile page | Themselves | Yes | No |
| Administrator, with **Send verification email** on a user's detail page | Any other user or administrator | Yes | Yes |

- Opening the link asks the user to sign in, unless they already are. The address is verified only if they are signed in to the account the link was sent for; otherwise the page offers to switch accounts, and the link still works.
- **Sending a link to a verified address makes it unverified immediately.** It stays unverified until the user opens a link and signs in, even if the email is not delivered or the link expires. Applications that need a verified email may limit the user's access in the meantime. The page warns the administrator first.
- A link works once, for 24 hours, and only for the address it was sent to. Sending another link replaces it, and changing the email cancels it. Only a hash of the link's token is stored.
- Sending or using a link does not sign the user out or revoke connected app access. Disabled accounts cannot be sent a link or use one.
- Each address can be sent 3 links every 15 minutes, whoever asks. Users can send themselves 5 in that time across all addresses, with at most 20 per IP address. Administrators can send 100. Each server process counts these in memory.
- Administrators can still set **Email verified** by hand, which proves nothing. In `PUT /api/admin/users/{id}`, leaving out `email_verified` keeps the current value, unless the email changes, which clears it. Earlier releases treated a missing value as `false`.

PostgreSQL gains an `email_verifications` table on the first start after upgrading, with the same effect on downgrades as described above.

## Self-registration

People can create their own accounts when this is turned on. It is off by default, and separate from `oidc.registrationEnabled`, which lets client applications register.

```yaml
auth:
  selfRegistration:
    enabled: true
    allowUnverifiedEmail: false
```

The environment variables are `APP_AUTH_SELFREGISTRATION_ENABLED` and `APP_AUTH_SELFREGISTRATION_ALLOWUNVERIFIEDEMAIL`.

| `allowUnverifiedEmail` | Email configured | Result |
| --- | --- | --- |
| `false` | Yes | The user follows an emailed link and enters their password before the account is created |
| `false` | No | Registration is unavailable; the server logs a warning at startup |
| `true` | Yes or no | The account works immediately, with `email_verified` false |

- New accounts are always regular users. [Create the first administrator](#initial-administrator) first; registration is not available until then.
- Confirmation links work once and expire after 30 minutes. Until then no account exists and the address is not reserved.
- With verification, the response does not reveal whether an address already has an account; its owner is emailed instead.
- Requests are limited to 5 per email address and 20 per IP address every 15 minutes, counted in memory by each server process.

**Risks of `allowUnverifiedEmail`:** anyone can register an address they do not own, which also stops its owner from registering it, and the page reveals which addresses have accounts. Applications must check the `email_verified` claim before trusting an email address.

PostgreSQL gains a `pending_registrations` table on the first start after upgrading, with the same effect on downgrades as described above.

## Authentication and authorization

- Users sign in with their email address and password. Email uniqueness is case-insensitive.
- `user` can use the application, view their profile, edit their standard profile claims and custom attributes, and change their own password after verifying the current password.
- `admin` additionally manages users. Role, email, and status changes revoke the affected user's sessions. Deletion also revokes sessions.
- Sessions expire after `auth.sessionTTL` (8 hours by default). Logout revokes the current session; password changes revoke all sessions, including the current one.
- The browser receives an opaque `HttpOnly`, `SameSite=Lax` session cookie. The server stores only its SHA-256 digest. Authentication tokens are never placed in browser local storage.
- Authenticated writes require `X-CSRF-Token`, obtained from the login/session response and held in browser memory. Writes accept JSON only and reject cross-site origins. Failed sign-ins are slowed down, with bounded concurrent password checks; see [Failed sign-ins](#failed-sign-ins).
- The UI checks the session before rendering protected pages, guards admin routes, and clears private cached data after sign-out or session rejection. The API independently enforces authorization.

| Endpoint | Access |
| --- | --- |
| `GET /api/public/config`, `GET /api/public/health`, `GET /livez` | Public bootstrap/health information |
| `POST /api/auth/login` | Public; JSON and same-origin checks; throttled |
| `POST /api/auth/accounts`, `POST /api/auth/accounts/confirm` | Public when self-registration is available; JSON and same-origin checks; throttled |
| `POST /api/auth/password-reset`, `POST /api/auth/password-reset/confirm` | Public when email is configured; JSON and same-origin checks; throttled |
| `GET /api/auth/session`, `POST /api/auth/logout` | Signed-in user |
| `GET /api/user/profile`, `PUT /api/user/profile` | Own profile; editable claims and custom attributes |
| `POST /api/user/profile/password` | Own account; current password required |
| `POST /api/user/profile/email-verification` | Own account, while its email is not verified; needs email configured; throttled |
| `POST /api/user/profile/email-verification/confirm` | Signed in to the account the link was sent for; takes the link's `token`; throttled |
| `GET /api/admin/users`, `POST /api/admin/users` | Admin |
| `POST /api/admin/users/{id}/password-reset` | Admin; needs email configured; throttled |
| `POST /api/admin/users/{id}/email-verification` | Admin, for other accounts; needs email configured; throttled |
| `GET /api/admin/users/{id}`, `PUT /api/admin/users/{id}`, `DELETE /api/admin/users/{id}` | Admin |

The API returns JSON errors with 401 for unauthenticated requests, 403 for unauthorized actions, and 409 for duplicate emails or removal of the last active admin.

### Failed sign-ins

Accounts are never locked. After repeated failures, the server asks for a wait that starts at 5 seconds and doubles with each further failure. Attempts during the wait get HTTP 429 with `Retry-After`, and do not extend it. Successful sign-ins do not count.

| Failures counted for | Allowed before waiting | Longest wait | Forgotten |
| --- | --- | --- | --- |
| One account from one address | 5 | 15 minutes | 1 hour after the last failure, or on success |
| One address, any account | 30 | 1 minute | 15 minutes after the first failure |
| One account, any address | 50 | 1 minute | 1 hour after the first failure |

- **Known browsers:** signing in sets an `HttpOnly` cookie, `ocs_known_browser`, that recognises the browser for that account for 90 days. A known browser is limited only by its own failures, so guesses made elsewhere cannot keep its user out. The cookie does not sign anyone in, and changing the password invalidates it. A browser remembers only the last account that signed in.
- **New browsers:** while many addresses are guessing at an account, its owner may have to wait up to a minute at a time on a browser that has not signed in before.
- **Privacy:** the limits and responses are the same whether or not the account exists.
- **IPv6:** addresses in the same /64 network count as one.
- **Reverse proxy:** set [`server.trustedProxies`](#client-addresses-behind-a-proxy). Otherwise all users share the proxy's address, and only known browsers are unaffected by other people's failures.
- **Confirming a password** to end sessions has separate limits: 5 failures for each session and 50 for each account, with the same waits.

## Audit log

The server keeps a record of security events in all three storage backends. Administrators can search, filter, and export it on the **Audit log** page.

| Area | Events |
| --- | --- |
| Sign-in | Successful and failed sign-ins, including the password grant; sign-outs; sessions ended by a user or administrator |
| Users | Created, changed, enabled, disabled, or deleted; role and resource permission changes |
| Passwords | Changed, reset, or a reset link sent by an administrator; a wrong current password when changing it |
| Email verification | Links sent, by whom, and whether that made the address unverified; addresses verified with a link |
| Clients | Created, changed, or deleted; secret rotated; permissions changed; registration tokens issued or revoked |
| API resources | Created, deleted, enabled, or disabled; scopes changed. Each client and user that loses permissions because of this has an entry of its own |
| Access | What people answered when an app asked for access, with the scopes; tokens, consents, and authorizations revoked, and tokens the server ended because a code or refresh token was used twice (`token.reuse`) |
| Keys | Signing and encryption keys created, rotated, assigned, or deleted, on the Keys page or by `init` and `keys rotate` |

Each entry holds the time, action, result, actor, target, a short detail, the client IP address, the ID of a browser session, and the request ID, which also appears in the server's request log. The session is the one that the event is about, such as the one that was ended, or else the one in which it happened. An entry is saved in the same transaction as its change, so neither exists without the other. Keys are the exception: they are files, so their entry is saved just after the change.

The search finds entries that have every word in their actor, target, detail, IP address, request ID or session ID. An entry with a session leads to it on the [Sessions](#session-pages-and-scope) page, where it stays for 30 days after it ended. The details of a session, and of someone's access to an app, lead back to their entries here.

```yaml
audit:
  retention: 8760h # at least 24h, or 0 to keep entries forever
```

The environment variable is `APP_AUDIT_RETENTION`. The server deletes entries older than this once an hour. Nothing else deletes them, and the API and UI cannot change them. Someone with direct access to the storage still can, so export entries elsewhere if you need protection from that.

**Personal data:** entries contain email addresses and IP addresses. They keep the email address an account had at the time, even after the account is changed or deleted, until retention removes them. Changes to an email address record the old and new address; for other profile and client fields, only the field names are recorded. Choose a retention period that fits your privacy obligations. The sessions themselves keep the browser and the IP address with which they were last used, until 30 days after they ended. The person sees both under **Your sessions**.

**Not recorded:** passwords, tokens, secrets, and their hashes. A failed sign-in for an unknown account does not record what was typed, because people sometimes enter a password in the email field. Attempts refused by a rate limit, sessions that expire, and requests for a self-service reset link are not recorded either. Nor is a sign-in to an app that asks for nothing new, because the person is not asked again.

**Behind a reverse proxy**, the IP address is the proxy's unless you set [`server.trustedProxies`](#client-addresses-behind-a-proxy). You can also match the request ID with your proxy's logs: the server uses the `X-Request-Id` header when it is present.

The endpoints need an administrator's browser session:

- `GET /api/admin/audit?q=...&action=...&result=success|failure&from=...&to=...&page=1`, with RFC 3339 times; `from` is inclusive and `to` is exclusive; every word of `q` must match
- `GET /api/admin/audit/export?format=csv|json` with the same filters, for up to 50,000 entries at a time

PostgreSQL gains an `audit_log` table, the columns `audit_log.session_id` and `sessions.address`, and a column `ended` for sign-in requests, codes, tokens and consents, on the first start after upgrading. Earlier releases do not start against the upgraded database, so back it up first if you may need to downgrade.

## Metrics

The server can publish [Prometheus](https://prometheus.io) metrics. They are off by default:

```yaml
metrics:
  enabled: true
  host: 127.0.0.1
  port: 9464
```

The environment variables are `APP_METRICS_ENABLED`, `APP_METRICS_HOST`, and `APP_METRICS_PORT`. Restart the server after changing them.

Metrics are served at `/metrics` on this address only, never on the main server's port. The endpoint uses plain HTTP and has no sign-in, so listen only where your monitoring can reach it. In a container, `127.0.0.1` cannot be reached from outside: set `APP_METRICS_HOST=0.0.0.0`, let Prometheus connect over a private container network, and do not publish the port.

| Metric | Labels | Meaning |
| --- | --- | --- |
| `oidc_http_requests_total` | `route`, `method`, `status` | HTTP requests, except `/livez` |
| `oidc_http_request_duration_seconds` | `route`, `method` | Time taken to answer them (histogram) |
| `oidc_rate_limited_requests_total` | `route` | Requests refused with status 429, because of a rate limit or because password checks are busy |
| `oidc_sign_ins_total` | `method`, `result` | Password checks for signing in. `method` is `browser` or `password_grant`; `result` is `success`, `failure` (refused), or `error` (the server could not decide) |
| `oidc_token_requests_total` | `grant_type`, `result` | Token requests. `result` is `success`, `rate_limited`, or the OAuth error code |
| `oidc_logout_deliveries_total` | `result` | Back-channel logout attempts: `acknowledged`, `retry`, or `failed` (given up) |
| `oidc_logout_queue_size` | | Back-channel logout notifications waiting to be delivered |
| `oidc_storage_operation_duration_seconds` | `operation` | Time taken by `read` and `write` transactions, including lock waits, retries, and background work (histogram) |
| `oidc_storage_errors_total` | `operation` | Transactions that failed because of the storage, not because a request was refused |
| `oidc_signing_key_expiry_days` | | Days until the first of the signing keys in use expires; only with OIDC enabled |

The standard `go_*` and `process_*` metrics are included too.

- **Privacy:** labels never contain user IDs, email addresses, client IDs, or tokens. `route` is a pattern such as `/api/admin/users/{id}`, not the requested path. It ends in `*` when a request is refused before the full route is matched, and is `/*` for the web app.
- **Rate limits:** a sign-in refused by a rate limit counts as rate limited, not as a failed sign-in, because its password is never checked.
- **Several replicas:** each one reports the whole shared logout queue, so use `max`, not `sum`, for `oidc_logout_queue_size`.

Example alerting rules. Adjust the thresholds to your normal traffic:

```yaml
groups:
  - name: openid-connect-server
    rules:
      - alert: ManyFailedSignIns
        expr: sum(increase(oidc_sign_ins_total{result="failure"}[5m])) > 50
        labels:
          severity: warning
        annotations:
          summary: More than 50 failed sign-ins in 5 minutes
      - alert: SignInsRateLimited
        expr: sum(increase(oidc_rate_limited_requests_total{route="/api/auth/login"}[5m])) > 20
        labels:
          severity: warning
        annotations:
          summary: Many sign-in attempts are being refused by the rate limit
      - alert: SigningKeyExpiresSoon
        expr: min(oidc_signing_key_expiry_days) < 14
        for: 1h
        labels:
          severity: critical
        annotations:
          summary: The signing key expires in {{ $value | printf "%.0f" }} days; rotate it on the Keys page
      - alert: ServerErrors
        expr: sum(rate(oidc_http_requests_total{status=~"5.."}[5m])) / sum(rate(oidc_http_requests_total[5m])) > 0.05
        for: 5m
        labels:
          severity: critical
        annotations:
          summary: More than 5% of requests fail with a server error
```

## Storage backends

`internal/identity.Store` defines atomic `Read` and `Write` transactions over `ReadTx`/`Tx`. The identity service, API, and OIDC provider depend only on that interface, so the backend is selected purely through configuration and never touches handler or UI code. Set `storage.backend` to `json` (default), `postgres`, or `mongodb`.

### JSON file store (default)

The default `FileStore` stores users, salted Argon2id password hashes, sessions, and all OIDC/OAuth protocol state in `data/identity.json`. Writes use a synced temporary file and atomic rename; an OS file lock serializes transactions across server and CLI processes. Failed transactions leave the previous file intact. The [audit log](#audit-log) is kept beside it in `data/audit.jsonl`; back up and restore the two files together. The directory is mode 0700 and both files are mode 0600 on POSIX systems. The schema is versioned, and malformed/unsupported data fails closed. The data directory is ignored by Git and is never served as static content.

Set `storage.dataDir` or pass `--data-dir /absolute/path`. Relative storage paths are resolved from the working directory (`--path` for `init`). Back up the directory as private application data. Failed sign-in counters and other rate limits are process-local and reset on restart; deployments with multiple replicas should use a shared database backend below along with a shared rate limiter.

### PostgreSQL

PostgreSQL stores identity and protocol records in normalized tables. Embedded SQL migrations run before the server accepts traffic. Reads use read-only transactions; writes use `SERIALIZABLE` transactions, retrying serialization and deadlock conflicts up to three times. Each transaction has the configured statement timeout.

```yaml
storage:
  backend: postgres
  dataDir: data # still required: signing keys and the client-secret encryption key live here
  postgres:
    dsn: ${APP_STORAGE_POSTGRES_DSN}
    maxOpenConns: 20
    maxIdleConns: 5
    connMaxLifetime: 30m
    connectTimeout: 5s
    statementTimeout: 10s
    sslMode: verify-full
```

Configure the DSN through `APP_STORAGE_POSTGRES_DSN` rather than committing credentials to `config.yaml`. `sslMode` overrides any `sslmode` in that DSN and applies to both migrations and the connection pool. Production requires `require`, `verify-ca`, or `verify-full`. The database must be reachable during startup.

### MongoDB

MongoDB stores identity and protocol records in dedicated collections with the indexes needed by the store. Reads and writes use snapshot transactions with majority write concern. It requires a transaction-capable replica set or sharded cluster; a standalone MongoDB server cannot meet the atomic write contract. The MongoDB driver retries transient transaction and commit errors.

```yaml
storage:
  backend: mongodb
  dataDir: data
  mongodb:
    uri: ${APP_STORAGE_MONGODB_URI}
    database: openid_connect_server
    connectTimeout: 5s
    serverSelectionTimeout: 5s
```

Configure the URI through `APP_STORAGE_MONGODB_URI` rather than committing credentials to `config.yaml`.

### Common to both database backends

Client secrets are encrypted the same way regardless of backend: AES-256-GCM with the client ID as authenticated data. The keys are in `<dataDir>/.secret-protector/`, never in the database; see [Keys](#keys). Replicas that share a database must share the same `dataDir` (e.g. a shared volume), or they cannot decrypt each other's client secrets. Back this directory up: without the key, the client secrets in the database are lost.

**Upgrading:** releases before the Keys page stored client secrets in PostgreSQL and MongoDB as plain text. They keep working. New and changed secrets are encrypted, and the Keys page shows how many are left, with a button to encrypt them. Update all servers that share the database first, because earlier releases cannot read encrypted secrets. Backups made before that still contain the plain text, so rotate the secrets of clients if those may have been exposed.

## HTTPS deployment

Terminate TLS at a reverse proxy and set the public URL and environment:

```yaml
app:
  env: production
  url: https://identity.example.com
auth:
  sessionTTL: 8h
  cookieSecure: true
storage:
  dataDir: /var/lib/openid-connect-server
```

Merge these settings into `config.yaml`. Outside `development`/`test`, startup requires an HTTPS public URL and forces Secure cookies. The server also adds HSTS for Secure-cookie deployments, frame denial, MIME-sniffing protection, and a same-origin referrer policy. Restrict access to the backend HTTP port to the reverse proxy. In development, HTTP cookies support localhost, and the configured Vite origin is allowed for API calls.

### Client addresses behind a proxy

Rate limits and the audit log use the address of the direct connection. Behind a reverse proxy, that is the proxy's address, so all users share the same limits. List your proxies to use each client's own address instead:

```yaml
server:
  trustedProxies: [10.0.0.5, 2001:db8:1::/64]
```

The environment variable is `APP_SERVER_TRUSTEDPROXIES`, with comma-separated values. Entries are CIDR ranges or single addresses. The list is empty by default, which ignores forwarded addresses.

- **How it works:** when the direct connection comes from a listed address, the server reads `X-Forwarded-For` from right to left and uses the first address that is not listed. From any other connection the header is ignored, because clients can forge it. An unreadable entry ends the search, and the last listed proxy's address is used.
- **Your proxy must add the address it sees** to `X-Forwarded-For`, or replace the header with it. If it passes the header on unchanged, clients can forge their address. In nginx, use `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`. The standard `Forwarded` header is not supported.
- **Several proxies:** list every one, or the limits apply to the nearest unlisted proxy.
- **Keep the list narrow:** anyone who can connect from a listed address can choose the address the server sees. Ranges that cover every address, such as `0.0.0.0/0`, are refused.

Other forwarded headers, such as `X-Forwarded-Host` and `X-Forwarded-Proto`, are never used; set `app.url` instead.

The environment setting is `APP_APP_ENV` (not `APP_ENV`). Examples: `APP_APP_ENV=production`, `APP_APP_URL=https://identity.example.com`, `APP_STORAGE_DATADIR=/var/lib/openid-connect-server`.

Profiles support the [OpenID Connect standard claims](https://openid.net/specs/openid-connect-core-1_0.html#StandardClaims): name, given/family/middle names, nickname, preferred username, profile/picture/website URLs, email, gender, birthdate, time zone, locale, phone number, and the structured address. `sub` is derived from the immutable account ID; `updated_at` is a server-generated Unix timestamp. Existing accounts remain compatible.

Custom attributes are a separate `custom_attributes` JSON object supporting scalar, array, and object values (up to 50 names within the 16 KB request limit). They never grant application permissions or override standard claims. Supplying editable claims replaces that set; omitting them preserves existing values. Administrators manage email/phone verification flags, and users can [verify their own email](#email-verification). Self-service changes to email or phone clear the corresponding verification flag.

Regular users access only their own profile through `/api/user/profile`; the server derives the target from the session and rejects identity, role, status, and verification fields. All `/api/admin/users` endpoints require admin authorization. Admins retain all self-service capabilities. The Users navigation entry and management routes are hidden/guarded for regular users.

### Content Security Policy

The server sends an enforced Content Security Policy with the web app, the
sign-in error page, and the `form_post` and sign-out pages. They may load only
their own scripts, styles, fonts, images and API, and other sites cannot frame them. The
inline theme script in `ui/index.html` is allowed by a hash calculated at startup,
so you can edit it without updating the policy.

Keep these limits in mind when you change the UI or your reverse proxy:

- Images from other sites, such as profile pictures and client logos, are blocked.
  The UI does not currently display them.
- Scripts that a proxy or browser add-on injects into the page may be blocked.
- The policy does not restrict where forms are sent, because `form_post` responses
  go to each application's own redirect URI.

The Vite development server does not send the policy. Use `make run` to check UI
changes against it.

## Client management

Administrators manage OpenID Connect clients at `/clients`, `/clients/new`, and `/clients/$clientId`. The list loads when you open the page and follows your typing; it matches client name or ID and returns 10 clients per page. Opening a client and coming back keeps the search, results, and current page.

Add client starts from a template (web app, browser app, native app, or service) that sets the grant, response type, and authentication method. **Set everything myself** opens the full form instead. A client page has five tabs, linkable with `?tab=`: `connect` (addresses to copy and starter code for Node, Go, or curl), `setup` (all settings), `permissions` (OAuth grants and resources), `credentials` (secret rotation, registration access, deletion), and `access` (who can use the app). A client that [registered itself](#dynamic-client-registration) links to the token that it used. Saving any setting or rotating the secret ends the app's live tokens and asks people to approve it again. Creating a client replaces the create history entry with detail, so browser Back returns to search. Regular users cannot see the Clients menu or access its pages/APIs.

Administrators can press ⌘K (Ctrl+K outside macOS) on any page to find a client, a person, or a page.

| Endpoint | Operation |
| --- | --- |
| `GET /api/admin/clients?q=portal&page=1` | Search; fixed page size 10 |
| `POST /api/admin/clients` | Create a client |
| `GET /api/admin/clients/{id}` | Read client metadata |
| `PUT /api/admin/clients/{id}` | Replace editable metadata |
| `DELETE /api/admin/clients/{id}` | Delete a client |
| `POST /api/admin/clients/{id}/secret` | Rotate its secret; send `{}` |

All endpoints require an admin session; mutations also require the session CSRF token. Metadata uses the top-level names from [OpenID Connect Dynamic Client Registration 1.0, section 2](https://openid.net/specs/openid-connect-registration-1_0.html#ClientMetadata), including language-tagged display fields. The editor exposes application/redirect settings, response/grant types, contacts and display URLs, authentication method, subject settings, public JWKS, signing/encryption preferences, authentication-age defaults, ACR values, and request/login URIs. Unknown and server-managed input fields are rejected. PUT replaces metadata and reapplies specification defaults for omitted defaulted fields.

This is the administrative client registry. OAuth authorization/token processing and public dynamic registration are separate features; metadata does not enable those protocol endpoints. Referenced JWKS, sector-identifier documents, and request objects are stored as URLs without fetching them. Their runtime content and cryptographic checks belong to the protocol implementation. Web redirects require HTTPS, with HTTP loopback allowed for code flow; native redirects follow the registration specification's custom-scheme/HTTP-loopback rules. Insecure RSA1_5 encryption is not accepted.

The server generates immutable `client_id` and `client_id_issued_at`. A `client_secret`, when required by the authentication or symmetric cryptographic metadata, is returned only on creation, first issuance after a metadata change, or rotation. Read/search responses never include it. Secrets have `client_secret_expires_at: 0` (no automatic expiry). The UI keeps a newly issued secret only in memory until dismissal or leaving its detail page, outside the query cache and browser storage. Rotation immediately replaces the stored secret.

Clients share the transactional `identity.Store` interface across all three backends. Existing JSON identity files without clients remain valid. Client secrets use AES-256-GCM encryption with client IDs as authenticated data; the encryption keys are stored separately (in `data/` for the JSON backend, `<dataDir>/.secret-protector/` for the database backends), mode 0600 — back them up alongside the store. The first key is in `client-secrets.key`; once you add or rotate one on the [Keys](#keys) page, all are in `client-secret-keys.json`. Missing/invalid keys fail closed. See [Storage backends](#storage-backends) for PostgreSQL/MongoDB details.

The normal suite exercises JSON. To run database contract tests, set `TEST_POSTGRES_DSN` for PostgreSQL or `TEST_MONGODB_URI` for a transaction-capable MongoDB replica set. They cover rollback and the higher-risk one-time credential, revision, and logout-delivery operations. JSON-to-database import/export tooling is not implemented.

API routes are grouped by access: `/api/admin/*` requires an administrator, `/api/user/*` provides self-service access to both users and admins, `/api/auth/*` handles authentication (only login is public), and `/api/public/*` supplies public bootstrap/health data. The infrastructure liveness probe remains `/livez`. Former ungrouped API paths return 404; API consumers must use the grouped paths. Browser page URLs are unchanged.

## OpenID Connect provider

Set `oidc.enabled: true` in `config.yaml` (or `APP_OIDC_ENABLED=true`) to serve an authorization-code OpenID Provider alongside the administration console. `oidc.issuer` defaults to `app.url`; it must be an absolute URL with no path, and HTTPS outside `development`/`test`. Protocol endpoints are mounted at the issuer root, ahead of the SPA/dev-proxy fallback, and never share the management API's JSON/CSRF middleware:

| Endpoint | Purpose |
| --- | --- |
| `GET /.well-known/openid-configuration` | Discovery document; public, cacheable, CORS-open |
| `GET /jwks` | Public signing keys only; never private material |
| `GET`/`POST /authorize` | Authorization-code requests, PKCE S256 required |
| `POST /token` | Code exchange; form-encoded, OAuth-shaped errors |
| `GET`/`POST /userinfo` | Bearer-token claims, scope-gated |

`./build/openid-connect-server init`, or [setup in the browser](#in-the-browser), provisions the RSA 3072-bit signing key and self-signed certificate under `data/signing-keys/` the first time OIDC is enabled, alongside the identity store; rerunning `init` (including `--force`) never replaces a valid existing key, and on an already-initialized install it now provisions only the missing signing material without touching users or passwords. `keys status` reports the active/retired keys and expiry (never private material); `keys rotate` needs access to the identity storage, to record the rotation in the audit log. It generates a new key that takes over from all others, while keeping the retired ones published in `/jwks` for verification of still-unexpired tokens. Running servers switch to it without a restart. Administrators can do this and more on the [Keys](#keys) page. `serve` fails closed at startup if OIDC is enabled and the signing material is missing, corrupt, mismatched, or expired — it never falls back to an ephemeral key.

Login/consent reuse the existing form-login flow: `/authorize` persists a short-lived transaction and a dedicated browser-binding cookie, then continues at `/oidc/continue` in the React app (a consent screen or an immediate redirect), independent of the admin console's session-authenticated pages. The consent screen shows the details each scope would share, and people can turn off any scope except `openid`. The application receives only the scopes left on; if it asks for the others again, the screen returns. Applications that registered themselves carry a warning. `prompt=none` requests never render UI — they redirect straight back to the relying party with a result or an `interaction_required`-style error. Consent is recorded per user/client/scope set at the client's current metadata revision; a metadata change invalidates prior consent.

The provider implements OpenID Connect authorization code with required PKCE S256, discovery, opaque access tokens, RS256 ID tokens, and scope-gated UserInfo. OpenID Connect sign-in requires compatible client metadata; unsupported signing, encryption, pairwise subjects, and implicit/hybrid response types are flagged in client detail. Dynamic client registration and OAuth token lifecycle endpoints are described below. RP-initiated, front-channel, and back-channel logout are implemented. Request objects and WebFinger are not implemented. OAuth grants are controlled separately by explicit administrative permissions.

### Keys

Administrators manage the server's keys on the **Keys** page. There can be several of each type, and each job has exactly one key at a time:

| Type | Job | Key |
| --- | --- | --- |
| Signing | ID tokens (`id_token`) | RSA 3072, RS256 |
| Signing | Logout tokens for back-channel logout (`logout_token`) | RSA 3072, RS256 |
| Encryption | Client secrets in the storage | AES-256-GCM |

- **Add** a key with or without a job. A signing key is published in `/jwks` at once, so apps can learn about it before it signs anything. They may keep the old list for 5 minutes, or longer.
- **Assign** a job to another key, including a retired one that has not expired.
- **Rotate** to create a key that takes over all jobs of the current one.
- **Delete** a key without a job. Apps then refuse anything a deleted signing key signed, so wait until its last ID tokens have expired (`oidc.idTokenTTL`), unless the key was exposed. An encryption key can be deleted once no client secret uses it, and a minute after it was replaced. Backups from before still need it.

Assigning or rotating the encryption key encrypts all client secrets again. The secrets stay the same, and nobody is signed out.

Changes apply immediately, also in other servers that share `storage.dataDir`. Signing keys expire after 365 days and are not rotated automatically; the Overview warns 30 days before. There can be 20 keys of each type. Private and secret keys are never shown or returned, and keys cannot be imported. The server does not encrypt tokens, so there is no key for that.

| Endpoint | Purpose |
| --- | --- |
| `GET /api/admin/keys` | All keys, with the public half of signing keys |
| `POST /api/admin/keys/signing` | Add a signing key: `{"label":"2027","purposes":["id_token"]}`, both optional |
| `POST /api/admin/keys/signing/{id}/assign` | Give it jobs: `{"purposes":["id_token","logout_token"]}` |
| `POST /api/admin/keys/signing/{id}/rotate` | Replace it with a new key: `{"label":"2028"}`, optional |
| `DELETE /api/admin/keys/signing/{id}` | Delete it; send `{}` |
| `POST /api/admin/keys/encryption` | Add an encryption key: `{"label":"2027","use":true}`; `use` makes it take over |
| `POST /api/admin/keys/encryption/{id}/assign` | Make it take over; send `{}` |
| `DELETE /api/admin/keys/encryption/{id}` | Delete it; send `{}` |

### Authorization-code security and browser clients

Set exact browser client origins for cross-origin `/token` and `/userinfo` calls:

```yaml
oidc:
  enabled: true
  issuer: https://identity.example.com
  allowedOrigins:
    - https://app.example.com
```

The default origin list is empty. Discovery and JWKS remain public; protocol CORS never allows credentials. Issuers are normalized once by removing a trailing slash; user information, query strings, fragments, and path prefixes are rejected.

Authorization requests and token forms are limited to 16 KiB. Duplicate parameters, malformed encoding, conflicting client credentials, and mixed POST query/body parameters are rejected. Each protocol endpoint allows up to 240 requests per peer IP per minute, with separate failed-client-credential limits of 30 per client/peer pair per 15 minutes. Successful authentication does not consume the failed-credential allowance. These in-process limits use the direct peer address, or the forwarded client address when [`server.trustedProxies`](#client-addresses-behind-a-proxy) is set.

Consent completion and token issuance commit atomically. Authorization-code replay requires correct client, redirect, and PKCE proof before revoking issued access tokens; consumed-code evidence is retained through the access-token lifetime. Forced login and `max_age` are enforced against stored session authentication timestamps. An existing browser binding is reused for additional tabs.

Password, email, role, and active-status changes revoke the user's browser sessions, pending codes/transactions, access tokens, and consent. Client updates, secret rotation, and deletion invalidate that client's protocol state. Updating a login email signs the user out and requires login with the new address. Self-contained ID tokens already delivered to relying parties remain verifiable until their expiry; access-token revocation does not retract those JWTs.

Signing checks certificate validity at issuance and rejects JWT lifetimes extending beyond it. Rotate keys before expiry. Clients requiring signed UserInfo or signed request objects are reported incompatible and cannot silently receive unsigned behavior. Unsupported request objects and response modes return protocol errors. Optional capabilities listed above remain unadvertised.

Regression coverage and the original findings are recorded in [OIDC_AUTHORIZATION_CODE_REVIEW.md](docs/OIDC_AUTHORIZATION_CODE_REVIEW.md). Passing local tests is not OpenID conformance certification.

Postman collections that exercise each flow against a running server are in [scripts/postman](scripts/postman/README.md).

### Administrative activity monitoring

In the admin sidebar, the **Activity** menu folds and unfolds, and the browser remembers whether it is folded. With the sidebar reduced to icons, the menu opens beside it. All its pages, under `/activity/`, are for administrators only: the app and the API both check. Each lists 10 entries at a time and refreshes every 15 seconds. The filters and the page number are in the address, here and in the audit log, so a link or bookmark opens the same list.

**Access** (`/activity/access`) answers who can reach what right now. It joins the same records, and the browser sessions, into one entry for each person and app, however often they signed in, and one for each service and API that it gets tokens for with its own credentials. An entry says whether the person is signed in to the app, since when, and in which browser; how long the app keeps offline access through a refresh token, which outlives the session; which scopes they approved; and how many access tokens are live. People who have only an approval left, and access that has ended, are behind the page's filter. **End offline access** ends the refresh tokens with the access tokens they got, and leaves the person signed in. **End all access** also ends the approval and the session with the app. Both first show everything that would end. The server works this out by making the change and rolling it back, so the preview always matches the revocation. The list of all records does the same, and if a refresh token stays that can replace the access token you are ending, it says so and offers to end the refresh token instead. The page of a user shows which apps have access for them and in which browsers they are signed in, and can sign them out everywhere. The page of a client lists who has access through it, under **Access**. Each line leads to its details.

**Sign-in requests** (`/activity/sign-in-requests`) lists each time an app sent someone here to sign in. It joins the request with the code that answered it, so one line says what the request is waiting for, or how it ended. It can wait for someone to sign in, for their approval, or for the app to exchange its code. It can end with a sign-in, with the scopes that the person declined; with a refusal; with a code that the app never exchanged, which points to a problem in the app; or because it was cancelled or ran out of time. A silent sign-in (`prompt=none`) is listed once it succeeds. Requests that the server turns down at once, such as one with an unknown redirect URI, are not stored and therefore not listed. An administrator can cancel what is still waiting. This is not a history: a request is removed soon after its time is up, by default 10 minutes after it began (`oidc.transactionTTL`), or later if the person needed an account email to sign in. Its code is kept as long, so the outcome does not change in the meantime. The audit log keeps what people approved and refused for longer.

**All records** (`/activity/records`) lists everything that the server keeps about sign-ins and tokens, one record at a time: sign-in requests, authorization codes, access tokens, refresh tokens, and consents. Filters narrow it down to a kind and a status, and tokens also to a grant type and an audience. A record opens to show what it came from and what it led to: a sign-in request leads to a code, a code to tokens, a refresh token to further access tokens, and a consent allows them all. It links to the browser session as well. A search for the ID of a record lists it first, and then everything that it led to, and the ID of a session finds the records of that session.

A record that ended before its time was up says when, by whom and why: an administrator revoked it, access was withdrawn, the session ended, the app gave it back at `/revoke`, a refresh token or code was used twice, or the account or the app changed. The first ending counts. A record whose time was already up when something else ended is expired, not revoked, and so is one that ended with the time limit of its session. Records that an earlier release revoked do not say how they ended. **Access** says the same about the approval and the last refresh token, and **Sign-in requests** about what was cancelled.

Each kind used to have a page of its own; those addresses, such as `/activity/tokens`, lead here and keep their filters.

**Sessions** (`/activity/sessions`) is described under [Session pages and scope](#session-pages-and-scope).

The Overview shows successful and failed sign-ins for each of the last 24 hours (from the audit log), open sessions, live access tokens per client, the latest sign-ins of people, and what needs an administrator: a signing key that expires within 30 days, clients that cannot sign anyone in, and, in the last 24 hours, refresh tokens or codes that were used twice and sign-out notices that failed. Each count opens the records it counts. Regular users receive a personal dashboard and cannot see or request administrative activity.

Monitoring endpoints use the existing admin browser session boundary:

- `GET /api/admin/activity/overview`
- `GET /api/admin/activity/access?q=...&subject=user|client&show=approved|all&id=...&page=1`: who has access to what; `user` leaves out services, and `client` leaves out people; without `show`, only access that exists now; every word of `q` must match; `selected` in the response is the entry with the given `id`, also if the filters leave it out
- `GET /api/admin/activity/sign-in-requests?q=...&status=waiting|signed_in|refused|unfinished&page=1`: sign-in requests and how each stands or ended; `unfinished` are those that the app did not use, or that were cancelled or timed out; `keptSeconds` in the response is how long the server keeps a request
- `GET /api/admin/activity/clients`: live access tokens and approvals per client, for clients that have any
- `GET /api/admin/activity/sign-ins`: hourly counts for the last 24 hours
- `GET /api/admin/activity/{kind}/{id}/revocation`: what revoking a record would end, without ending it, and in `renewedBy` the refresh token that could replace an access token
- `GET /api/admin/activity/records?kind=transactions|codes|tokens|refresh|consents&q=...&status=...&grantType=...&audience=...&page=1`: single records, of all kinds without `kind`; `cameFrom` has the records that made one possible, as far as they still exist, and `ledTo` counts those that it made possible; `endedAt`, `endedBy` and `reason` say how a record ended before its time was up, if known; `reason` is `revoked` for that record alone, `client_revoked`, `reuse`, or the reason for which a session or an app's access ended
- `GET /api/admin/activity/{transactions|codes|tokens|refresh|consents}`: the same for one kind
- `POST /api/admin/activity/{kind}/{id}/revoke` with `{}` and the session CSRF header

For an entry of the access list, `{kind}` is `access` to end all of it, or `offline` to end only the refresh tokens and the access tokens they got.

The service rechecks admin authorization within the storage transaction. Responses are not cached, contain derived administrative record IDs, and exclude raw tokens, credential hashes, session/browser bindings, OAuth state/nonce, and PKCE material. List operations are part of the storage interface implemented identically by all three backends.

Only active items can be revoked. Consumed codes, completed or refused transactions, expired records, and obsolete consents have no revocation action; the API rechecks eligibility atomically and returns HTTP 409 if an item is no longer active. Revoking an active transaction cancels it; revoking an unused code prevents exchange. Revoking an access token blocks further UserInfo use, but an app with a refresh token can get another one until you revoke the refresh token too. Revoking consent cancels current transactions, codes, and tokens for that user/client only; subsequent authorization requires a new consent decision. These mutations are atomic with protocol issuance; retries on an already-revoked record are harmless. Consent revocation and sign-out preserve consumed/completed/refused/expired history while cancelling active grants. Already-delivered signed ID tokens cannot be recalled; newly issued tokens record the ID-token expiry for display in record details.

This is a view of retained protocol state; the [audit log](#audit-log) is the lasting record of security events. Normal expiry cleanup and account/client security changes can remove records. Counts are current retained totals rather than lifetime traffic totals. Older records without creation or ID-token-expiry metadata display an unavailable timestamp.

### Dynamic client registration

Dynamic registration is disabled by default. Enable the provider and set
`oidc.registrationEnabled: true` in server configuration. Discovery then publishes
`registration_endpoint`. Use HTTPS; loopback HTTP is only for development/tests.

On the **Clients** page, admins can open **Issue initial access token** to create
an invitation in a modal. An invitation allows one registration and expires after
24 hours by default. Admins may choose 1–100 registrations and 1–720 hours. Tokens
are displayed once and stored only as hashes. No anonymous registration is supported.

The Clients page links to the **initial access tokens** (`/clients/initial-access-tokens`),
the newest first: who issued each, how many of its registrations are used, which
clients came from it, and its entries in the audit log. The search matches the label,
status, and ID of a token, who issued it, and its clients. The list refreshes every
15 seconds. Revoking a token stops further registrations with it.
`GET /api/admin/registration-tokens?q=partner&page=1` returns the same list, 10 per page.

Send `POST /register` with `Content-Type: application/json` and
`Authorization: Bearer <initial-access-token>`, for example this body:

```json
{
  "client_name": "Example application",
  "redirect_uris": ["https://app.example.com/callback"],
  "token_endpoint_auth_method": "none"
}
```

Use `none` for a public client using PKCE, or `client_secret_basic` (the default)
/ `client_secret_post` for a confidential client. The 201 response includes the
client ID, effective metadata, a secret when applicable, and a per-client
`registration_access_token` with its `registration_client_uri`. The registered
client can use the existing authorization-code flow immediately. Unknown
extension metadata is ignored; invalid or runtime-incompatible requirements are
rejected rather than silently weakened. Request objects, nonempty default ACR
values, sector-identifier validation, pairwise subjects, JWT client authentication,
and token encryption are not supported by dynamic registration.

Use `GET` on the returned configuration URI with the registration access token.
This read includes the current client secret when present: protect the registration
token as carefully as that secret. Configuration tokens do not expire automatically;
admins can replace or revoke them from the client's Credentials tab. Replacement does not change
the client secret or revoke user grants. Deleting a client invalidates its
configuration token and protocol grants. Initial-token revocation only stops
future registrations; it does not invalidate clients already created.

Client registration and configuration tokens cannot authorize user/admin APIs,
UserInfo, or token issuance. Browser sessions and ordinary OAuth access tokens
cannot authorize registration/configuration endpoints. Responses are `no-store`;
secrets are never included in admin inventory responses. CORS uses the existing
`oidc.allowedOrigins` allowlist without cookie credentials. Per-process limits are
240 registration/configuration requests per source and 120 per credential per
minute; apply additional edge limits for multi-instance deployments. Storage
transactions enforce initial-token quotas across processes sharing local data.

Disabling `oidc.registrationEnabled` stops new registrations and removes the
endpoint from discovery; existing configuration reads and login flows continue.
Disabling OIDC disables all protocol routes. A lost POST response may already
have consumed an invitation; inspect the client inventory and rotate/recover
credentials instead of blindly retrying registration.

Implemented: the OIDC registration and configuration-read profile described in
[DYNAMIC_CLIENT_REGISTRATION_PLAN.md](docs/DYNAMIC_CLIENT_REGISTRATION_PLAN.md).
RFC 7592 self-service update/delete remains an optional later phase; those methods
return 405. Admins continue updating and deleting clients through `/api/admin/clients`.
This is not a claim of full OpenID conformance certification.


## OAuth token lifecycle and API access

With `oidc.enabled`, the provider also exposes `POST /introspect`, `POST /revoke`,
`grant_type=client_credentials` at `/token`, and
`/.well-known/oauth-authorization-server`. All token requests are bounded,
form-encoded POSTs. Protocol client authentication uses the registered
`client_secret_basic`, `client_secret_post`, or (where allowed) `none` method;
browser cookies, management roles, IATs, and RATs do not authorize these calls.

Example server configuration:

```yaml
oidc:
  enabled: true
  refreshMaxTTL: 720h
  refreshInactivityTTL: 168h
oauth:
  refreshTokensEnabled: true
  passwordGrantEnabled: false
  resources:
    - audience: https://api.example.com
      enabled: true
      scopes: [read, write]
```

`oauth.resources` is optional. Administrators can also manage API resources in the
app, as described next.

### API resources

An API resource is an API that clients can request access tokens for. It has an
exact HTTPS audience, which identifies it, and at least one scope. OpenID Connect
scopes such as `openid` and `profile` are not allowed. There can be up to 100.
Token requests and dynamic registration never create one.

Administrators manage them on the **API resources** page. Changes apply
immediately, also on other servers that share the database:

| Change | Existing access tokens | Permissions of clients and users |
| --- | --- | --- |
| Add a scope | Not affected | Not affected; allow the scope for each client that needs it |
| Remove a scope | Those with the scope are revoked | The scope is removed |
| Disable | Inactive until it is enabled again or they expire | Kept |
| Delete | Revoked | Removed, including default resources and introspection audiences |

Before it takes anything away, the page shows which clients and users are affected.
Nothing else that they have ends, and people stay signed in. Adding a scope or
creating a resource again does not restore old permissions or tokens. The audience
cannot be changed, so create a new resource instead.

**Resources in the configuration file** appear on the page as *Managed in
configuration*. They are read-only there and in the API. Change them in the file
and restart the server. If an audience is in both places, the file wins, the server
logs a warning when it starts, and the stored resource is marked as not in use. If
you remove a resource or scope from the file, permissions for it stop working, and
disappear from a client or user the next time you save their permissions. If you
put it back before that, they work again.

To move a resource from the file to the app, remove it from the file, restart, and
create it on the page. Then set the permissions for it again, because a new resource
starts without any.

Administrative API (admin session, and CSRF for writes):

- `GET /api/admin/oauth-resources`: all resources, where each is defined (`managed`
  for the file, `overridden` if the file replaces it), and how many clients and users refer to it
- `POST /api/admin/oauth-resources` with `audience`, `scopes`, and optionally `enabled`
- `GET /api/admin/oauth-resources/{id}`: one resource, with the clients and users that refer to it
- `PUT /api/admin/oauth-resources/{id}` with `scopes`, `enabled`, or both; `scopes` replaces the whole list
- `DELETE /api/admin/oauth-resources/{id}`

Changing a resource from the file returns 409 with the code `MANAGED_IN_CONFIGURATION`.

### Machine access

Create an **OAuth API access** client without redirects for machine access.
Register `client_credentials`, then use the **Permissions** tab on client detail to
allow the grant, select resources, allowed/default scopes, and an optional default
resource. Without an approved default, each request must include `resource`.
Only one resource per request is supported. Machine tokens have subject
`client:<client_id>` and cannot access UserInfo or management APIs. They receive
neither ID tokens nor refresh tokens.

```sh
curl --user "$CLIENT_ID:$CLIENT_SECRET" "$ISSUER/token" \
  --data-urlencode grant_type=client_credentials \
  --data-urlencode resource=https://api.example.com \
  --data-urlencode scope=read
curl --user "$RESOURCE_CLIENT_ID:$RESOURCE_CLIENT_SECRET" "$ISSUER/introspect" \
  --data-urlencode "token=$ACCESS_TOKEN"
curl --user "$CLIENT_ID:$CLIENT_SECRET" "$ISSUER/revoke" \
  --data-urlencode "token=$ACCESS_TOKEN"
```

The examples use clients registered for `client_secret_basic`. Resource-server
clients need explicit introspection permission and allowed audiences; ownership
of a token alone does not grant inspection authority. Authorized callers may
inspect other clients' access tokens for permitted audiences. Invalid, expired,
revoked, unknown, or out-of-audience tokens return only `{"active":false}`.
Resource servers must enforce audience and scopes and consult introspection;
revocation cannot invalidate an independently cached positive result immediately.
Refresh inspection additionally requires explicit permission and the issuing
client's authentication. Token hints are advisory and never grant authority.

Revocation returns HTTP 200 with an empty body for unknown, already revoked, or
foreign-client tokens. Revoking an access token leaves its refresh family intact.
Revoking any refresh credential, including a consumed one, revokes its whole
family and associated access tokens. Eligible public clients send `client_id`
and their own token. `/introspect` is confidential-client-only.

### Rotating refresh tokens

Refresh is disabled by default. Enable it globally, register both
`authorization_code` and `refresh_token` on the client, and enable offline access
in its OAuth permissions. Request `scope=openid offline_access` (plus desired
profile scopes) and **`prompt=consent`** in the existing PKCE authorization flow.
The user must approve offline access. Ordinary code exchanges without that scope
still issue only access and ID tokens.

```sh
curl "$ISSUER/token" \
  --data-urlencode grant_type=refresh_token \
  --data-urlencode "client_id=$PUBLIC_CLIENT_ID" \
  --data-urlencode "refresh_token=$REFRESH_TOKEN"
```

Confidential clients must also authenticate. Each successful refresh returns a
new access token and replacement refresh token, without an ID token or a new
browser session. Omitted scope retains the current scopes; explicit scope can
only narrow them, permanently. Resource cannot change. The original sign-in time
and absolute expiry never advance; rotation extends inactivity only up to the
absolute deadline.

Serialize refresh calls. Reuse of a consumed credential revokes the whole family,
including the winning token in a concurrent exchange. There is no grace window;
after an ambiguous lost response, sign in again instead of retrying the old
credential. Reuse can also mean that a copy was stolen, so the Overview tells
administrators and links to its audit entry. Hashed replay evidence survives restart and is retained through the
family's maximum lifetime plus its possible access-token lifetime.

Logout ends the browser session but preserves approved offline grants. Account
security changes, client/policy changes, consent revocation, and explicit family
revocation invalidate them. Disabling global refresh blocks exchange but does not
revoke stored families; administrators can revoke them in **Activity → Refresh
tokens** to prevent reuse after re-enabling. Activity loads page 1 automatically,
uses 10 rows per page, and displays safe IDs, family, subject, grant, audience,
absolute/idle expiry, and lifecycle status. A refresh token keeps one row however
often it is renewed, with the number of renewals and the time of the last one.
Expired items cannot be revoked from the admin UI; the protocol revocation
endpoint remains idempotent.

### Legacy password grant

`oauth.passwordGrantEnabled` defaults to false. This optional legacy grant is
prohibited by current OAuth security best practice (RFC 9700); prefer authorization
code with PKCE. It requires a confidential client registered for `password`,
explicit password/grant/resource permissions, and user resource entitlements in
**User detail → OAuth resource access**. An app admin role confers no OAuth scopes.
The username is the account email. The grant issues only a resource access token,
without an ID token, refresh token, session, or consent record. Verification uses
the existing password hash, generic failures, bounded concurrency, rate limits,
and an atomic account/policy recheck. MFA is not implemented; this grant must not
be used to bypass a future required interactive authentication policy.

Administrative settings APIs (admin session and CSRF for writes):

- `GET /api/admin/oauth`: all [API resources](#api-resources) in effect and global grant flags.
- `GET/PUT /api/admin/clients/{id}/oauth-policy`: client permissions.
- `GET/PUT /api/admin/users/{id}/oauth-access`: user resource entitlements.

These permissions are separate from client registration metadata and user
profile claims. Dynamic clients receive none automatically. Saving permissions
invalidates existing affected grants. Data migrates to identity schema version 4;
legacy OIDC access tokens retain their UserInfo behavior and gain no refresh or
resource authority. All three storage backends preserve the same serializable
issuance, rotation, revocation, and rollback contract defined by `identity.Store`.


## Logout and session activity

The provider supports RP-initiated logout at `GET` or form-encoded `POST /logout`,
plus front-channel browser notifications and signed back-channel notifications.
Discovery advertises `end_session_endpoint` and the four logout/session-support
flags. The first-party Sign out action opens the same confirmation flow.

Register these optional fields in the client's **Logout** settings (also accepted
by dynamic registration):

- `backchannel_logout_uri` and `backchannel_logout_session_required`.
- `frontchannel_logout_uri` and `frontchannel_logout_session_required`.
- `post_logout_redirect_uris`: exact allowed return URLs.

Logout URLs use HTTPS in production. The front-channel URI must share its origin
with a registered authorization redirect URI. This implementation supports HTTP(S)
logout return URLs; custom native-app return schemes are not accepted. Local HTTP
is available in the explicit development/test environment.

An RP starts shared logout by navigating to the discovered endpoint with its
`id_token_hint`, optional `client_id`, registered `post_logout_redirect_uri`, and
optional `state`. The provider verifies the hint and asks for confirmation. A
recent expired ID token remains usable as a hint when its session association is
known. Hints do not authorize remote or account-wide termination. Cancelling keeps
the provider session. After confirmation, the completion page attempts browser
notifications and offers a Continue link to the validated return URL with `state`.
An initial server delivery is attempted when the sender is available, with a bounded wait; retries run independently.

Each successful new code exchange records a provider-session/client association
and puts its random `sid` in the ID token. Apps must remember that association
alongside their own local session. Repeated login in the same live association
reuses `sid`; a new association after termination receives a new one. Apps receive
a form-encoded POST containing `logout_token`, an RS256 JWT with `typ=logout+jwt`,
issuer, audience, timestamps, unique `jti`, session identifier, and the standard
back-channel logout event. Validate these claims and the signature against the
provider's JWKS, protect against replay, and invalidate matching local sessions
idempotently. Return HTTP 200 even if the matching session already ended. An
existing browser cookie then fails on the app's next protected request.

Front-channel endpoints are loaded in iframes with `iss` and `sid`; they must permit
framing by the provider and clear the matching app state. Third-party storage or
framing restrictions may prevent this. An iframe load is never treated as an
acknowledgment. Administrator, security, expiry, and remote-device actions use
back-channel notification; browser-only destinations remain unconfirmed when the
affected browser is unavailable. Logging out locally inside an external app alone
does not notify this provider or other apps.

### Session pages and scope

**Your sessions** (`/sessions`) is available to every signed-in account, and
**Activity → Sessions** (`/activity/sessions`) shows everyone's sessions to
administrators. Both have one entry for each browser in which someone signed in. It
says since when, or who ended the session, and lists the apps used in it. For each app
you see whether it was told about the sign-out: confirmed, still trying, failed, asked
through the browser without a confirmation, or impossible because the app has no
logout address. An app can be told in two ways. Once it has confirmed, the other result
is left out. An entry also says which apps keep offline access after the sign-out.

From an entry you can end the session, or only one app's part of it. Ending one app's
part preserves provider SSO, so a subsequent authorization request may sign the app in
again. If an app would keep offline access, the confirmation offers to end that too.
People can also sign out all their other browsers, sign out everywhere, and end an
app's access altogether. Administrators can sign someone out everywhere, and repeat a
failed back-channel notification within the retry window. Bulk sign-out and ending
offline access require password confirmation.

The filter finds open, ended and expired sessions, and those with an app that could not
be told or is not told yet. The search takes people, apps, browsers, IP addresses and
session IDs. People see that an administrator ended their session, but not which one.
**Details** has the full browser text, the IP address from which the browser was last
seen, and, for administrators, the last 50 delivery attempts and a link to the entries
of the session in the [audit log](#audit-log). Last seen means provider-observed
activity; app-only logout and app traffic are not observable here.

`GET /api/user/sessions` and `GET /api/admin/activity/op-sessions` return these entries
with their `apps`. The addresses of the three lists that this page replaces lead to it.

Ordinary logout invalidates session-bound online tokens and pending authorization
requests/codes. Explicitly consented offline grants survive unless separately
revoked. Password/account security changes, disabled/deleted users, client security
changes, and consent revocation invalidate their affected offline grants as well.
Machine grants have no browser session. Existing signed ID tokens cannot be recalled.

### Operations and storage

Session-management mutations return an operation ID and the committed local
outcome, plus a browser completion URL when applicable. Administrators can inspect
`GET /api/admin/logout-operations/{id}` and retry a delivery with
`POST /api/admin/logout-deliveries/{id}/retry`. The original
`POST /api/auth/logout` retains its 204 response and now queues notifications.
All management mutations retain browser-session authorization and CSRF checks.

Schema version 5 adds session associations and a transactional logout outbox to
`identity.json`. Upgrades preserve existing credentials and grants; historical app
sessions cannot be reconstructed, so older unlinked grants keep their existing
lifecycle until expiry or explicit revocation. New authorization flows acquire
complete session linkage. Keep a backup before upgrading; older binaries cannot
read the new schema.

The worker starts with `serve`, expires provider sessions without browser traffic,
and leases one outbound request per process. HTTP requests time out after five
seconds; transient failures and 429 responses retry with exponential backoff and
jitter for up to 24 hours. Redirects are not followed. Restarts recover leases;
local logout stays effective when an RP is unavailable. HTTP acknowledgment proves
receipt, not that an open browser UI refreshed.

Ended sessions, app associations and deliveries are retained for 30 days.
Creation is bounded at 10,000 retained provider sessions, 50,000 app associations,
and 10,000 pending browser interactions. Saturation rejects new creation rather
than dropping delivery intents or preventing termination. Operation summaries
retain at most 10,000 entries. These initial limits and retention periods are fixed.
Idle workers avoid rewriting unchanged storage. Deployments needing shared durable
state across replicas can select the PostgreSQL or MongoDB backend described above.

Outbound logout blocks private, loopback, link-local and unspecified destinations
by default, pins validated DNS results at connection time, and bypasses environment
HTTP proxies. Development allows loopback RPs. For trusted internal production RPs,
configure the narrowest necessary networks:

```yaml
oidc:
  logoutAllowedCIDRs: ["10.20.30.0/24"]
```

Changing a registered back-channel destination does not retarget old pending
notifications; they become failed with `destination_changed`. Activity responses
exclude credentials, credential hashes, raw tokens and destination URLs.

The manual `tests/e2e/logout-sessions.spec.ts` scenario uses two actual local RPs
with independent JWT verification and two browser contexts. It proves local versus
shared logout by checking protected app requests and a still-active second device.
See [the implementation plan](docs/LOGOUT_IMPLEMENTATION_PLAN.md) for the original
scope and [test instructions](tests/README.md) for running it against a disposable
instance. OpenID certification is not claimed.
