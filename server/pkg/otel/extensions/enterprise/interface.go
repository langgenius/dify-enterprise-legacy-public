package enterprise

import (
	"context"

	"go.opentelemetry.io/collector/component"
)

type EnterpriseExtension interface {
	Start(ctx context.Context, host component.Host) error
	Shutdown(ctx context.Context) error
	ReportDataTransferred(dataTransferred int64) error
	ReportError(path string, statusCode int, body string) error
	ReportQueueSize(size int) error
}
