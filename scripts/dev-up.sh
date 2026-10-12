#!/bin/sh
# Bring the dev environment up (idempotent): compose substrate -> kind ->
# bootstrap. Run through `make dev`.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

CLUSTER=kbot
K8S_VERSION="${K8S_VERSION:-1.31}"
KUBECONFIG_FILE="$ROOT/state/kubeconfig"
NODE="$CLUSTER-control-plane"

HOST_IP=$(sh scripts/host-ip.sh)
export HOST_IP

# Absolute path for kind's hostPath mount (Git Bash: Windows form, forward slashes).
abs() { if pwd -W >/dev/null 2>&1; then (cd "$(dirname "$1")" && printf '%s/%s' "$(pwd -W)" "$(basename "$1")"); else printf '%s' "$1"; fi; }

echo "== dev-up: substrate (HOST_IP=$HOST_IP)"
sh scripts/authelia-secrets.sh
docker compose up -d --build

echo "== dev-up: kind cluster '$CLUSTER' (k8s v$K8S_VERSION)"
sh scripts/render-authn.sh
sed "s|__AUTHN_FILE__|$(abs "$ROOT/state/authn/authentication-config.yaml")|" scripts/kind.yaml > state/kind.yaml

if kind get clusters 2>/dev/null | grep -qx "$CLUSTER"; then
  echo "dev-up: cluster '$CLUSTER' already exists"
else
  kind create cluster --config state/kind.yaml --image "kindest/node:v$K8S_VERSION.0" --kubeconfig "$KUBECONFIG_FILE"
fi

# Always refresh: a recreated cluster has a new CA, a stale kubeconfig breaks TLS.
kind export kubeconfig --name "$CLUSTER" --kubeconfig "$KUBECONFIG_FILE"
# The host cannot reach its own LAN IP through Docker Desktop, so local
# kubectl uses loopback (127.0.0.1 is in the apiserver cert SANs).
sed -i "s|server: https://[0-9.]*:6443|server: https://127.0.0.1:6443|" "$KUBECONFIG_FILE"

# Traefik (in the cluster) reaches authelia by container name over the `kind`
# docker network. Re-attach every run: a recreated container loses it.
docker network inspect kind --format '{{range .Containers}}{{.Name}} {{end}}' | grep -qw kbot-authelia \
  || docker network connect kind kbot-authelia

# The apiserver (hostNetwork) must resolve the OIDC issuer; node DNS knows
# nothing about the zone, so pin it in the node's /etc/hosts. Point it at the
# node's own address on the kind network (Traefik listens there on hostPort
# 443): the host's LAN IP is not reachable from inside the node under
# Docker Desktop. The address is re-read every run.
NODE_IP=$(docker inspect -f '{{(index .NetworkSettings.Networks "kind").IPAddress}}' "$NODE")
MSYS_NO_PATHCONV=1 docker exec "$NODE" sh -c "grep -q '^$NODE_IP auth.kbot.app.home.lab' /etc/hosts || { grep -v 'kbot.app.home.lab' /etc/hosts > /tmp/hosts && printf '%s auth.kbot.app.home.lab api.kbot.app.home.lab\n' '$NODE_IP' >> /tmp/hosts && cat /tmp/hosts > /etc/hosts; }"

# The apiserver got its own copy of /etc/hosts when its pod started, so check
# what the apiserver process itself sees (not the node's file) and recreate
# the static pod only if that copy lacks the current address. Several
# sandboxes can exist (leftovers from earlier restarts): handle each.
apiserver_sees_issuer() {
  MSYS_NO_PATHCONV=1 docker exec "$NODE" sh -c "pid=\$(pgrep -x kube-apiserver | head -n1); [ -n \"\$pid\" ] && grep -q '^$NODE_IP auth.kbot.app.home.lab' /proc/\$pid/root/etc/hosts"
}
if ! apiserver_sees_issuer; then
  MSYS_NO_PATHCONV=1 docker exec "$NODE" sh -c 'for pod in $(crictl pods --name kube-apiserver -q); do crictl stopp "$pod" && crictl rmp "$pod"; done' >/dev/null
  echo "dev-up: apiserver restarting to pick up the issuer address"
  sleep 5
  i=0; until kubectl --kubeconfig "$KUBECONFIG_FILE" get nodes >/dev/null 2>&1 && apiserver_sees_issuer; do
    i=$((i + 1)); [ "$i" -lt 60 ] || { echo "dev-up: apiserver did not come back with the issuer address" >&2; exit 1; }
    sleep 3
  done
fi

kubectl --kubeconfig "$KUBECONFIG_FILE" wait --for=condition=Ready node --all --timeout=180s

# Secrets and ArgoCD bootstrap (added by later tasks) run here when present.
if [ -f scripts/dev-bootstrap.sh ]; then
  sh scripts/dev-bootstrap.sh
fi

echo
echo "dev up. kubeconfig: state/kubeconfig"
echo "  export KUBECONFIG=\"$KUBECONFIG_FILE\""
echo "  OIDC issuer:  https://auth.kbot.app.home.lab   (via Traefik, after bootstrap)"
echo "  DNS:          zone kbot.app.home.lab -> $HOST_IP on udp/tcp ${DNS_PORT:-5300}"
