#!/bin/sh
# Tear the dev environment down. state/ (kubeconfig, secrets) and compose
# volumes are kept; PURGE=1 (used by `make dev-reset`) removes the volumes.
# Idempotent: missing pieces are not errors.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

CLUSTER=kbot

# compose interpolates HOST_IP even for `down`, so it must be set.
HOST_IP=$(sh scripts/host-ip.sh 2>/dev/null || echo 0.0.0.0)
export HOST_IP

if kind get clusters 2>/dev/null | grep -qx "$CLUSTER"; then
  kind delete cluster --name "$CLUSTER"
else
  echo "dev-down: cluster '$CLUSTER' not found"
fi

if [ "${PURGE:-}" = 1 ]; then
  docker compose down --volumes
  echo "dev down. compose volumes removed."
else
  docker compose down
  echo "dev down. state/ and volumes kept."
fi
