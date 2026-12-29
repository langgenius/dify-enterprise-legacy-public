#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

_here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
# shellcheck source=env.sh
source "${_here}/env.sh"

source "${ENTERPRISE_ROOT}/hack/lib/init.sh"

echo "$@"
enterprise::golang::build_binaries "$@"
