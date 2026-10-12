#!/bin/sh
# Generate authelia's runtime secrets into state/authelia/ (gitignored).
# Idempotent: existing files are kept, so tokens/sessions survive `make dev`.
set -eu
# Secrets are owner-only from the moment they are created.
umask 077

ROOT=$(cd "$(dirname "$0")/.." && pwd)
DIR="$ROOT/state/authelia"
IMAGE="${AUTHELIA_IMAGE:-authelia/authelia:4.39}"

mkdir -p "$DIR"
chmod 700 "$DIR"

gen_hex() { # gen_hex <file> <bytes>
  [ -s "$DIR/$1" ] || openssl rand -hex "$2" > "$DIR/$1"
}

gen_hex session_secret 32
gen_hex storage_key 32
gen_hex reset_jwt 32
gen_hex hmac_secret 32
gen_hex client_secret 24

if [ ! -s "$DIR/jwks.pem" ]; then
  openssl genrsa -out "$DIR/jwks.pem" 2048 2>/dev/null
fi

if [ ! -s "$DIR/client_secret_hash" ]; then
  # MSYS_NO_PATHCONV: keep Git Bash from rewriting container-side paths.
  hash=$(MSYS_NO_PATHCONV=1 docker run --rm --entrypoint authelia "$IMAGE" \
    crypto hash generate pbkdf2 --variant sha512 --password "$(cat "$DIR/client_secret")" \
    | grep -oE '\$pbkdf2[^[:space:]]+' | head -n1)
  [ -n "$hash" ] || { echo "authelia-secrets: failed to hash client secret" >&2; exit 1; }
  printf '%s' "$hash" > "$DIR/client_secret_hash"
fi

# Tighten files left over from runs made before the umask was set.
chmod 600 "$DIR"/*

echo "authelia-secrets: ready in state/authelia"
