#!/usr/bin/env bash
# PKI для local env: intermediate CA для cert-manager (Secret cert-manager/kube-ca).
# Root у Kubernetes не потрапляє ніколи. Усі ключі — ECDSA P-384.
#
#   pki.sh ensure       — перевірити state/pki; за потреби випустити локальний dev-root + intermediate
#   pki.sh rotate       — видалити intermediate (лише SOURCE=local), root лишається
#   pki.sh secret-yaml  — Secret cert-manager/kube-ca у stdout (для kubectl apply -f -)
#   pki.sh trust        — довіра до root.pem у Windows (CurrentUser\Root) і WSL
#
# Файли (PKI_DIR, дефолт ./state/pki): root.pem, root.key (лише local), ca.pem, ca.key, SOURCE (local|ansible).
# Якщо файли поклав ansible (SOURCE=ansible) — скрипт їх ніколи не змінює.
set -euo pipefail
umask 077

ROOT=$(cd "$(dirname "$0")/../../.." && pwd)
PKI_DIR="${PKI_DIR:-$ROOT/state/pki}"
# shellcheck source=infra-vars.sh
source "$(dirname "$0")/infra-vars.sh"

CURVE=secp384r1
ROOT_DAYS="${PKI_ROOT_DAYS:-3650}"
CA_DAYS="${PKI_CA_DAYS:-90}"
RENEW_BEFORE_DAYS=7
# Обмеження intermediate (політика скрипта): домен середовища і мережі кластера — з infra (variables.tf:
# dns.base_domain, cluster.*_subnet, network.lb_pool_*), плюс внутрішній домен Kubernetes.
# Розширення (рідко): PKI_EXTRA_DNS / PKI_EXTRA_IP — список через пробіл (IP у CIDR).
NC_CLUSTER_DOMAIN="cluster.local"
NC_EXCLUDED="excluded;IP:::/::"  # IPv6 ::/0 у форматі адреса/маска

log() { echo "pki: $*" >&2; }
die() { echo "pki: ПОМИЛКА: $*" >&2; exit 1; }

# /17 → 255.255.128.0 (OpenSSL nameConstraints хоче адреса/маска)
cidr_mask() {
  local p="$1" m="" b i
  for i in 1 2 3 4; do
    b=$(( p >= 8 ? 8 : (p > 0 ? p : 0) ))
    m+="$(( 256 - 2 ** (8 - b) ))"
    [ "$i" -lt 4 ] && m+="."
    p=$(( p - b ))
  done
  printf '%s' "$m"
}

