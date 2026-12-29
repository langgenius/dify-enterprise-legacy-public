package credentialsync

import "github.com/go-kratos/kratos/v3/errors"

var (
	ErrInvalidTaskType = errors.BadRequest("invalid_task_type", "invalid task type")
)
