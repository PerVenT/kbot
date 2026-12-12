#!/usr/bin/env bash
# Читач значень рівня infra з SSoT: infra/terraform/envs/<env>/variables.tf (default object-змінних).
#   source infra/local/scripts/infra-vars.sh
#   infra_var cluster name        → kbot-local
#   infra_var api extra_sans      → по одному значенню на рядок
# Файл: INFRA_VARS, або infra/terraform/envs/${ENV:-local}/variables.tf.
# Відсутній файл / ключ / порожній рядок → повідомлення і код 1 (а не рядок "null"). Порожній список [] → нічого, код 0.

INFRA_VARS_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"

infra_var() {
  local group="$1" key="$2"
  local file="${INFRA_VARS:-$INFRA_VARS_ROOT/infra/terraform/envs/${ENV:-local}/variables.tf}"
  local val

  [ -r "$file" ] || { echo "infra-vars: немає файлу $file" >&2; return 1; }
  local path=".variable.${group}.default.${key}"
  # список → елементи по рядку (.[] для скаляра нічого не дає); інакше — скаляр
  val="$(yq -p hcl -oy "${path} | .[]" "$file" 2>/dev/null)" || val=""
  [ -n "$val" ] || val="$(yq -p hcl -oy "${path}" "$file" 2>/dev/null)" || val=""
  # порожній список — валідне значення (нічого не друкуємо)
  [ "$val" = "[]" ] && return 0
  if [ -z "$val" ] || [ "$val" = "null" ]; then
    echo "infra-vars: ${group}.${key} не задано в $file" >&2
    return 1
  fi
  printf '%s\n' "$val"
}
