#!/usr/bin/env sh
# Provision the local-only Mattermost service account used by mattermost-manager.
# It intentionally never prints a password or personal access token.
set -e

umask 077

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
MM_COMPOSE_FILE=${MM_COMPOSE_FILE:-"$REPO_ROOT/docker-compose-mattermost.yml"}
MM_SERVICE=${MM_SERVICE:-mattermost}
MANAGER_URL=${MANAGER_URL:-http://localhost:8081}
MATTERMOST_PUBLIC_URL=${MATTERMOST_PUBLIC_URL:-http://localhost:8065}
# The manager API runs on the Docker network and must use the service hostname.
MATTERMOST_SERVER_URL=${MATTERMOST_SERVER_URL:-http://mattermost:8065}
SERVICE_USERNAME=${SERVICE_USERNAME:-manager-service}
SERVICE_EMAIL=${SERVICE_EMAIL:-manager-service@local.test}
TOKEN_DESCRIPTION=${TOKEN_DESCRIPTION:-mattermost-manager-local-integration}
STATE_DIR=${XDG_STATE_HOME:-"$HOME/.local/state"}/mattermost-manager
TOKEN_FILE=${MANAGER_SERVICE_TOKEN_FILE:-"$STATE_DIR/$SERVICE_USERNAME.pat"}
DRY_RUN=false
CLEANUP=false
ROTATE_TOKEN=false
TMPDIR_CREATED=

usage() {
  cat <<'USAGE'
Usage: scripts/provision-local-manager-service.sh [--dry-run] [--rotate-token] [--cleanup]

Provision or reuse the local Mattermost `manager-service` System Admin and configure
its personal access token through the manager Settings API. The script verifies
Mattermost ping, manager health, settings connectivity, Customers, and Agent
Candidates. It only permits loopback URLs.

Required for settings and API checks:
  MANAGER_ADMIN_EMAIL       Active mattermost-manager application administrator email
  MANAGER_ADMIN_PASSWORD    Corresponding application administrator password

Optional overrides:
  MANAGER_URL=http://127.0.0.1:8081
  MATTERMOST_PUBLIC_URL=http://127.0.0.1:8065
  MATTERMOST_SERVER_URL=http://mattermost:8065
  MM_COMPOSE_FILE=... MM_SERVICE=mattermost
  SERVICE_USERNAME=manager-service SERVICE_EMAIL=manager-service@local.test

--rotate-token  Create a replacement managed PAT and update Settings. Existing
                managed PATs are not revoked unless --cleanup is also supplied.
--cleanup       Opt-in destructive cleanup: revoke only PATs carrying this script's
                managed description, then delete this script's local token file.
--dry-run       Validate local configuration and print the plan without mutations.
USAGE
}

fail() { printf '%s\n' "error: $*" >&2; exit 1; }
info() { printf '%s\n' "$*"; }

is_loopback_url() {
  case "$1" in
    http://localhost:*|http://127.0.0.1:*|http://[::1]:*) return 0 ;;
    *) return 1 ;;
  esac
}

require_command() { command -v "$1" >/dev/null 2>&1 || fail "required command not found: $1"; }

cleanup() {
  if [ -n "$TMPDIR_CREATED" ]; then
    rm -rf -- "$TMPDIR_CREATED"
  fi
}
trap cleanup EXIT HUP INT TERM

while [ "$#" -gt 0 ]; do
  case "$1" in
    --dry-run) DRY_RUN=true ;;
    --rotate-token) ROTATE_TOKEN=true ;;
    --cleanup) CLEANUP=true ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; fail "unknown option: $1" ;;
  esac
  shift
done

is_loopback_url "$MANAGER_URL" || fail "MANAGER_URL must be loopback"
is_loopback_url "$MATTERMOST_PUBLIC_URL" || fail "MATTERMOST_PUBLIC_URL must be loopback"
[ "$MATTERMOST_SERVER_URL" = "http://mattermost:8065" ] || fail "MATTERMOST_SERVER_URL must be the local Docker service URL http://mattermost:8065"
[ -f "$MM_COMPOSE_FILE" ] || fail "Mattermost compose file not found: $MM_COMPOSE_FILE"

