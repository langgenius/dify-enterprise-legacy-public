#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

[[ $(type -t enterprise::protoc::loaded) == function ]] && return 0

ENTERPRISE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)"
echo "ENTERPRISE_ROOT: ${ENTERPRISE_ROOT}"
source "hack/lib/init.sh"

PROTOC_VERSION=28.3
PROTOC_INSTALL_DIR="${HOME}/.local"

enterprise::protoc::install() {
  local install_dir="${2:-${PROTOC_INSTALL_DIR}}"

  local os
  local arch
  case "$(uname -s)" in
    Linux) os="linux" ;;
    Darwin) os="osx" ;;
    *) echo "Unsupported OS: $(uname -s)"; return 1 ;;
  esac
  case "$(uname -m)" in
    x86_64|amd64) arch="x86_64" ;;
    arm64|aarch64) arch="aarch_64" ;;
    *) echo "Unsupported arch: $(uname -m)"; return 1 ;;
  esac

  local pb_rel="https://github.com/protocolbuffers/protobuf/releases"
  local zip="protoc-${PROTOC_VERSION}-${os}-${arch}.zip"
  mkdir -p "${install_dir}"
  curl -LO "${pb_rel}/download/v${PROTOC_VERSION}/${zip}"
  unzip -o "${zip}" -d "${install_dir}"
  rm -f "${zip}"
  echo "已安装到 ${install_dir}，请确保 PATH 包含 ${install_dir}/bin"
}

enterprise::protoc::loaded() {
  return 0
}

enterprise::protoc::generate_proto() {
    enterprise::golang::setup_env
    go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
    go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
    go install github.com/go-kratos/protoc-gen-typescript-http@latest
    go install github.com/google/gnostic/cmd/protoc-gen-openapi@latest
    go install github.com/go-kratos/kratos/cmd/protoc-gen-go-http/v3@latest
    go install github.com/envoyproxy/protoc-gen-validate@latest
    enterprise::protoc::check_protoc

    local package=${1}
    local server_root=$(pwd)
    enterprise::protoc::protoc "${server_root}" "${package}"
}

enterprise::protoc::check_protoc() {
  if [[ -z "$(which protoc)" || "$(protoc --version)" != "libprotoc ${PROTOC_VERSION}"* ]]; then
    echo "Generating protobuf requires protoc ${PROTOC_VERSION}."
    echo "platform-appropriate Protobuf package for your OS from"
    echo "https://github.com/protocolbuffers/protobuf/releases"
    read -r -p "是否自动安装 protoc ${PROTOC_VERSION}? [y/N]: " answer
    if [[ "${answer}" =~ ^[Yy]$ ]]; then
      enterprise::protoc::install
      return 0
    fi
    return 1
  fi
}

enterprise::protoc::protoc() {
    local server_root=${1}
    local package=${2}
    local web_server_dir="${server_root}/../web/server"
    gogopath=$(dirname "$(enterprise::util::find-binary "protoc-gen-go")")

    (
	cd "${package}"
	
	set -ex
	API_PROTO_FILES=$(find . -name '*.proto' | sed 's|^\./||')

	local ts_tmp
	ts_tmp="$(mktemp -d)"
	trap "rm -rf '${ts_tmp}'" EXIT

	PATH="${gogopath}:${PATH}" protoc \
	    --proto_path="$(pwd -P)" \
	    --proto_path="${server_root}/third_party" \
        --proto_path="${server_root}/pkg/apis/" \
	    --go_out=paths=source_relative:./ \
 	    --go-http_out=paths=source_relative:./ \
 	    --go-grpc_out=paths=source_relative:./ \
	    --openapi_out=fq_schema_naming=true,default_response=false,enum_type=string:. \
	    --typescript-http_out="${ts_tmp}" \
            --validate_out=paths=source_relative,lang=go:./ \
	    ${API_PROTO_FILES}

	if [[ "${package##*/}" == "adminapi" ]]; then
	    go -C "${server_root}" run ./tool/adminapi-openapi "${package}/openapi.yaml"
	fi

	# protoc-gen-typescript-http outputs under the full proto package path
	# (e.g. dify/enterprise/api/enterprise/index.ts).  Strip the
	# dify/enterprise/ prefix so the files land in web/server/ directly.
	if [[ -d "${ts_tmp}/dify/enterprise" ]]; then
	    mkdir -p "${web_server_dir}"
	    cp -R "${ts_tmp}/dify/enterprise/"* "${web_server_dir}/"
	fi
    )
}
