#!/bin/sh
# Build the kbot image locally and load it into the kind node, so dev can run
# before CI publishes images. Tag comes from deploy/envs/dev/kbot-values.yaml.
set -eu

ROOT=$(cd "$(dirname "$0")/.." && pwd)
cd "$ROOT"

VALUES=deploy/envs/dev/kbot-values.yaml
REPO=$(sed -n 's/^ *repository: *//p' "$VALUES" | head -n1)
TAG=$(sed -n 's/^ *tag: *//p' "$VALUES" | head -n1)
IMAGE="$REPO:$TAG"

docker build --platform linux/amd64 -t "$IMAGE" .
kind load docker-image "$IMAGE" --name kbot
echo "dev-image: $IMAGE loaded into kind"
