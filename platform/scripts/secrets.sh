#!/usr/bin/env bash
# Єдина точка керування секретами платформи (замість 7 окремих скриптів).
# Підкоманди:
#   secrets.sh sops-age                       — кладе приватний age-ключ у flux-system/sops-age (env/pipe/TTY, без диска й tfstate)
#   secrets.sh sops-gcp-kms                   — кладе GSA JSON (тільки cryptoKeyDecrypter) у flux-system/sops-gcp-kms через pipe/stdin
#   secrets.sh encrypt <env> <src> [out]      — шифрує будь-який Secret через SOPS + .sops.yaml (кластер ns/name | stdin | файл)
#   secrets.sh local-sync                     — генерує та синхронізує секрети Authelia + kbot для local env (без SOPS)
#   secrets.sh local-kbot                     — синхронізує лише Secret/kbot для local env (dev-gitops)
set -euo pipefail
umask 077

ROOT=$(cd "$(dirname "$0")/../.." && pwd)

# Ідемпотентний хелпер: створює namespace і застосовує Secret
apply_secret() {
  local ns="$1" name="$2"
  shift 2
  kubectl create namespace "$ns" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
  kubectl -n "$ns" create secret generic "$name" "$@" --dry-run=client -o yaml | kubectl apply -f -
}

cmd_sops_age() {
  if [ "${FORCE:-0}" != "1" ] && kubectl -n flux-system get secret sops-age >/dev/null 2>&1; then
    echo "secrets: flux-system/sops-age вже існує (пропуск; для заміни: FORCE=1)" >&2
    return 0
  fi

  local age_key=""
  if [ -n "${SOPS_AGE_KEY:-}" ]; then
    age_key=$(printf '%s' "$SOPS_AGE_KEY" | tr -d '\r' | grep -m1 '^AGE-SECRET-KEY-1' || true)
  elif [ ! -t 0 ]; then
    age_key=$(tr -d '\r' | grep -m1 '^AGE-SECRET-KEY-1' || true)
  else
    printf 'Встав приватний age-ключ (AGE-SECRET-KEY-1...) і натисни Enter: ' >&2
    IFS= read -rs age_key
    printf '\n' >&2
  fi

  if ! printf '%s' "$age_key" | grep -q '^AGE-SECRET-KEY-1[A-Z0-9]\+$'; then
    echo "secrets: помилка — очікується приватний ключ формату AGE-SECRET-KEY-1..." >&2
    exit 1
  fi

  printf '%s\n' "$age_key" | apply_secret flux-system sops-age --from-file=age.agekey=/dev/stdin
  unset age_key SOPS_AGE_KEY
  echo "secrets: flux-system/sops-age оновлено (без диска і tfstate)" >&2
}

cmd_sops_gcp_kms() {
  if [ "${FORCE:-0}" != "1" ] && kubectl -n flux-system get secret sops-gcp-kms >/dev/null 2>&1; then
    echo "secrets: flux-system/sops-gcp-kms вже існує (пропуск; для заміни: FORCE=1)" >&2
    return 0
  fi

  if [ -t 0 ]; then
    cat >&2 <<'EOF'
secrets: передай GSA JSON-ключ (роль roles/cloudkms.cryptoKeyDecrypter) через pipe/stdin, без запису на диск:
  gcloud iam service-accounts keys create /dev/stdout \
    --iam-account=flux-sops-decrypt@<PROJECT_ID>.iam.gserviceaccount.com \
    | bash platform/scripts/secrets.sh sops-gcp-kms
EOF
    exit 1
  fi

  local gsa_json
  gsa_json=$(cat)
  if ! printf '%s' "$gsa_json" | jq -e '.type == "service_account" and .private_key != null' >/dev/null 2>&1; then
    echo "secrets: помилка — очікується валідний GCP Service Account JSON" >&2
    exit 1
  fi

  printf '%s' "$gsa_json" | apply_secret flux-system sops-gcp-kms --from-file=sops.gcp-kms.json=/dev/stdin
  unset gsa_json
  echo "secrets: flux-system/sops-gcp-kms оновлено (без диска і tfstate)" >&2
}

