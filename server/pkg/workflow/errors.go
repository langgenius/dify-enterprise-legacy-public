package workflow

import "errors"

var (
	ErrNotImplemented = errors.New("not implemented")
	ErrInvalidID      = errors.New("invalid id")

	ErrWorkflowNotFound            = errors.New("workflow: not found")
	ErrWorkflowVersionNotPublished = errors.New("workflow: version not published")
)