# База: домен середовища, внутрішній домен кластера і всі мережі кластера; PKI_EXTRA_* — понад базу
name_constraints() {
  local dns=() ips=() nc="" x v
  # кожен виклик окремо: помилка infra_var має зупиняти скрипт, а не губитися в рядку
  v="$(infra_var dns base_domain)" || exit 1;           dns+=($v)
  dns+=("$NC_CLUSTER_DOMAIN")
  # shellcheck disable=SC2206
  dns+=(${PKI_EXTRA_DNS:-})
  for x in "cluster pod_subnet" "cluster service_subnet" "network lb_pool_svc" "network lb_pool_app"; do
    # shellcheck disable=SC2086
    v="$(infra_var $x)" || exit 1; ips+=($v)
  done
  # shellcheck disable=SC2206
  ips+=(${PKI_EXTRA_IP:-})
  for x in "${dns[@]}"; do nc+="permitted;DNS:${x},"; done
  for x in "${ips[@]}"; do nc+="permitted;IP:${x%/*}/$(cidr_mask "${x#*/}"),"; done
  printf '%s%s' "$nc" "$NC_EXCLUDED"
}

source_of() { [ -s "$PKI_DIR/SOURCE" ] && tr -d '[:space:]' < "$PKI_DIR/SOURCE" || true; }

# Ланцюжок валідний, ключ відповідає сертифікату і не спливає найближчим часом
intermediate_ok() {
  [ -s "$PKI_DIR/root.pem" ] && [ -s "$PKI_DIR/ca.pem" ] && [ -s "$PKI_DIR/ca.key" ] || return 1
  openssl verify -x509_strict -CAfile "$PKI_DIR/root.pem" "$PKI_DIR/ca.pem" >/dev/null 2>&1 || return 1
  openssl x509 -in "$PKI_DIR/ca.pem" -noout -checkend $((RENEW_BEFORE_DAYS * 86400)) >/dev/null || return 1
  [ "$(openssl x509 -in "$PKI_DIR/ca.pem" -noout -pubkey)" = "$(openssl pkey -in "$PKI_DIR/ca.key" -pubout)" ]
}

new_key() { openssl ecparam -name "$CURVE" -genkey -noout 2>/dev/null | openssl pkey -out "$1"; }

issue_root() {
  log "створюю локальний dev-root (P-384, ${ROOT_DAYS} днів)"
  new_key "$PKI_DIR/root.key"
  openssl req -x509 -new -key "$PKI_DIR/root.key" -sha384 -days "$ROOT_DAYS" \
    -subj "/O=kbot local/CN=kbot local dev root ($(hostname))" \
    -addext "basicConstraints=critical,CA:TRUE" \
    -addext "keyUsage=critical,keyCertSign,cRLSign" \
    -addext "subjectKeyIdentifier=hash" \
    -out "$PKI_DIR/root.pem"
}

issue_intermediate() {
  log "випускаю intermediate kube-ca (P-384, ${CA_DAYS} днів)"
  local tmp nc; tmp=$(mktemp -d)
  # shellcheck disable=SC2064
  trap "rm -rf '$tmp'" RETURN
  nc="$(name_constraints)"
  new_key "$tmp/ca.key"
  openssl req -new -key "$tmp/ca.key" -sha384 -subj "/O=kbot local/CN=kbot local kube CA" -out "$tmp/ca.csr"
  cat > "$tmp/ext" <<EOF
basicConstraints=critical,CA:TRUE,pathlen:0
keyUsage=critical,keyCertSign,cRLSign
extendedKeyUsage=serverAuth,clientAuth
subjectKeyIdentifier=hash
authorityKeyIdentifier=keyid
nameConstraints=critical,${nc}
EOF
  openssl x509 -req -in "$tmp/ca.csr" -CA "$PKI_DIR/root.pem" -CAkey "$PKI_DIR/root.key" \
    -set_serial "0x$(openssl rand -hex 16)" -sha384 -days "$CA_DAYS" -extfile "$tmp/ext" \
    -out "$tmp/ca.pem" 2>/dev/null
  mv "$tmp/ca.key" "$PKI_DIR/ca.key"
  mv "$tmp/ca.pem" "$PKI_DIR/ca.pem"
}

cmd_ensure() {
  mkdir -p "$PKI_DIR"; chmod 700 "$PKI_DIR"
  local src; src=$(source_of)

  case "$src" in
    ansible)
      intermediate_ok || die "файли в $PKI_DIR від ansible (SOURCE=ansible) невалідні або спливають за ${RENEW_BEFORE_DAYS} днів — перевипусти intermediate через ansible"
      log "використовую intermediate від ansible"
      return 0 ;;
    local) ;;
    "")
      if [ -e "$PKI_DIR/root.pem" ] || [ -e "$PKI_DIR/ca.pem" ] || [ -e "$PKI_DIR/ca.key" ]; then
        die "у $PKI_DIR є файли без SOURCE — не знаю, чиї вони; додай SOURCE (local|ansible) або прибери файли"
      fi ;;
    *) die "невідомий SOURCE='$src' у $PKI_DIR (очікую local|ansible)" ;;
  esac

  if [ -s "$PKI_DIR/root.pem" ] && [ ! -s "$PKI_DIR/root.key" ]; then
    die "є $PKI_DIR/root.pem, але немає root.key — не перевипускаю root мовчки (злетить довіра у Windows). Поверни root.key або прибери root.pem свідомо"
  fi
  if [ ! -s "$PKI_DIR/root.pem" ]; then
    rm -f "$PKI_DIR/ca.pem" "$PKI_DIR/ca.key"
    issue_root
  fi
  intermediate_ok || issue_intermediate
  echo local > "$PKI_DIR/SOURCE"
  chmod 600 "$PKI_DIR"/*
  intermediate_ok || die "щойно випущений intermediate не пройшов перевірку"
  log "готово: $PKI_DIR"
}

cmd_rotate() {
  if [ "$(source_of)" = local ]; then
    rm -f "$PKI_DIR/ca.pem" "$PKI_DIR/ca.key"
    log "intermediate видалено (root лишається) — новий буде випущено наступним ensure"
  else
    log "SOURCE не local — intermediate не чіпаю"
  fi
}

cmd_secret_yaml() {
  intermediate_ok || die "немає валідного intermediate у $PKI_DIR — запусти: make pki"
  local b64="base64 -w0"
  cat <<EOF
apiVersion: v1
kind: Secret
metadata:
  name: kube-ca
  namespace: cert-manager
type: kubernetes.io/tls
data:
  tls.crt: $($b64 < "$PKI_DIR/ca.pem")
  tls.key: $($b64 < "$PKI_DIR/ca.key")
  ca.crt: $($b64 < "$PKI_DIR/root.pem")
EOF
}

cmd_trust() {
  [ -s "$PKI_DIR/root.pem" ] || die "немає $PKI_DIR/root.pem — запусти: make pki"
  local name; name="$(infra_var cluster name)-root.crt" || exit 1
  if command -v certutil.exe >/dev/null 2>&1; then
    log "Windows: імпорт у CurrentUser\\Root (може зʼявитися вікно підтвердження)"
    cp "$PKI_DIR/root.pem" "/mnt/c/Windows/Temp/$name" 2>/dev/null \
      && certutil.exe -user -addstore Root "C:\\Windows\\Temp\\$name" \
      || certutil.exe -user -addstore Root "$(wslpath -w "$PKI_DIR/root.pem")"
  else
    log "certutil.exe не знайдено — пропускаю Windows"
  fi
  log "WSL: /usr/local/share/ca-certificates/$name (sudo)"
  sudo install -m 644 "$PKI_DIR/root.pem" "/usr/local/share/ca-certificates/$name"
  sudo update-ca-certificates
}

case "${1:-}" in
  ensure) cmd_ensure ;;
  rotate) cmd_rotate ;;
  secret-yaml) cmd_secret_yaml ;;
  trust) cmd_trust ;;
  *) echo "Використання: $0 ensure|rotate|secret-yaml|trust" >&2; exit 2 ;;
esac
