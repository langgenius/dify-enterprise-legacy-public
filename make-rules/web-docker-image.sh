#!/usr/bin/env bash
# Build multi-architecture image for the frontend (git submodule under WEB_DIR).
# Default: docker buildx --push for PLATFORMS.
# WEB_DOCKER_OUTPUT=--load: single-platform --load (first platform in PLATFORMS) for local testing.
#
# Env alignment with server images (docs/makefile.md): ENTERPRISE_BUILD_PLATFORM overrides PLATFORMS when PLATFORMS unset.

set -o errexit
set -o nounset
set -o pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=env.sh
source "${_here}/env.sh"

WEB_DIR="${WEB_DIR:-${PROJECT_ROOT}/web}"
DOCKERFILE="${WEB_DIR}/Dockerfile"

REPO="${REPO:-langgenius}"
TAG="${TAG:-latest}"
PLATFORMS="${PLATFORMS:-${ENTERPRISE_BUILD_PLATFORM:-linux/amd64,linux/arm64}}"
WEB_DOCKER_OUTPUT="${WEB_DOCKER_OUTPUT:-}"
BUILDX_BUILDER="${BUILDX_BUILDER:-}"

if [[ ! -f "$DOCKERFILE" ]]; then
	echo "error: ${DOCKERFILE} not found. Run: git submodule update --init --recursive" >&2
	exit 1
fi

cd "$WEB_DIR"
COMMIT_SHA=$(git rev-parse --short=8 HEAD 2>/dev/null || echo "unknown")

BUILDER_ARGS=()
if [[ -n "$BUILDX_BUILDER" ]]; then
	BUILDER_ARGS=(--builder "$BUILDX_BUILDER")
fi

IMAGE="${REPO}/dify-enterprise-frontend:${TAG}"

if [[ "$WEB_DOCKER_OUTPUT" == "--load" ]]; then
	FIRST_PLATFORM="${PLATFORMS%%,*}"
	docker buildx build "${BUILDER_ARGS[@]}" \
		-f "$DOCKERFILE" \
		-t "$IMAGE" \
		--build-arg "COMMIT_SHA=${COMMIT_SHA}" \
		--platform "$FIRST_PLATFORM" \
		--load \
		"$WEB_DIR"
else
	docker buildx build "${BUILDER_ARGS[@]}" \
		-f "$DOCKERFILE" \
		-t "$IMAGE" \
		--build-arg "COMMIT_SHA=${COMMIT_SHA}" \
		--platform "$PLATFORMS" \
		--push \
		"$WEB_DIR"
fi
