#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=env.sh
source "${_here}/env.sh"

DOCKERFILES_PATH=${ENTERPRISE_ROOT}/hack/dockerfiles/plugin-build-base

MIRROR_REPO=${1:-"docker.io/langgenius"}
name=$2

filename=${DOCKERFILES_PATH}/${name}

transform_filename() {
	local filename="$1"
	local temp_string
	local result

	if [[ -z "$filename" ]]; then
		echo "错误：需要提供文件名作为参数。" >&2
		return 1
	fi

	temp_string="${filename#Dockerfile-}"

	if [[ "$temp_string" == "$filename" ]]; then
		echo "错误：输入文件名 '$filename' 不符合 'Dockerfile-*-*' 格式。" >&2
		return 1
	fi

	result="${temp_string/-/:}"

	if [[ "$result" != *:* ]]; then
		echo "错误：无法在 '$temp_string' 中找到用于替换的 '-'。" >&2
		return 1
	fi

	echo "$result"
	return 0
}

tn=$(transform_filename "$name")

docker buildx build --platform linux/amd64,linux/arm64 -f "${filename}" -t "${MIRROR_REPO}/plugin-build-base-${tn}-secure" --push .
