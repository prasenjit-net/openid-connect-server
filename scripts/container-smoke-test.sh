#!/usr/bin/env bash
# Checks a built image: ./scripts/container-smoke-test.sh IMAGE
# Uses its own containers, volume, and random port, and removes them afterwards.
set -euo pipefail

image=${1:?usage: container-smoke-test.sh IMAGE}
name="oidc-smoke-$$"
email=admin@example.com
password=$(openssl rand -hex 16)
work=$(mktemp -d "${TMPDIR:-/tmp}/oidc-smoke.XXXXXX")

cleanup() {
  docker rm -f "$name" "$name-files" >/dev/null 2>&1 || true
  docker volume rm "$name" >/dev/null 2>&1 || true
  rm -rf "$work"
}
trap cleanup EXIT

fail() {
  echo "FAIL: $*" >&2
  docker logs "$name" >&2 2>/dev/null || true
  exit 1
}

wait_healthy() {
  local state
  for _ in $(seq 1 60); do
    state=$(docker inspect -f '{{.State.Health.Status}}' "$name" 2>/dev/null || true)
    [[ $state == healthy ]] && return 0
    sleep 1
  done
  fail "container did not become healthy (last state: ${state:-none})"
}

# Read whole responses before matching: grep -q can close a pipe early, which
# pipefail would report as a failure.
expect() {
  local target=$1 text=$2 body
  body=$(curl -fsS "$target") || fail "$target did not respond"
  [[ $body == *"$text"* ]] || fail "$target did not contain $text"
}

hardened=(--read-only --cap-drop ALL --security-opt no-new-privileges)

[[ $(docker inspect -f '{{.Config.User}}' "$image") == 65532:65532 ]] || fail "image does not run as non-root"

docker create --name "$name-files" "$image" >/dev/null
docker export "$name-files" | tar -tf - >"$work/files"
if grep -E '^(app|data)/.+|(^|/)(\.env[^/]*|identity\.json|config\.yaml|signing-keys|\.secret-protector)(/|$)' "$work/files"; then
  fail "image contains configuration, credentials, or keys"
fi
echo "ok: runs as non-root and contains no local files"

docker run -d --name "$name" "${hardened[@]}" -v "$name:/data" -e APP_OIDC_ENABLED=true \
  -p 127.0.0.1::8080 "$image" >/dev/null
wait_healthy
url="http://$(docker port "$name" 8080/tcp | head -n 1)" # NOSONAR: loopback only
expect "$url/api/public/config" '"setup"' # NOSONAR: loopback only
code=$(docker logs "$name" 2>&1 | sed -n 's/.*setup_code=\([A-Z0-9-]*\).*/\1/p')
setup="{\"code\":\"$code\",\"name\":\"Admin\",\"email\":\"$email\",\"password\":\"$password\"}"
curl -fsS -o /dev/null -H 'Content-Type: application/json' -d "$setup" "$url/api/setup" || fail "browser setup failed" # NOSONAR: loopback only
expect "$url/.well-known/openid-configuration" '"issuer"' # NOSONAR: loopback only
docker rm -f "$name" >/dev/null
docker volume rm "$name" >/dev/null
echo "ok: set up from the browser"

printf '%s' "$password" | docker run --rm -i "${hardened[@]}" -v "$name:/data" -e APP_OIDC_ENABLED=true \
  "$image" init --skip-config --admin-email "$email" --password-stdin
echo "ok: created the first administrator"

docker run -d --name "$name" "${hardened[@]}" -v "$name:/data" -e APP_OIDC_ENABLED=true \
  -p 127.0.0.1::8080 "$image" >/dev/null
wait_healthy
url="http://$(docker port "$name" 8080/tcp | head -n 1)" # NOSONAR: loopback only
expect "$url/" '<div id="root"' # NOSONAR: loopback only
expect "$url/.well-known/openid-configuration" '"issuer"' # NOSONAR: loopback only
login="{\"email\":\"$email\",\"password\":\"$password\"}"
curl -fsS -o /dev/null -H 'Content-Type: application/json' -d "$login" "$url/api/auth/login" || fail "administrator could not sign in" # NOSONAR: loopback only
echo "ok: configured by environment variables"
docker rm -f "$name" >/dev/null

# A mounted file, including a changed port the health check has to follow.
printf 'server:\n  port: 9090\napp:\n  name: Mounted Config\n' >"$work/config.yaml"
chmod 755 "$work"
chmod 644 "$work/config.yaml"
docker run -d --name "$name" "${hardened[@]}" -v "$name:/data" -v "$work/config.yaml:/app/config.yaml:ro" \
  -p 127.0.0.1::9090 "$image" >/dev/null
wait_healthy
url="http://$(docker port "$name" 9090/tcp | head -n 1)" # NOSONAR: loopback only
expect "$url/api/public/config" 'Mounted Config' # NOSONAR: loopback only
echo "ok: configured by a mounted file"
