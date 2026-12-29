#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

[[ $(type -t enterprise::kubebuilder::loaded) == function ]] && return 0

ENTERPRISE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
source "${ENTERPRISE_ROOT}/hack/lib/init.sh"

enterprise::kubebuilder::loaded() {
    return 0
}

enterprise::kubebuilder::setup_env() {
    go install sigs.k8s.io/controller-tools/cmd/controller-gen@latest
}

enterprise::kubebuilder::manifests() {
    name=${package##*/}
    controller-gen rbac:roleName=manager-role crd webhook paths="${package}/..." output:crd:artifacts:config=${ENTERPRISE_ROOT}/hack/deploys/${name}
    controller-gen rbac:roleName=manager-role crd webhook paths="${ENTERPRISE_ROOT}/pkg/plugincrd/..." output:crd:artifacts:config=${ENTERPRISE_ROOT}/hack/deploys/${name} output:rbac:artifacts:config=${ENTERPRISE_ROOT}/hack/deploys/${name}
}

enterprise::kubebuilder::generate() {
    local package=${1}
    enterprise::kubebuilder::setup_env 
    enterprise::kubebuilder::manifests ${package}
    name=${package##*/}
    controller-gen object:headerFile="${ENTERPRISE_ROOT}/pkg/apis/${name}/boilerplate.go.txt" paths="${package}/..."
    go fmt ./...
#    go vet ./...
}
