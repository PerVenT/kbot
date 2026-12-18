  #!/usr/bin/env bash
  # Версія збірки (semver з префіксом v):
  #   HEAD точно на тезі vX.Y.Z  → vX.Y.Z (реліз)
  #   інакше                     → vX.Y.(Z+1)-<час коміту UTC YYYYMMDDHHMM>.<короткий хеш>
  #   тегів немає                → v0.0.1-<час>.<хеш>
  # Час коміту (а не збірки): повторний прогін CI на тому ж коміті дає ту саму версію.
  set -euo pipefail

  if tag=$(git describe --tags --exact-match --match 'v[0-9]*' 2>/dev/null); then
    printf '%s\n' "$tag"; exit 0
  fi

  last=$(git describe --tags --abbrev=0 --match 'v[0-9]*' 2>/dev/null || echo v0.0.0)
  IFS=. read -r major minor patch <<<"${last#v}"
  patch=${patch%%-*}   # на випадок тегу-пререлізу
  ts=$(TZ=UTC git show -s --format=%cd --date=format-local:%Y%m%d%H%M HEAD)
  sha=$(git rev-parse --short=7 HEAD)
  printf 'v%s.%s.%s-%s.%s\n' "$major" "$minor" "$((patch + 1))" "$ts" "$sha"