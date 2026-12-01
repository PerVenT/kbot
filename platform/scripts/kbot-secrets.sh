#!/usr/bin/env bash
# Ідемпотентна синхронізація секретів kbot із ./state/kbot/ у K8s Secret/kbot.
set -euo pipefail
umask 077

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DIR="$ROOT/state/kbot"
KBOT_NS="${KBOT_NAMESPACE:-kbot}"

mkdir -p "$DIR"
chmod 700 "$DIR"

# 1. TELE_TOKEN: беремо з state/kbot/token або з env TELE_TOKEN
if [ ! -s "$DIR/token" ]; then
  if [ -n "${TELE_TOKEN:-}" ]; then
    printf '%s' "$TELE_TOKEN" > "$DIR/token"
  else
    echo "kbot-secrets: немає $DIR/token (поклади туди TELE_TOKEN або передай env TELE_TOKEN=...)" >&2
    exit 1
  fi
fi

# 2. SESSION_ENC_KEY: генеруємо автоматично, якщо ще немає
if [ ! -s "$DIR/session_enc_key" ]; then
  openssl rand -base64 32 | tr -d '\r\n' > "$DIR/session_enc_key"
fi

# 3. ALLOWED_TELEGRAM_IDS (опціонально): беремо з state/kbot/allowed_telegram_ids або з env
if [ ! -s "$DIR/allowed_telegram_ids" ] && [ -n "${ALLOWED_TELEGRAM_IDS:-}" ]; then
  printf '%s' "$ALLOWED_TELEGRAM_IDS" > "$DIR/allowed_telegram_ids"
fi

chmod 600 "$DIR"/*

kubectl create namespace "$KBOT_NS" --dry-run=client -o yaml | kubectl apply -f -

ARGS=(
  --from-file=token="$DIR/token"
  --from-file=sessionEncKey="$DIR/session_enc_key"
)
if [ -s "$DIR/allowed_telegram_ids" ]; then
  ARGS+=(--from-file=allowedTelegramIds="$DIR/allowed_telegram_ids")
fi

kubectl -n "$KBOT_NS" create secret generic kbot \
  "${ARGS[@]}" --dry-run=client -o yaml | kubectl apply -f -

echo "kbot-secrets: готово (namespace: $KBOT_NS, джерело: $DIR)"
