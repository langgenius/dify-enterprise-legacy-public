package workspace

import "github.com/google/wire"

var ProviderSet = wire.NewSet(
	NewWorkspaceRepo,
	NewWorkspacePermissionRepo,
	NewWorkspaceCommonUsecase,
)
