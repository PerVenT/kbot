#!/usr/bin/env bash
set -euo pipefail

: "${DOMAIN:?DOMAIN is required}"
mkdir -p state/k3d

CA_PEM="$(kubectl get secret mesh-ca-public -n traefik -o jsonpath='{.data.tls\.ca}' | base64 -d)"

{
  cat <<EOF
apiVersion: apiserver.config.k8s.io/v1
kind: AuthenticationConfiguration
jwt:
  - issuer:
      url: https://auth.${DOMAIN}
      audiences:
        - kbot
      certificateAuthority: |
EOF
  printf '%s\n' "$CA_PEM" | tr -d '\r' | sed '/^$/d; s/^/        /'
  cat <<'EOF'
    claimMappings:
      username:
        claim: preferred_username
        prefix: "oidc:"
      groups:
        claim: groups
        prefix: "oidc:"
EOF
} > state/k3d/auth-config.yaml