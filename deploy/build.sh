#!/usr/bin/env bash
set -euo pipefail

# Build and push the Cadence image.
#
# Usage:
#   bash deploy/build.sh [tag]
# Examples:
#   bash deploy/build.sh v1.0.0
#   bash deploy/build.sh            # dev-<short commit>
#
# Optional environment:
#   IMAGE_NAME=zhangz1o/cadence bash deploy/build.sh tag
#   BUILD_PROXY=http://127.0.0.1:7890 bash deploy/build.sh tag
#   SKIP_PULL=1 bash deploy/build.sh tag

cd "$(cd "$(dirname "$0")" && pwd)/.."

IMAGE_NAME="${IMAGE_NAME:-zhangz1o/cadence}"
PROXY="${BUILD_PROXY:-}"
TAG="${1:-dev-$(git rev-parse --short HEAD)}"
GOPROXY_VALUE="${GOPROXY:-https://goproxy.cn,https://proxy.golang.org,direct}"
NPM_REGISTRY_VALUE="${NPM_CONFIG_REGISTRY:-https://registry.npmmirror.com}"

FULL_IMAGE="${IMAGE_NAME}:${TAG}"
LATEST_IMAGE="${IMAGE_NAME}:latest"

echo "============================================"
echo " Image:     ${FULL_IMAGE}"
echo " Latest:    ${LATEST_IMAGE}"
echo " Proxy:     ${PROXY:-<none>}"
echo " GOPROXY:   ${GOPROXY_VALUE}"
echo " npm reg:   ${NPM_REGISTRY_VALUE}"
echo "============================================"

if [ "${SKIP_PULL:-}" != "1" ]; then
  echo ">>> git pull ..."
  git pull
fi

BUILD_ARGS=(
  --build-arg "GOPROXY=${GOPROXY_VALUE}"
  --build-arg "NPM_CONFIG_REGISTRY=${NPM_REGISTRY_VALUE}"
)
if [ -n "${PROXY}" ]; then
  BUILD_ARGS+=(--build-arg "HTTP_PROXY=${PROXY}" --build-arg "HTTPS_PROXY=${PROXY}")
fi

echo ">>> docker build ..."
docker build "${BUILD_ARGS[@]}" \
  -t "${FULL_IMAGE}" \
  -t "${LATEST_IMAGE}" \
  -f Dockerfile \
  .

echo ">>> docker push ${FULL_IMAGE}"
docker push "${FULL_IMAGE}"

echo ">>> docker push ${LATEST_IMAGE}"
docker push "${LATEST_IMAGE}"

echo "============================================"
echo " Pushed:"
echo "   ${FULL_IMAGE}"
echo "   ${LATEST_IMAGE}"
echo "============================================"
