package service

import (
	"context"

	"github.com/google/wire"
	sandboxv1beta1 "sigs.k8s.io/agent-sandbox/extensions/api/v1beta1"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
)

// ProviderSet is service providers.
var ProviderSet = wire.NewSet(NewSandboxService, NewSandboxHealthService)

// sandboxLifecycle is the subset of SandboxUsecase the sandbox service needs.
type sandboxLifecycle interface {
	CreateSandbox(ctx context.Context, tenantID, template string, spec *sandboxv1beta1.SandboxClaimSpec) (*biz.SandboxInfo, error)
	DeleteSandbox(ctx context.Context, sandboxID string) error
	GetSandbox(ctx context.Context, sandboxID string) (*biz.SandboxInfo, error)
	ListSandboxes(ctx context.Context, opts biz.ListSandboxesOptions) ([]*biz.SandboxInfo, error)
}
