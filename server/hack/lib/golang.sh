#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

ENTERPRISE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"

enterprise::golang::build_binaries() {
    echo "build in $@"

    pushd cmd/$@/
    go build -o ${ENTERPRISE_ROOT}/bin/$@ .
    popd
    return 0
}

enterprise::golang::setup_env() {
    echo "TODO Prepare golang env"
}

enterprise::golang::run_project() {
    echo "run in $@"
    pushd cmd/$@/
    kratos_project=("enterprise" "audit" "plugin-manager")
    if enterprise::util::is_in_list $@ "${kratos_project[@]}"; then
	go run . -conf ${ENTERPRISE_ROOT}/hack/configs/$@/config.yaml
    elif [[ $@ == "gateway" ]]; then
	go run . run --config ${ENTERPRISE_ROOT}/hack/configs/$@/Caddyfile
    else
	go run .
    fi
}
