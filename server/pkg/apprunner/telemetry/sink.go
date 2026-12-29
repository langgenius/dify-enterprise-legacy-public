package telemetry

import (
	"context"
	"errors"
)

var errDropped = errors.New("telemetry event dropped")

func isDropped(err error) bool {
	return errors.Is(err, errDropped)
}

type sink interface {
	EmitWorkflowRunEvent(context.Context, WorkflowRunEvent) error
	EmitNodeExecutionEvent(context.Context, NodeExecutionEvent) error
	EmitMessageRunEvent(context.Context, MessageRunEvent) error
}

type OTelSink struct {
	LogsStdoutEnabled bool
}
