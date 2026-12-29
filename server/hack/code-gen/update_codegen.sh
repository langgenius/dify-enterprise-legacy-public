#!/usr/bin/env bash

set -o errexit
set -o nounset
set -o pipefail

CURRENT_DIR=$(dirname "${BASH_SOURCE[0]}")
PROJECT_ROOT=$(realpath "${CURRENT_DIR}/../../")
PROJECT_PKG="github.com/langgenius/dify-enterprise"

cd "$CURRENT_DIR/.."

CODEGEN_PKG=$(go list -m -mod=readonly -f "{{.Dir}}" k8s.io/code-generator)
source "${CODEGEN_PKG}/kube_codegen.sh"
echo ">> Using ${CODEGEN_PKG}"

echo "Generating deepcopy and defaults"
kube::codegen::gen_helpers \
  --boilerplate "${PROJECT_ROOT}/hack/boilerplate/boilerplate.go.txt" \
  "${PROJECT_ROOT}/pkg/apis"

echo "Generating clients"

kube::codegen::gen_client \
  --boilerplate "${PROJECT_ROOT}/hack/boilerplate/boilerplate.go.txt" \
  --output-dir "${PROJECT_ROOT}/pkg/client" \
  --output-pkg "${PROJECT_PKG}/pkg/client" \
  --with-watch \
  "${PROJECT_ROOT}/pkg/apis"
