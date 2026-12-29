package data

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/biz"
)

type telemetryRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewTelemetryRepo(data *Data, logger *slog.Logger) biz.TelemetryRepo {
	return &telemetryRepo{
		data:   data,
		logger: logger,
	}
}

func (t *telemetryRepo) Healthz(ctx context.Context) (biz.HealthCheck, error) {
	return biz.HealthCheck{
		Healthy: true,
	}, nil
}
