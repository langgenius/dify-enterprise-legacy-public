package biz

import (
	"log/slog"

	"context"

	"github.com/go-kratos/kratos/v3/errors"
)

var (
	ErrHealthCheckFalse = errors.InternalServer("", "health check failed")
)

type HealthCheck struct {
	Healthy bool
}

type TelemetryRepo interface {
	Healthz(context.Context) (HealthCheck, error)
}

type TelemetryUsecase struct {
	repo   TelemetryRepo
	logger *slog.Logger
}

func NewTelemetryUsecase(repo TelemetryRepo, logger *slog.Logger) *TelemetryUsecase {
	return &TelemetryUsecase{
		repo:   repo,
		logger: logger,
	}
}

func (uc *TelemetryUsecase) Healthz(ctx context.Context) (HealthCheck, error) {
	uc.logger.Info("Health check")
	return uc.repo.Healthz(ctx)
}
