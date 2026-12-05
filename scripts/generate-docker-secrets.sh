#!/bin/sh
set -eu

root=${1:-secrets}
jwt_dir="$root/jwt"
public_dir="$jwt_dir/public"
kid=${JWT_ACTIVE_KID:-primary}

umask 077
mkdir -p "$public_dir"

if [ -e "$jwt_dir/private.pem" ] || [ -e "$public_dir/$kid.pem" ]; then
  printf '%s\n' "Refusing to overwrite existing JWT keys under $jwt_dir" >&2
  exit 1
fi

command -v openssl >/dev/null 2>&1 || {
  printf '%s\n' "openssl is required" >&2
  exit 1
}

openssl genpkey -algorithm ED25519 -out "$jwt_dir/private.pem"
openssl pkey -in "$jwt_dir/private.pem" -pubout -out "$public_dir/$kid.pem"
chmod 600 "$jwt_dir/private.pem" "$public_dir/$kid.pem"

printf 'JWT_ACTIVE_KID=%s\n' "$kid"
printf 'INTEGRATION_ENCRYPTION_KEY=%s\n' "$(openssl rand -base64 32 | tr -d '\n')"
printf 'WEBHOOK_SECRET=%s\n' "$(openssl rand -hex 32)"
printf '%s\n' "Keys generated under $jwt_dir. Copy the printed secrets into .env.docker."