require_command docker
require_command curl
require_command jq
require_command openssl

if "$DRY_RUN"; then
  info "dry run: validated local URLs, compose file, and required commands"
  info "dry run: would ensure $SERVICE_USERNAME is a Mattermost System Admin"
  if "$CLEANUP"; then
    info "dry run: would revoke only PATs described as $TOKEN_DESCRIPTION and remove the local token state"
  else
    info "dry run: would reuse a valid configured/local PAT or create one, configure Settings, and verify endpoints"
  fi
  exit 0
fi

[ -n "${MANAGER_ADMIN_EMAIL:-}" ] || fail "MANAGER_ADMIN_EMAIL is required"
[ -n "${MANAGER_ADMIN_PASSWORD:-}" ] || fail "MANAGER_ADMIN_PASSWORD is required"

TMPDIR_CREATED=$(mktemp -d "${TMPDIR:-/tmp}/mattermost-manager.XXXXXX")
chmod 700 "$TMPDIR_CREATED"
COOKIE_JAR="$TMPDIR_CREATED/cookies"
LOGIN_BODY="$TMPDIR_CREATED/login.json"
SETTINGS_BODY="$TMPDIR_CREATED/settings.json"
RESPONSE_BODY="$TMPDIR_CREATED/response.json"
TOKEN_OUTPUT="$TMPDIR_CREATED/token-output"

mmctl() {
  docker compose -f "$MM_COMPOSE_FILE" exec -T "$MM_SERVICE" mmctl --local "$@"
}

# Do not use curl --fail here: its body is needed only for the status parser and
# remains in the private temporary directory.
api_status() {
  method=$1
  endpoint=$2
  body=${3:-}
  if [ -n "$body" ]; then
    curl --silent --show-error --output "$RESPONSE_BODY" --write-out '%{http_code}' \
      --cookie "$COOKIE_JAR" --cookie-jar "$COOKIE_JAR" --request "$method" --header 'Content-Type: application/json' \
      --data-binary "@$body" "$MANAGER_URL$endpoint"
  else
    curl --silent --show-error --output "$RESPONSE_BODY" --write-out '%{http_code}' \
      --cookie "$COOKIE_JAR" --cookie-jar "$COOKIE_JAR" --request "$method" "$MANAGER_URL$endpoint"
  fi
}

managed_token_ids() {
  # mmctl emits an array of token records for --json. Limit revocation to our
  # exact description so unrelated service tokens are never touched.
  mmctl --json token list "$SERVICE_USERNAME" --all | jq -r --arg description "$TOKEN_DESCRIPTION" \
    '.[] | select(.description == $description) | .id'
}

create_managed_token() {
  # Output is captured in a mode-0700 directory, parsed locally, and never
  # emitted to stdout/stderr.
  mmctl --json token generate "$SERVICE_USERNAME" "$TOKEN_DESCRIPTION" >"$TOKEN_OUTPUT"
  token=$(jq -r '[.. | objects | (.token? // .Token? // empty) | select(type == "string" and length > 0)] | first // empty' "$TOKEN_OUTPUT")
  [ -n "$token" ] || fail "mmctl did not return a personal access token"
  mkdir -p "$STATE_DIR"
  chmod 700 "$STATE_DIR"
  printf '%s' "$token" >"$TOKEN_FILE"
  chmod 600 "$TOKEN_FILE"
  token_source=generated
}

if "$CLEANUP"; then
  ids=$(managed_token_ids || fail "could not list managed personal access tokens")
  if [ -n "$ids" ]; then
    printf '%s\n' "$ids" | while IFS= read -r id; do
      [ -n "$id" ] && mmctl token revoke "$id" >/dev/null
    done
  fi
  rm -f -- "$TOKEN_FILE"
  info "revoked managed local integration token(s) and removed local token state"
  exit 0
fi

curl --fail --silent --show-error "$MATTERMOST_PUBLIC_URL/api/v4/system/ping" \
  | jq -e '.status == "OK"' >/dev/null || fail "Mattermost ping failed"
