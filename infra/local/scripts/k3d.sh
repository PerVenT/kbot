#!/usr/bin/env bash
# k3d (k3s у Docker): 1 server + 2 agents, кожна нода 2 CPU × 2 GB, default namespace = dev
# Використання: ./scripts/k3s.sh [up|down|status]
# shellcheck source=scripts/common.sh
source "$(dirname "$0")/common.sh"

CONTEXT="k3d-${CLUSTER_NAME}"
# auth-config рендерить make oidc-config (platform/scripts/render-k8s-oidc.sh)
AUTH_CONFIG="${AUTH_CONFIG:-${PWD}/state/${ENV:-local}/auth-config.yaml}"

use_podman_socket() {
  [[ "$ENGINE" == podman ]] || return 0
  # k3d працює через Docker API — направляємо його на сокет Podman
  if [[ -z "${DOCKER_HOST:-}" ]]; then
    local sock
    sock="$(podman info --format '{{.Host.RemoteSocket.Path}}' 2>/dev/null || true)"
    [[ -n "$sock" ]] || die "Не знайдено сокет Podman. Увімкніть: systemctl --user enable --now podman.socket"
    export DOCKER_HOST="unix://${sock#unix://}"
  fi
  export DOCKER_SOCK="${DOCKER_HOST#unix://}"
  log "k3d → Podman через DOCKER_HOST=$DOCKER_HOST"
}

up() {
  preflight
  ensure_tool k3d
  ensure_tool kubectl
  use_podman_socket

  if k3d cluster list 2>/dev/null | awk 'NR>1 {print $1}' | grep -qx "$CLUSTER_NAME"; then
    log "Кластер '$CLUSTER_NAME' вже існує (зупинений) — запускаю..."
    k3d cluster start "$CLUSTER_NAME"
    k3d kubeconfig merge "$CLUSTER_NAME" --kubeconfig-switch-context >/dev/null
    wait_nodes_ready
    show_summary "k3d-${CLUSTER_NAME}-"
    return 0
  fi

  local agents=$(( NODES - 1 ))
  log "Створюю k3d-кластер '$CLUSTER_NAME' (1 server + $agents agents, рушій $ENGINE)"
  # Rootless Podman: kubelet не може писати в /proc/sys/{vm/overcommit_memory,kernel/panic}
  # і падає ("Failed to start ContainerManager") → вмикаємо KubeletInUserNamespace
  local extra=()
  if [[ "$ENGINE" == podman ]]; then
    extra+=(--k3s-arg "--kubelet-arg=feature-gates=KubeletInUserNamespace=true@all")
  fi
  mkdir -p "$(dirname "$AUTH_CONFIG")"
  if [[ ! -s "$AUTH_CONFIG" ]]; then
    cat > "$AUTH_CONFIG" <<'EOF'
apiVersion: apiserver.config.k8s.io/v1
kind: AuthenticationConfiguration
jwt: []
EOF
  fi
  # --servers-memory/--agents-memory — нативний ліміт RAM у k3d;
  # ліміт CPU k3d не підтримує → застосовуємо після створення через '$ENGINE update'
  k3d cluster create "$CLUSTER_NAME" \
    ${extra[@]+"${extra[@]}"} \
    --servers 1 \
    --agents "$agents" \
    --servers-memory "${NODE_MEMORY_MB}m" \
    --agents-memory "${NODE_MEMORY_MB}m" \
    --port "80:80@loadbalancer" \
    --port "443:443@loadbalancer" \
    --kubeconfig-update-default \
    --kubeconfig-switch-context \
    --wait \
    --volume "${AUTH_CONFIG}:/etc/rancher/k3s/oidc/auth-config.yaml@server:*" \
    --k3s-arg "--kube-apiserver-arg=authentication-config=/etc/rancher/k3s/oidc/auth-config.yaml@server:*" \
    --k3s-arg "--disable=traefik@server:*"

  # shellcheck disable=SC2046  # імена нод без пробілів; без mapfile — сумісно з bash 3.2 (macOS)
  limit_node_containers $(k3d node list | awk -v c="$CLUSTER_NAME" 'NR>1 && $3==c && ($2=="server" || $2=="agent") {print $1}')
  # Встановити Gateway API CRDs у кластер
  kubectl apply --server-side -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.0/standard-install.yaml
  kubectl config use-context "$CONTEXT" >/dev/null
  wait_nodes_ready
  set_default_namespace
  show_summary "k3d-${CLUSTER_NAME}-"
}

down()   { ensure_tool k3d; use_podman_socket; k3d cluster delete "$CLUSTER_NAME"; }
status() { ensure_tool k3d; use_podman_socket; k3d cluster list; k3d node list; kubectl --context "$CONTEXT" get nodes -o wide 2>/dev/null || true; }

case "${1:-up}" in
  up) up ;; down) down ;; status) status ;;
  *) die "Використання: $0 [up|down|status]" ;;
esac
