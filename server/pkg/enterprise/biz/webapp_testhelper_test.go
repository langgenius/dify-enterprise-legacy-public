package biz

import (
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/app"
)

func NewWebAppUsecaseForTestWithRepos(
	logger *slog.Logger,
	cache *ExternallyAccessibleAppsCache,
	appUsecase app.DifyAppCommonUsecase,
	webappSettingRepo WebAppSettingRepo,
	appRepo app.AppRepo,
) *WebAppUsecase {
	return &WebAppUsecase{
		logger:            logger,
		extAppsCache:      cache,
		appUsecase:        appUsecase,
		webappSettingRepo: webappSettingRepo,
		appRepo:           appRepo,
	}
}

func NewWebAppUsecaseForTestWithACL(
	logger *slog.Logger,
	cache *ExternallyAccessibleAppsCache,
	webappSettingRepo WebAppSettingRepo,
	webAppACLRepo WebAppACLRepo,
) *WebAppUsecase {
	return &WebAppUsecase{
		logger:            logger,
		extAppsCache:      cache,
		webappSettingRepo: webappSettingRepo,
		webAppACLRepo:     webAppACLRepo,
	}
}

func NewWebAppUsecaseForTestWithMemberGroup(
	logger *slog.Logger,
	memberGroupRepo MemberGroupRepo,
) *WebAppUsecase {
	return &WebAppUsecase{
		logger:          logger,
		memberGroupRepo: memberGroupRepo,
	}
}
