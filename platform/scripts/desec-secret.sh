#!/usr/bin/env bash
# Secret cert-manager/acme-dns-token (ключ api-token) для ACME DNS-01.
set -euo pipefail
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
TOKEN="$ROOT/state/desec/token"
[ -s "$TOKEN" ] || { echo "desec-secret: немає $TOKEN" >&2; exit 1; }
kubectl -n cert-manager create secret generic acme-dns-token \
  --from-file=api-token="$TOKEN" --dry-run=client -o yaml | kubectl apply -f -
echo "desec-secret: cert-manager/acme-dns-token" >&2