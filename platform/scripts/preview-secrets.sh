#!/usr/bin/env bash
# Секрети для Ephemeral PR Previews у flux-system:
#   1. github-api-token (keys: username, password) — строго Fine-grained PAT (Read-only: Metadata + Pull requests), БЕЗ fallback на gh auth token.
#   2. telegram-notify (keys: token, chat_id) — бот і чат для сповіщень Flux notification-controller.
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
GH_TOKEN_FILE="$ROOT/state/github/preview-environment-token"
TG_TOKEN_FILE="$ROOT/state/telegram/token"
TG_CHAT_FILE="$ROOT/state/telegram/ids"

missing=0
if [ ! -s "$GH_TOKEN_FILE" ]; then
  cat >&2 <<EOF
preview-secrets: немає $GH_TOKEN_FILE
Створити Fine-grained PAT у GitHub (Settings -> Developer settings -> Fine-grained tokens):
  - Repository access: Only select repositories -> PerVenT/kbot
  - Permissions: Metadata (Read-only), Pull requests (Read-only)
  - Зберегти токен у $GH_TOKEN_FILE (chmod 600)
EOF
  missing=1
fi

if [ ! -s "$TG_TOKEN_FILE" ] || [ ! -s "$TG_CHAT_FILE" ]; then
  cat >&2 <<EOF
preview-secrets: потрібні $TG_TOKEN_FILE і $TG_CHAT_FILE
  - $TG_TOKEN_FILE: токен Telegram-бота (від @BotFather)
  - $TG_CHAT_FILE: ID чату/групи (напр. -1001234567890 або @channel)
EOF
  missing=1
fi

[ "$missing" -eq 0 ] || exit 1

GH_TOKEN=$(tr -d '\r\n' < "$GH_TOKEN_FILE")
TG_TOKEN=$(tr -d '\r\n' < "$TG_TOKEN_FILE")
TG_CHAT=$(tr -d '\r\n' < "$TG_CHAT_FILE")

kubectl create namespace flux-system --dry-run=client -o yaml | kubectl apply -f -

kubectl -n flux-system create secret generic github-api-token \
  --from-literal=username=git \
  --from-literal=password="$GH_TOKEN" \
  --dry-run=client -o yaml | kubectl apply -f -

# Лапки навколо chat_id потрібні, щоб після kustomize + Flux postBuild числовий ID (-100...) лишався YAML-рядком
kubectl -n flux-system create secret generic telegram-notify \
  --from-literal=token="$TG_TOKEN" \
  --from-literal=chat_id="\"$TG_CHAT\"" \
  --dry-run=client -o yaml | kubectl apply -f -

echo "preview-secrets: flux-system/github-api-token, flux-system/telegram-notify" >&2