cmd_encrypt() {
  local env_name="${1:-}" src="${2:-}" out_name="${3:-}"
  if [ -z "$env_name" ] || [ -z "$src" ]; then
    cat >&2 <<'EOF'
Використання:
  secrets.sh encrypt <env> <namespace>/<secret-name> [out.enc.yaml]   # з кластера
  ... | secrets.sh encrypt <env> <out.enc.yaml>                       # зі stdin
  secrets.sh encrypt <env> <path/to/secret.yaml> [out.enc.yaml]       # з файлу
EOF
    exit 1
  fi

  command -v sops >/dev/null 2>&1 || { echo "secrets: sops не знайдено в PATH" >&2; exit 1; }
  command -v yq >/dev/null 2>&1 || { echo "secrets: yq не знайдено в PATH" >&2; exit 1; }

  if grep -q 'age1REPLACE_WITH_YOUR_PUBLIC_KEY' "$ROOT/.sops.yaml" 2>/dev/null; then
    echo "secrets: спочатку встав свій публічний age1... ключ у .sops.yaml" >&2
    exit 1
  fi

  local out_dir="platform/gitops/flux/${env_name}/secrets"
  mkdir -p "$ROOT/$out_dir"

  _enc_stream() {
    local out_rel="$1"
    (cd "$ROOT" && sops --encrypt --input-type yaml --output-type yaml --filename-override "$out_rel" /dev/stdin > "$ROOT/$out_rel")
    echo "secrets: зашифровано $out_rel" >&2
  }

  if [ -f "$src" ]; then
    local base fname
    base=$(basename "$src")
    fname="${out_name:-${base%.yaml}.enc.yaml}"
    _enc_stream "${out_dir}/${fname}" < "$src"
  elif [[ "$src" == */* ]]; then
    local ns="${src%%/*}" name="${src#*/}" fname
    fname="${out_name:-${ns}-${name}.enc.yaml}"
    kubectl -n "$ns" get secret "$name" -o yaml \
      | yq 'del(.metadata.uid, .metadata.resourceVersion, .metadata.creationTimestamp, .metadata.managedFields, .metadata.annotations."kubectl.kubernetes.io/last-applied-configuration", .metadata.ownerReferences)' \
      | _enc_stream "${out_dir}/${fname}"
  elif [ ! -t 0 ]; then
    local fname="$src"
    case "$fname" in *.enc.yaml|*.enc.yml) ;; *) fname="${fname}.enc.yaml" ;; esac
    _enc_stream "${out_dir}/${fname}"
  else
    echo "secrets: невідоме джерело '$src' (очікується namespace/secret, файл або stdin)" >&2
    exit 1
  fi
}

