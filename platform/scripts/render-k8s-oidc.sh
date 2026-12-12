#!/usr/bin/env bash
# AuthenticationConfiguration для kube-apiserver (OIDC через platform-sso) зі state/pki/root.pem.
# Єдиний рендерер для обох шляхів (make local-up → TF; make k3d|kind). Генерується ДО створення кластера.
# Домен і audience — з infra (variables.tf: dns.base_domain, oidc.client_id).
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
# shellcheck source=../../infra/local/scripts/infra-vars.sh
source "$ROOT/infra/local/scripts/infra-vars.sh"
DOMAIN="$(infra_var dns base_domain)"
CLIENT_ID="$(infra_var oidc client_id)"
PKI_DIR="${PKI_DIR:-$ROOT/state/pki}"
OIDC_OUT="${OIDC_OUT:-$ROOT/state/${ENV:-local}/auth-config.yaml}"

[ -s "$PKI_DIR/root.pem" ] || { echo "render-k8s-oidc: немає $PKI_DIR/root.pem — запусти: make pki" >&2; exit 1; }
mkdir -p "$(dirname "$OIDC_OUT")"

{
  cat <<EOF
apiVersion: apiserver.config.k8s.io/v1
kind: AuthenticationConfiguration
jwt:
  - issuer:
      url: https://auth.${DOMAIN}
      audiences:
        - ${CLIENT_ID}
      certificateAuthority: |
EOF
  tr -d '\r' < "$PKI_DIR/root.pem" | sed '/^$/d; s/^/        /'
  cat <<'EOF'
    claimMappings:
      username:
        claim: preferred_username
        prefix: "oidc:"
      groups:
        claim: groups
        prefix: "oidc:"
EOF
} > "$OIDC_OUT"
echo "render-k8s-oidc: $OIDC_OUT (issuer https://auth.${DOMAIN})" >&2
