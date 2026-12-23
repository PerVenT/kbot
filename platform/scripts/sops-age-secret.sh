#!/usr/bin/env bash
# Кладе приватний age-ключ у Kubernetes Secret flux-system/sops-age БЕЗ запису на диск і БЕЗ tfstate.
# Ідемпотентний: якщо flux-system/sops-age вже існує (і не задано FORCE=1) — нічого не питає.
#
# Способи передачі ключа (у порядку пріоритету):
#   1. Через env:         SOPS_AGE_KEY="$(pass show kbot/sops-age)" make dev-up
#   2. Через stdin/pipe:  pass show kbot/sops-age | bash platform/scripts/sops-age-secret.sh
#   3. Інтерактивно:      прихований ввід у TTY (read -rs)
set -euo pipefail

if [ "${FORCE:-0}" != "1" ] && kubectl -n flux-system get secret sops-age >/dev/null 2>&1; then
  echo "sops-age-secret: flux-system/sops-age вже існує (пропуск; для заміни: FORCE=1)" >&2
  exit 0
fi

AGE_KEY=""
if [ -n "${SOPS_AGE_KEY:-}" ]; then
  AGE_KEY=$(printf '%s' "$SOPS_AGE_KEY" | tr -d '\r' | grep -m1 '^AGE-SECRET-KEY-1' || true)
elif [ ! -t 0 ]; then
  AGE_KEY=$(tr -d '\r' | grep -m1 '^AGE-SECRET-KEY-1' || true)
else
  printf 'Встав приватний age-ключ (AGE-SECRET-KEY-1...) і натисни Enter: ' >&2
  IFS= read -rs AGE_KEY
  printf '\n' >&2
fi

if ! printf '%s' "$AGE_KEY" | grep -q '^AGE-SECRET-KEY-1[A-Z0-9]\+$'; then
  echo "sops-age-secret: помилка — очікується приватний ключ формату AGE-SECRET-KEY-1..." >&2
  exit 1
fi

kubectl create namespace flux-system --dry-run=client -o yaml | kubectl apply -f -

printf '%s\n' "$AGE_KEY" \
  | kubectl -n flux-system create secret generic sops-age \
      --from-file=age.agekey=/dev/stdin \
      --dry-run=client -o yaml \
  | kubectl apply -f -

unset AGE_KEY SOPS_AGE_KEY
echo "sops-age-secret: flux-system/sops-age оновлено (без диска і tfstate)" >&2