curl --fail --silent --show-error "$MANAGER_URL/api/health" >/dev/null || fail "manager health check failed"

# user search is read-only; create only when the dedicated local account is absent.
if ! mmctl --json user search "$SERVICE_USERNAME" | jq -e --arg username "$SERVICE_USERNAME" \
  'if type == "array" then any(.[]; type == "object" and .username == $username) else (.username == $username) end' >/dev/null; then
  service_password=$(openssl rand -base64 48 | tr -d '\n')
  mmctl user create --email "$SERVICE_EMAIL" --username "$SERVICE_USERNAME" --password "$service_password" --system-admin >/dev/null
  unset service_password
  info "created local Mattermost service account"
else
  # This assignment is idempotent and is explicitly authorized for this local account.
  mmctl roles system_admin "$SERVICE_USERNAME" >/dev/null
  info "reused local Mattermost service account"
fi

# Authenticate to the manager API with a pre-existing manager application admin.
jq -n --arg email "$MANAGER_ADMIN_EMAIL" --arg password "$MANAGER_ADMIN_PASSWORD" \
  '{email: $email, password: $password}' >"$LOGIN_BODY"
status=$(api_status POST /api/v1/auth/login "$LOGIN_BODY")
[ "$status" = 200 ] || fail "manager API login failed"

# First prefer the token already stored in Settings. It is not read or printed;
# the provider's connection test proves it remains valid.
status=$(api_status POST /api/v1/settings/test-connection)
configured_token_valid=false
if [ "$status" = 200 ] && jq -e '.connected == true' "$RESPONSE_BODY" >/dev/null; then
  configured_token_valid=true
fi

token_source=
if ! "$ROTATE_TOKEN" && "$configured_token_valid"; then
  token_source=configured
elif ! "$ROTATE_TOKEN" && [ -f "$TOKEN_FILE" ]; then
  # Avoid putting the token on curl's command line, where other local users can
  # observe it. The temporary config file inherits the restrictive umask.
  curl_config="$TMPDIR_CREATED/curl-token.conf"
  printf 'header = "Authorization: Bearer %s"\n' "$(cat "$TOKEN_FILE")" >"$curl_config"
  if curl --fail --silent --show-error --config "$curl_config" \
       "$MATTERMOST_PUBLIC_URL/api/v4/users/me" >/dev/null; then
    token_source=local-state
  else
    token_source=
  fi
else
  create_managed_token
fi

if [ -z "$token_source" ]; then
  create_managed_token
fi

if [ "$token_source" = configured ]; then
  info "reused token already validated by Settings"
else
  if [ "$token_source" = local-state ]; then
    token=$(cat "$TOKEN_FILE")
    info "reused token from protected local state"
  fi
  jq -n --rawfile token "$TOKEN_FILE" \
    --arg server_url "$MATTERMOST_SERVER_URL" --arg public_url "$MATTERMOST_PUBLIC_URL" \
    '{server_url: $server_url, public_url: $public_url, api_token: $token, default_settings: {}, is_active: true}' >"$SETTINGS_BODY"
  status=$(api_status PATCH /api/v1/settings "$SETTINGS_BODY")
  if [ "$status" != 200 ]; then
    message=$(jq -r '.message // .error // "unknown error"' "$RESPONSE_BODY" 2>/dev/null || printf 'unknown error')
    fail "could not save Mattermost Settings through the manager API (HTTP $status: $message)"
  fi
fi

status=$(api_status POST /api/v1/settings/test-connection)
[ "$status" = 200 ] && jq -e '.connected == true' "$RESPONSE_BODY" >/dev/null \
  || fail "saved Settings did not connect to Mattermost"

status=$(api_status GET '/api/v1/customers?page=1&per_page=1')
[ "$status" = 200 ] && jq -e '.data and .meta' "$RESPONSE_BODY" >/dev/null \
  || fail "Customers API check failed"
status=$(api_status GET '/api/v1/agent-candidates?page=1&per_page=1')
[ "$status" = 200 ] && jq -e '.data and .meta' "$RESPONSE_BODY" >/dev/null \
  || fail "Agent Candidates API check failed"

info "local manager-service provisioning and E2E checks completed"
