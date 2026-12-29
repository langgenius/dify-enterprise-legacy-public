package biz

import (
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/credentialsync"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

// NewWorkspaceSyncWorker creates a new WorkspaceSyncWorker
func NewWorkspaceCredentialSyncWorker(
	redis *redisutil.DifyRedis,
	credentialTenantJoinUsecase *CredentialTenantJoinUsecase,
	allWorkspacePluginUsecase *AllWorkspacePluginUsecase,
	workspaceUsecase *workspace.WorkspaceCommonUsecase,
	logger *slog.Logger,
) *credentialsync.WorkspaceSyncWorker {
	return credentialsync.NewWorkspaceSyncWorker(redis, credentialTenantJoinUsecase, allWorkspacePluginUsecase, workspaceUsecase, logger)
}
