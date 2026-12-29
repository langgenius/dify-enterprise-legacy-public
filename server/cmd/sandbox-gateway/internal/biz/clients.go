package biz

import (
	"k8s.io/client-go/rest"

	extclientset "sigs.k8s.io/agent-sandbox/clients/k8s/extensions/clientset/versioned"
)

// NewExtClientSet builds the agent-sandbox extensions clientset used to read
// SandboxClaims (via the informer) for provisioning and status queries.
func NewExtClientSet(restConfig *rest.Config) (extclientset.Interface, error) {
	return extclientset.NewForConfig(restConfig)
}
