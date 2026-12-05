#!/bin/sh
set -eu

url=${1:-}
timeout=${2:-120}

[ -n "$url" ] || {
  printf '%s\n' "Usage: $0 URL [TIMEOUT_SECONDS]" >&2
  exit 2
}

started=$(date +%s)
while :; do
  if curl --fail --silent --show-error --max-time 5 "$url" >/dev/null; then
    printf '%s\n' "Ready: $url"
    exit 0
  fi
  now=$(date +%s)
  if [ $((now - started)) -ge "$timeout" ]; then
    printf '%s\n' "Timed out waiting for $url" >&2
    exit 1
  fi
  sleep 2
done