cmd_local_kbot() {
  local dir="$ROOT/state/kbot" ns="${KBOT_NAMESPACE:-kbot}"
  mkdir -p "$dir"
  chmod 700 "$dir"

  if [ ! -s "$dir/token" ]; then
    if [ -n "${TELE_TOKEN:-}" ]; then
      printf '%s' "$TELE_TOKEN" > "$dir/token"
    else
      echo "secrets: немає $dir/token (поклади туди TELE_TOKEN або передай env TELE_TOKEN=...)" >&2
      exit 1
    fi
  fi
  [ -s "$dir/session_enc_key" ] || openssl rand -base64 32 | tr -d '\r\n' > "$dir/session_enc_key"
  if [ ! -s "$dir/allowed_telegram_ids" ] && [ -n "${ALLOWED_TELEGRAM_IDS:-}" ]; then
    printf '%s' "$ALLOWED_TELEGRAM_IDS" > "$dir/allowed_telegram_ids"
  fi
  chmod 600 "$dir"/*

  local args=(
    --from-file=token="$dir/token"
    --from-file=sessionEncKey="$dir/session_enc_key"
  )
  [ -s "$dir/allowed_telegram_ids" ] && args+=(--from-file=allowedTelegramIds="$dir/allowed_telegram_ids")

  apply_secret "$ns" kbot "${args[@]}"
  echo "secrets: kbot/kbot синхронізовано ($ns)" >&2
}

cmd_local_authelia() {
  # shellcheck source=infra/local/scripts/common.sh
  source "$ROOT/infra/local/scripts/common.sh"

  local dir="$ROOT/state/authelia"
  local ns="${SSO_NAMESPACE:-platform-sso}"
  local domain="${DOMAIN:?DOMAIN is required (pass via Makefile or env)}"
  local image="${AUTHELIA_IMAGE:-ghcr.io/authelia/authelia:4.39.24}"
  local users="${AUTHELIA_USERS:-admin dev qa pm user}"
  local extra_groups="${SSO_EXTRA_GROUPS:-}"
  mkdir -p "$dir"
  chmod 700 "$dir"

  _gen_hex() { [ -s "$dir/$1" ] || openssl rand -hex "$2" | tr -d '\r\n' > "$dir/$1"; }
  _gen_hex session_secret 32
  _gen_hex storage_key 32
  _gen_hex reset_jwt 32
  _gen_hex oidc_hmac 32
  _gen_hex argocd_client_secret 24

  [ -s "$dir/jwks.pem" ] || openssl genrsa -out "$dir/jwks.pem" 2048

  if [ ! -s "$dir/argocd_client_secret_hash" ]; then
    "$ENGINE" run --rm --entrypoint authelia "$image" \
      crypto hash generate pbkdf2 --password "$(cat "$dir/argocd_client_secret")" \
      | grep -oE '\$pbkdf2[^[:space:]]+' | head -n1 | tr -d '\r\n' > "$dir/argocd_client_secret_hash"
  fi

  _displayname() {
    case "$1" in
      admin) echo "Dev Administrator" ;; 
      dev) echo "Developer" ;;
      qa) echo "QA Engineer" ;; 
      pm) echo "Product Manager" ;; 
      *) echo "$1" ;;
    esac
  }
  _groups() {
    local u="$1" extra="" pair
    for pair in $extra_groups; do
      [ "${pair%%:*}" = "$u" ] && extra="${extra} ${pair#*:}"
    done
    case "$u" in 
    admin) echo "admins dev${extra}" ;; 
    *) echo "${u}${extra}" ;; 
    esac
  }

  printf 'users:\n' > "$dir/users_database.yml"
  local user hash grp
  for user in $users; do
    [ -s "$dir/${user}_password" ] || openssl rand -hex 18 | tr -d '\r\n' > "$dir/${user}_password"
    if [ ! -s "$dir/${user}_password_hash" ]; then
      hash=$("$ENGINE" run --rm --entrypoint authelia "$image" \
        crypto hash generate argon2 --password "$(cat "$dir/${user}_password")" \
        | grep -oE '\$argon2id\$[^[:space:]]+' | head -n1)
      [ -n "$hash" ] || die "secrets: не вдалося згенерувати argon2id-хеш для $user"
      printf '%s' "$hash" > "$dir/${user}_password_hash"
    fi
    {
      printf '  %s:\n    displayname: "%s"\n    password: "%s"\n    email: "%s@%s"\n    groups:\n' \
        "$user" "$(_displayname "$user")" "$(cat "$dir/${user}_password_hash")" "$user" "$domain"
      for grp in $(_groups "$user"); do printf '      - %s\n' "$grp"; done
    } >> "$dir/users_database.yml"
  done

  chmod 600 "$dir"/*

  apply_secret "$ns" authelia-secrets \
    --from-file=identity_validation.reset_password.jwt.hmac.key="$dir/reset_jwt" \
    --from-file=identity_providers.oidc.hmac.key="$dir/oidc_hmac" \
    --from-file=session.encryption.key="$dir/session_secret" \
    --from-file=storage.encryption.key="$dir/storage_key"
  apply_secret "$ns" authelia-users --from-file=users_database.yml="$dir/users_database.yml"
  apply_secret "$ns" authelia-oidc \
    --from-file=jwks.pem="$dir/jwks.pem" \
    --from-file=argocd_client_secret_hash="$dir/argocd_client_secret_hash"

  ok "secrets: Authelia синхронізовано (користувачі: $users, паролі у $dir/*_password)"
}

case "${1:-}" in
  sops-age)     shift; cmd_sops_age "$@" ;;
  sops-gcp-kms) shift; cmd_sops_gcp_kms "$@" ;;
  encrypt)      shift; cmd_encrypt "$@" ;;
  local-sync)   shift; cmd_local_authelia "$@"; cmd_local_kbot "$@" ;;
  local-kbot)   shift; cmd_local_kbot "$@" ;;
  *)
    echo "Використання: $0 {sops-age|sops-gcp-kms|encrypt|local-sync|local-kbot}" >&2
    exit 1
    ;;
esac
