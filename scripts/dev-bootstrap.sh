#!/bin/sh
# Bootstrap the cluster: age key for ArgoCD's sops tooling, then the shared
# argocd-entry chart (ArgoCD + root Application). Called by dev-up.sh once
# the cluster is Ready. Idempotent (`helm upgrade --install`, `apply`).
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

KUBECONFIG_FILE="${KUBECONFIG_FILE:-$ROOT/state/kubeconfig}"
export KUBECONFIG="$KUBECONFIG_FILE"
ENV_NAME="${ENV_NAME:-dev}"
GIT_BRANCH="${GIT_BRANCH:-$(git rev-parse --abbrev-ref HEAD)}"
CHART=deploy/platform/argocd-entry

[ -s age.key ] || { echo "dev-bootstrap: age.key missing (age-keygen -o age.key)" >&2; exit 1; }

echo "== dev-bootstrap: argocd (env=$ENV_NAME, branch=$GIT_BRANCH)"
kubectl create namespace argocd --dry-run=client -o yaml | kubectl apply -f -

# The private key never goes to git; repo-server mounts it for sops.
kubectl -n argocd create secret generic argocd-age-key \
  --from-file=agekey.txt=age.key --dry-run=client -o yaml | kubectl apply -f -

# Secrets the platform needs before ArgoCD syncs it (ciphertext in git, sops).
# sops on Windows defaults to %AppData% for the key, so point it at age.key.
export SOPS_AGE_KEY_FILE="$ROOT/age.key"
kubectl create namespace traefik --dry-run=client -o yaml | kubectl apply -f -
sops --decrypt deploy/secrets/traefik-wildcard.enc.yaml | kubectl apply -f -
# public home-lab root: Traefik verifies authelia's own TLS cert against it
kubectl -n traefik create secret generic home-lab-root \
  --from-file=tls.ca=certs/home-lab-root.pem --from-file=ca.crt=certs/home-lab-root.pem \
  --dry-run=client -o yaml | kubectl apply -f -
# redis password: same source as kbot's (kbot-secrets), applied for redis
REDIS_PW=$(sops --decrypt --extract '["secrets"]["REDIS_PASSWORD"]' deploy/secrets/kbot-secrets.enc.yaml | tr -d '\r\n')
printf '%s\n' 'apiVersion: v1' 'kind: Secret' 'metadata:' '  name: redis-auth' '  namespace: default' \
  'stringData:' "  password: \"$REDIS_PW\"" | kubectl apply -f -
unset REDIS_PW

# Private repo: ArgoCD reads it with a GitHub token from .env (never in git).
REPO_URL=$(sed -n 's/^repoURL: *//p' "$CHART/values.yaml" | head -n1)
if [ -z "${GITHUB_TOKEN:-}" ] && [ -f .env ]; then
  GITHUB_TOKEN=$(grep -E '^GITHUB_TOKEN=' .env | head -n1 | cut -d= -f2- | tr -d '\r"')
fi
if [ -n "${GITHUB_TOKEN:-}" ]; then
  # via stdin so the token never appears in the process arguments
  printf '%s\n' \
    'apiVersion: v1' 'kind: Secret' 'metadata:' '  name: repo-kbot' '  namespace: argocd' \
    '  labels:' '    argocd.argoproj.io/secret-type: repository' \
    'stringData:' '  type: git' "  url: $REPO_URL" '  username: x-access-token' "  password: \"$GITHUB_TOKEN\"" \
    | kubectl apply -f -
  # pull secret for the private ghcr images CI publishes (the token needs
  # read:packages; the owner doubles as the registry user name)
  OWNER=$(printf '%s' "$REPO_URL" | sed -E 's|https://github.com/([^/]+)/.*|\1|')
  AUTH=$(printf '%s' "$OWNER:$GITHUB_TOKEN" | base64 | tr -d '\n')
  printf '%s\n' 'apiVersion: v1' 'kind: Secret' 'metadata:' '  name: ghcr' '  namespace: default' \
    'type: kubernetes.io/dockerconfigjson' 'stringData:' \
    "  .dockerconfigjson: '{\"auths\":{\"ghcr.io\":{\"auth\":\"$AUTH\"}}}'" \
    | kubectl apply -f -
  unset OWNER AUTH
else
  echo "dev-bootstrap: GITHUB_TOKEN not set (.env) - ArgoCD cannot read the private repo" >&2
fi
unset GITHUB_TOKEN

helm dependency build "$CHART"
helm upgrade --install argocd-entry "$CHART" --namespace argocd \
  --set env="$ENV_NAME" --set gitBranch="$GIT_BRANCH" --wait --timeout 8m

kubectl -n argocd rollout status deploy/argocd-entry-repo-server --timeout=180s
kubectl -n argocd get deploy

# ArgoCD loads argocd-server-tls only at startup, and cert-manager issues it
# later, through GitOps. Wait for it, then restart the server once per
# certificate (marker annotation on the pod template).
echo "== dev-bootstrap: waiting for argocd-server-tls (issued via ArgoCD)"
i=0
until kubectl -n argocd get secret argocd-server-tls >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -ge 100 ]; then
    echo "dev-bootstrap: argocd-server-tls not issued yet - check 'kubectl -n argocd get applications', then re-run make dev" >&2
    exit 0
  fi
  sleep 6
done
SHA=$(kubectl -n argocd get secret argocd-server-tls -o jsonpath='{.data.tls\.crt}' | sha256sum | cut -c1-16)
CUR=$(kubectl -n argocd get deploy argocd-entry-server -o jsonpath='{.spec.template.metadata.annotations.kbot\.dev/tls-sha}')
if [ "$SHA" != "$CUR" ]; then
  kubectl -n argocd patch deploy argocd-entry-server --type merge \
    -p "{\"spec\":{\"template\":{\"metadata\":{\"annotations\":{\"kbot.dev/tls-sha\":\"$SHA\"}}}}}"
  kubectl -n argocd rollout status deploy/argocd-entry-server --timeout=180s
fi
