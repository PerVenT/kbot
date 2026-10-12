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
else
  echo "dev-bootstrap: GITHUB_TOKEN not set (.env) - ArgoCD cannot read the private repo" >&2
fi
unset GITHUB_TOKEN

helm dependency build "$CHART"
helm upgrade --install argocd-entry "$CHART" --namespace argocd \
  --set env="$ENV_NAME" --set gitBranch="$GIT_BRANCH" --wait --timeout 8m

kubectl -n argocd rollout status deploy/argocd-entry-repo-server --timeout=180s
kubectl -n argocd get deploy
