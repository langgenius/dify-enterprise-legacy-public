package biz

import (
	"log/slog"

	"context"

	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

type PluginUsecase struct {
	sysConfigRepo sysconf.SysConfigRepo
	logger        *slog.Logger
}

func NewPluginUsecase(sysConfigRepo sysconf.SysConfigRepo, logger *slog.Logger) *PluginUsecase {
	u := &PluginUsecase{
		sysConfigRepo: sysConfigRepo,
		logger:        logger,
	}

	return u
}

func (u *PluginUsecase) GetPluginInstallationSettings(ctx context.Context) (*sysconf.PluginInstallationSettings, error) {
	settings, err := sysconf.GetOrDefault(ctx, u.sysConfigRepo, sysconf.PLUGIN_INSTALLATION_SETTINGS)
	if err != nil {
		return nil, err
	}
	return settings, nil
}

func (u *PluginUsecase) UpdatePluginInstallationSettings(ctx context.Context, settings *sysconf.PluginInstallationSettings) (*sysconf.PluginInstallationSettings, error) {
	err := sysconf.Set(ctx, u.sysConfigRepo, sysconf.PLUGIN_INSTALLATION_SETTINGS, settings)
	if err != nil {
		return nil, err
	}
	return settings, nil
}
