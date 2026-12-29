package resourcegroup

import "github.com/go-kratos/kratos/v3/errors"

var (
	ErrInvalidID     = errors.BadRequest("INVALID_UUID", "invalid id")
	ErrGroupNotFound = errors.NotFound("RESOURCE_GROUP_NOT_FOUND", "resource group not found")
	ErrDuplicateName = errors.Conflict("RESOURCE_GROUP_DUPLICATE_NAME", "resource group name already exists")
)
