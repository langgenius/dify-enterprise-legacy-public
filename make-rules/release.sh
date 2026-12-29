#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=env.sh
source "${_here}/env.sh"

source "${ENTERPRISE_ROOT}/hack/lib/init.sh"

enterprise::docker::release() {
	if [[ -n "${GITHUB_REF-}" ]] && [[ "${GITHUB_REF}" == refs/tags/* ]]; then
		TAG="${GITHUB_REF#refs/tags/}"
	else
		TAG=$(git describe --tags --exact-match 2>/dev/null || echo "")
	fi

	if [[ -z "${TAG}" ]]; then
		echo "Error: This is not a tagged commit. Cannot create a release."
		exit 1
	fi

	echo "Starting release process for tag: ${TAG}"

	echo "Building and pushing images to Docker Hub..."
	export ENTERPRISE_PUSH_AFTER_BUILD="${ENTERPRISE_PUSH_AFTER_BUILD:-true}"
	export ENTERPRISE_INTERNAL_IMAGE="${ENTERPRISE_INTERNAL_IMAGE:-false}"

	echo "ENTERPRISE_PUSH_AFTER_BUILD=${ENTERPRISE_PUSH_AFTER_BUILD}"
	echo "ENTERPRISE_INTERNAL_IMAGE=${ENTERPRISE_INTERNAL_IMAGE}"

	what=$1
	(cd "${PROJECT_ROOT}" && make docker-image WHAT="${what}")

	local tag_name_without_v="${TAG#v}"
	if [[ ! "${tag_name_without_v}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
		echo "Tag ${TAG} is a pre-release or has an invalid format. Skipping publish to mirror."
		return
	fi

	echo "Publishing release tag ${TAG} to mirror repository..."
	local mirror_repo="g-hsod9681-docker.pkg.coding.net/dify-artifact/dify"

	(cd "${PROJECT_ROOT}" && make docker-image WHAT="${what}" REPO="${mirror_repo}")

	echo "Successfully published all images for tag ${TAG}."
}

enterprise::docker::release "$1"
