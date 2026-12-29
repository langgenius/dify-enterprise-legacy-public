package service

import (
	"github.com/google/wire"
)

var ProviderSet = wire.NewSet(
	NewRunnerControlService,
	NewAPITokenRouteService,
	NewWebAppPublicService,
	NewServiceAPIService,
	NewWebAppRouteService,
	NewInnerLifecycleService,
	NewInnerSourceVersionDeploymentService,
	NewConsoleDeploymentService,
	NewConsoleAccessService,
	NewDashboardEnvironmentService,
	NewDashboardDeploymentOperationService,
	NewDashboardAppRunnerLogService,
	NewDashboardAppService,
)
