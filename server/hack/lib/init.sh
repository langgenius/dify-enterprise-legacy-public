#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

[[ $(type -t enterprise::init::loaded) == function ]] && return 0

unset CDPATH

ENTERPRISE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
_ENTERPRISE_OUTPUT_SUBPATH="${KUBE_OUTPUT_SUBPATH:-_output/local}"

export ENTERPRISE_OUTPUT="${ENTERPRISE_ROOT}/${_ENTERPRISE_OUTPUT_SUBPATH}"
export ENTERPRISE_OUTPUT_BIN="${ENTERPRISE_OUTPUT}/bin"


source "${ENTERPRISE_ROOT}/hack/lib/golang.sh"
source "${ENTERPRISE_ROOT}/hack/lib/util.sh"
source "${ENTERPRISE_ROOT}/hack/lib/logging.sh"

enterprise::init::loaded() {
    return 0
}
