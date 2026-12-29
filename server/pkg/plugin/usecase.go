package plugin

import (
	"context"
	"log/slog"
)

type CommonPluginUsecase interface {
	UninstallAllPluginsForTenant(ctx context.Context, tenantID string) error
}

type commonPluginUsecase struct {
	logger *slog.Logger
}

func NewCommonPluginUsecase(logger *slog.Logger) CommonPluginUsecase {
	return &commonPluginUsecase{
		logger: logger,
	}
}

func (u *commonPluginUsecase) UninstallAllPluginsForTenant(ctx context.Context, tenantID string) error {
	// TODO: implement this
	return nil
}
