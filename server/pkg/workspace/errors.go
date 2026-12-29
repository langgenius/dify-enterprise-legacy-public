package workspace

import "github.com/go-kratos/kratos/v3/errors"

var (
	ErrorInvalidID                   = errors.BadRequest("INVALID_UUID", "invalid uuid")
	ErrorWorkspacePermissionNotFound = errors.NotFound("WORKSPACE_PERMISSION_NOT_FOUND", "workspace permission not found")
)
