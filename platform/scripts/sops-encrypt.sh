#!/usr/bin/env bash
# Універсальне шифрування БУДЬ-ЯКОГО Kubernetes Secret через SOPS + .sops.yaml (без plaintext на диску).
# Потребує ТІЛЬКИ публічний ключ із .sops.yaml (приватний ключ НЕ потрібен).
#
# Використання:
#   1. Із живого кластера (namespace/secret-name):
#        bash platform/scripts/sops-encrypt.sh dev kbot/kbot
#        bash platform/scripts/sops-encrypt.sh dev cert-manager/acme-dns-token
#   2. Зі stdin (kubectl --dry-run=client -o yaml | ...):
#        kubectl -n kbot create secret generic kbot --from-literal=token=... --dry-run=client -o yaml \
#          | bash platform/scripts/sops-encrypt.sh dev kbot-secret.enc.yaml
#   3. Із локального YAML-файлу (шифрує у secrets/<name>.enc.yaml):
#        bash platform/scripts/sops-encrypt.sh dev /tmp/my-secret.yaml
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
ENV_NAME="${1:-}"
SRC="${2:-}"
OUT_NAME="${3:-}"

if [ -z "$ENV_NAME" ] || [ -z "$SRC" ]; then
  cat >&2 <<'EOF'
Використання:
  sops-encrypt.sh <env> <namespace>/<secret-name> [out.enc.yaml]   # з кластера
  ... | sops-encrypt.sh <env> <out.enc.yaml>                       # зі stdin
  sops-encrypt.sh <env> <path/to/secret.yaml> [out.enc.yaml]       # з файлу
EOF
  exit 1
fi

command -v sops >/dev/null 2>&1 || { echo "sops-encrypt: sops не знайдено в PATH" >&2; exit 1; }
command -v yq >/dev/null 2>&1 || { echo "sops-encrypt: yq не знайдено в PATH" >&2; exit 1; }

if grep -q 'age1REPLACE_WITH_YOUR_PUBLIC_KEY' "$ROOT/.sops.yaml" 2>/dev/null; then
  echo "sops-encrypt: спочатку встав свій публічний age1... ключ у .sops.yaml" >&2
  exit 1
fi

OUT_DIR="platform/gitops/flux/${ENV_NAME}/secrets"
mkdir -p "$ROOT/$OUT_DIR"

encrypt_stream() {
  local out_rel="$1"
  cd "$ROOT"
  sops --encrypt --input-type yaml --output-type yaml --filename-override "$out_rel" /dev/stdin \
    > "$ROOT/$out_rel"
  echo "sops-encrypt: зашифровано $out_rel" >&2
}

if [ ! -t 0 ]; then
  # Режим stdin: другий аргумент — ім'я вихідного файлу
  case "$SRC" in *.enc.yaml|*.enc.yml) fname="$SRC" ;; *) fname="${SRC}.enc.yaml" ;; esac
  encrypt_stream "${OUT_DIR}/${fname}"
elif [ -f "$SRC" ]; then
  # Режим локального файлу
  base=$(basename "$SRC")
  fname="${OUT_NAME:-${base%.yaml}.enc.yaml}"
  encrypt_stream "${OUT_DIR}/${fname}" < "$SRC"
elif [[ "$SRC" == */* ]]; then
  # Режим namespace/secret-name з живого кластера (прибираємо кластерні метадані)
  ns="${SRC%%/*}"
  name="${SRC#*/}"
  fname="${OUT_NAME:-${ns}-${name}.enc.yaml}"
  kubectl -n "$ns" get secret "$name" -o yaml \
    | yq 'del(.metadata.uid, .metadata.resourceVersion, .metadata.creationTimestamp, .metadata.managedFields, .metadata.annotations."kubectl.kubernetes.io/last-applied-configuration", .metadata.ownerReferences)' \
    | encrypt_stream "${OUT_DIR}/${fname}"
else
  echo "sops-encrypt: невідоме джерело '$SRC' (очікується namespace/secret, файл або stdin)" >&2
  exit 1
fi
