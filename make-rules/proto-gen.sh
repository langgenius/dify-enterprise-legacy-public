#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=env.sh
source "${_here}/env.sh"

source "${ENTERPRISE_ROOT}/hack/lib/protoc.sh"
source "${ENTERPRISE_ROOT}/hack/lib/kubebuilder.sh"

crd_projects=("plugincrd")
if enterprise::util::is_in_list $@ "${crd_projects[@]}"; then
	enterprise::kubebuilder::generate "${ENTERPRISE_ROOT}/pkg/apis/${WHAT}"
else
	if command -v clang-format &>/dev/null; then
		find "${ENTERPRISE_ROOT}/pkg/apis/${WHAT}" -name "*.proto" -exec clang-format -i --style=google {} \;
	fi
	enterprise::protoc::generate_proto "${ENTERPRISE_ROOT}/pkg/apis/${WHAT}"
fi
