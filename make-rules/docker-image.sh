#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=env.sh
source "${_here}/env.sh"

source "${ENTERPRISE_ROOT}/hack/lib/init.sh"

GIT_SHA=$(git describe --tags --exact-match --abbrev=8 HEAD 2>/dev/null || git rev-parse --short=8 HEAD)

enterprise::docker::build_images() {
	echo "build $1 docker image"

	ENTERPIRSE_INTERNAL_IMAGE="${ENTERPIRSE_INTERNAL_IMAGE:-false}"
	ENTERPRISE_PUSH_AFTER_BUILD="${ENTERPRISE_PUSH_AFTER_BUILD:-false}"
	ENTERPRISE_BUILD_PLATFORM="${ENTERPRISE_BUILD_PLATFORM:-linux/amd64,linux/arm64}"
	ENTERPRISE_BUILD_ARCH_SUFFIX="${ENTERPRISE_BUILD_ARCH_SUFFIX:-}"
	image_name=$1
	if [[ "$ENTERPIRSE_INTERNAL_IMAGE" == "true" ]]; then
		image_name=$1-internal
	fi

	local repo_addr="${2:-langgenius}"

	local image_full_path="${repo_addr}/enterprise_$image_name:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	local -a build_args=()

	if [[ "$image_name" == "enterprise" ]]; then
		image_full_path="${repo_addr}/dify-enterprise:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	fi

	if [[ "$image_name" == "audit" ]]; then
		image_full_path="${repo_addr}/dify-audit:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	fi

	if [[ "$image_name" == "plugin-manager" ]]; then
		image_full_path="${repo_addr}/dify-plugin-manager:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	fi

	if [[ "$image_name" == "collector" ]]; then
		image_full_path="${repo_addr}/dify-enterprise-collector:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	fi

	if [[ "$image_name" == "sandbox-gateway" ]]; then
		image_full_path="${repo_addr}/dify-sandbox-gateway:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	fi

	if [[ "$image_name" == "benchmark" ]]; then
		image_full_path="${repo_addr}/dify-benchmark:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
	fi

	if [[ "$image_name" == "app-runner" ]]; then
		image_full_path="${repo_addr}/dify-app-runner:${GIT_SHA}${ENTERPRISE_BUILD_ARCH_SUFFIX}"
		build_args+=(--build-arg "APP_RUNNER_VERSION=${GIT_SHA}")
	fi

	if [[ "$ENTERPRISE_PUSH_AFTER_BUILD" == "true" ]]; then
		echo "push to docker hub"
		docker build "${build_args[@]}" -f "${ENTERPRISE_ROOT}/hack/dockerfiles/$1/Dockerfile" -t "${image_full_path}" .
		docker push "${image_full_path}"
	else
		docker build "${build_args[@]}" -f "${ENTERPRISE_ROOT}/hack/dockerfiles/$1/Dockerfile" -t "${image_full_path}" .
	fi
}

enterprise::docker::build_images "$@"
