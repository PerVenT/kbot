#!/usr/bin/env bash
# kbot у local: локальний образ → kind/k3d → helm upgrade. ghcr.io не використовується.
#   make local-app [SSO_PROVIDER=envoy|traefik]
#
# Тег: VERSION (з git describe), або VERSION-dirty-<unix-ts>, якщо робоче дерево брудне —
# кожна збірка має новий тег, тож под завжди перезапускається на свіжому образі.
#
# Значення infra (імʼя кластера, реєстр, домен, client id) — з variables.tf через infra_var.
# Перевизначення: CLUSTER_NAME, KUBE_CONTEXT, VERSION, ENV.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
cd "$ROOT"
# shellcheck source=infra-vars.sh
source "$ROOT/infra/local/scripts/infra-vars.sh"

CLUSTER_NAME="${CLUSTER_NAME:-$(infra_var cluster name)}"
IMAGE_REPO="$(infra_var registry kbot_image_repository)"
DOMAIN="$(infra_var dns base_domain)"
OIDC_CLIENT_ID="$(infra_var oidc client_id)"
SSO_PROVIDER="${SSO_PROVIDER:-envoy}"
NAMESPACE="${KBOT_NAMESPACE:-kbot}"
ENV_FILE="${ENV_FILE:-platform/envs/${ENV:-local}.yaml}"

die() { echo "local-app: ПОМИЛКА: $*" >&2; exit 1; }

compute_tag() {
  local version dirty
  version="${VERSION:-$(git describe --tags --exact-match 2>/dev/null || echo "$(git describe --tags --abbrev=0 2>/dev/null || echo v0.0.0)-$(git rev-parse --short HEAD 2>/dev/null || echo dev)")}"
  if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
    dirty=1
  else
    dirty=0
  fi
  if [ "$dirty" = 1 ]; then echo "${version}-dirty-$(date +%s)"; else echo "$version"; fi
}

# Завжди локальний Docker Engine у WSL — активний docker context (напр. віддалений prod) ігнорується
export DOCKER_HOST=unix:///var/run/docker.sock

CONTEXT="${KUBE_CONTEXT:-$(kubectl config current-context 2>/dev/null || true)}"
case "$CONTEXT" in
  "k3d-${CLUSTER_NAME}") DISTRO=k3d ;;
  "kind-${CLUSTER_NAME}") DISTRO=kind ;;
  *) die "поточний kube-контекст '${CONTEXT}' — не k3d-${CLUSTER_NAME} / kind-${CLUSTER_NAME}; не імпортую образ у чужий кластер" ;;
esac
case "$SSO_PROVIDER" in envoy|traefik) ;; *) die "SSO_PROVIDER має бути envoy або traefik" ;; esac

TAG="$(compute_tag)"
IMAGE="${IMAGE_REPO}/kbot:${TAG}"

# Образ під архітектуру хоста (без buildx multi-arch — він не потрапляє в локальний Docker)
docker build --build-arg "VERSION=${TAG}" -t "$IMAGE" app

if [ "$DISTRO" = k3d ]; then
  k3d image import "$IMAGE" -c "$CLUSTER_NAME"
else
  kind load docker-image "$IMAGE" --name "$CLUSTER_NAME"
fi

helm upgrade --install kbot ./app/helm \
  --kube-context "$CONTEXT" -n "$NAMESPACE" --create-namespace \
  -f "$ENV_FILE" \
  --set "global.baseDomain=${DOMAIN},oidc.clientId=${OIDC_CLIENT_ID}" \
  --set "image.repository=${IMAGE_REPO},image.tag=${TAG},image.pullPolicy=Never" \
  --set "secret.create=false,httpRoute.enabled=true,route.sso.provider=${SSO_PROVIDER}" \
  --wait --timeout 5m

echo "local-app: kbot → ${IMAGE} (${CONTEXT})"
