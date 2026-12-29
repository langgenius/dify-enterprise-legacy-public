#!/usr/bin/env bash

# prepare env for k8s controller tests
ENVTEST_K8S_VERSION=1.33.x

go install sigs.k8s.io/controller-runtime/tools/setup-envtest@latest

setup-envtest use "${ENVTEST_K8S_VERSION}" --bin-dir ./bin -p path
