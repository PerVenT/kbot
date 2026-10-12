#!/bin/sh
# Render the apiserver AuthenticationConfiguration (structured authn) into
# state/authn/. The issuer's certificateAuthority takes inline PEM, so the
# home-lab root is inlined; the issuer (Traefik wildcard) sends the
# intermediate itself.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
OUT="$ROOT/state/authn/authentication-config.yaml"
CA="$ROOT/certs/home-lab-root.pem"
ISSUER="${OIDC_ISSUER:-https://auth.kbot.app.home.lab}"

[ -s "$CA" ] || { echo "render-authn: missing $CA" >&2; exit 1; }
mkdir -p "$(dirname "$OUT")"

{
  cat <<EOF
apiVersion: apiserver.config.k8s.io/v1beta1
kind: AuthenticationConfiguration
jwt:
  - issuer:
      url: $ISSUER
      audiences:
        - kbot
        - kbot-cli
      audienceMatchPolicy: MatchAny
      certificateAuthority: |
EOF
  tr -d '\r' < "$CA" | sed '/^$/d; s/^/        /'
  cat <<'EOF'
    claimMappings:
      username:
        claim: preferred_username
        prefix: "oidc:"
      groups:
        claim: groups
        prefix: "oidc:"
EOF
} > "$OUT"

echo "render-authn: $OUT"
