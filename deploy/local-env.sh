#!/bin/sh
set -eu
umask 077
file=$(mktemp deploy/.env.XXXXXX)
trap 'rm -f "$file"' EXIT
for key in POSTGRES_PASSWORD DIAGNOSTIC_PASSWORD LOAD_PASSWORD MCP_HTTP_TOKEN NATS_ADMIN_PASSWORD NATS_READ_PASSWORD; do
    value=$(openssl rand -hex 32)
    case "$key" in NATS_*) value="nats$value" ;; esac
    printf '%s=%s\n' "$key" "$value" >>"$file"
done
ln "$file" deploy/.env
