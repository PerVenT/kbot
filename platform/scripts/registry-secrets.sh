#!/usr/bin/env bash
# Secret ghcr-auth (dockerconfigjson, токен лише read:packages) у flux-system (OCIRepository) і kbot (imagePullSecrets).
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DIR="$ROOT/state/ghcr"
[ -s "$DIR/username" ] && [ -s "$DIR/token" ] || { echo "registry-secrets: потрібні $DIR/username і $DIR/token" >&2; exit 1; }
for ns in flux-system kbot; do
  kubectl create namespace "$ns" --dry-run=client -o yaml | kubectl apply -f -
  kubectl -n "$ns" create secret docker-registry ghcr-auth \
    --docker-server=ghcr.io \
    --docker-username="$(cat "$DIR/username")" \
    --docker-password="$(cat "$DIR/token")" \
    --dry-run=client -o yaml | kubectl apply -f -
done
echo "registry-secrets: ghcr-auth у flux-system, kbot" >&2