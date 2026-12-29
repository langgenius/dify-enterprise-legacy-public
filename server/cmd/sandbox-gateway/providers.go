package main

import (
	"k8s.io/client-go/rest"

	"github.com/langgenius/dify-enterprise/pkg/util/k8senv"
)

// provideRestConfig builds the Kubernetes REST config. sandbox-gateway is a
// k8s-native service, so it always resolves in-cluster config (falling back to
// the local kubeconfig for development).
func provideRestConfig() (*rest.Config, error) {
	return k8senv.K8sConfig()
}
