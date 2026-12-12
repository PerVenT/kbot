#!/usr/bin/env bash
# Перевірки хоста перед створенням kind/k3d-кластера.
# inotify: усі вузли-контейнери працюють від root і ділять один ліміт max_user_instances.
# Дефолт 128 закінчується вже на ~6 вузлах → containerd не стартує CRI ("too many open files").
set -euo pipefail

MIN_INSTANCES="${MIN_INOTIFY_INSTANCES:-512}"
FILE="${INOTIFY_INSTANCES_FILE:-/proc/sys/fs/inotify/max_user_instances}"
cur=$(cat "$FILE")

if [ "$cur" -lt "$MIN_INSTANCES" ]; then
  cat >&2 <<MSG
preflight: fs.inotify.max_user_instances = $cur (< $MIN_INSTANCES) — вузли kind/k3d не стартують.
Підняти постійно:
  printf 'fs.inotify.max_user_instances = 8192\nfs.inotify.max_user_watches   = 524288\n' | sudo tee /etc/sysctl.d/99-k8s-inotify.conf
  sudo sysctl --system
MSG
  exit 1
fi
