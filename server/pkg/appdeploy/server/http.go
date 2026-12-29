package server

import (
	"github.com/go-kratos/kratos/v3/transport/http"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/service"
)

type Registrar struct {
	runnerControl                *service.RunnerControlService
	apiTokenRoute                *service.APITokenRouteService
	serviceAPI                   *service.ServiceAPIService
	webAppPublic                 *service.WebAppPublicService
	webAppRoute                  *service.WebAppRouteService
	innerLifecycle               *service.InnerLifecycleService
	innerSourceVersionDeployment *service.InnerSourceVersionDeploymentService
	consoleDeployment            *service.ConsoleDeploymentService
	consoleAccess                *service.ConsoleAccessService
	dashboardEnvironment         *service.DashboardEnvironmentService
	dashboardDeploymentOps       *service.DashboardDeploymentOperationService
	appRunnerLog                 *service.DashboardAppRunnerLogService
	dashboardApp                 *service.DashboardAppService
}

func NewRegistrar(
	runnerControl *service.RunnerControlService,
	apiTokenRoute *service.APITokenRouteService,
	serviceAPI *service.ServiceAPIService,
	webAppPublic *service.WebAppPublicService,
	webAppRoute *service.WebAppRouteService,
	innerLifecycle *service.InnerLifecycleService,
	innerSourceVersionDeployment *service.InnerSourceVersionDeploymentService,
	consoleDeployment *service.ConsoleDeploymentService,
	consoleAccess *service.ConsoleAccessService,
	dashboardEnvironment *service.DashboardEnvironmentService,
	dashboardDeploymentOps *service.DashboardDeploymentOperationService,
	appRunnerLog *service.DashboardAppRunnerLogService,
	dashboardApp *service.DashboardAppService,
) *Registrar {
	return &Registrar{
		runnerControl:                runnerControl,
		apiTokenRoute:                apiTokenRoute,
		serviceAPI:                   serviceAPI,
		webAppPublic:                 webAppPublic,
		webAppRoute:                  webAppRoute,
		innerLifecycle:               innerLifecycle,
		innerSourceVersionDeployment: innerSourceVersionDeployment,
		consoleDeployment:            consoleDeployment,
		consoleAccess:                consoleAccess,
		dashboardEnvironment:         dashboardEnvironment,
		dashboardDeploymentOps:       dashboardDeploymentOps,
		appRunnerLog:                 appRunnerLog,
		dashboardApp:                 dashboardApp,
	}
}

func (r *Registrar) RegisterHTTP(srv *http.Server) {
	v1.RegisterConsoleDeploymentServiceHTTPServer(srv, r.consoleDeployment)
	v1.RegisterConsoleAccessServiceHTTPServer(srv, r.consoleAccess)
	v1.RegisterDashboardEnvironmentServiceHTTPServer(srv, r.dashboardEnvironment)
	v1.RegisterDashboardDeploymentOperationServiceHTTPServer(srv, r.dashboardDeploymentOps)
	v1.RegisterDashboardAppRunnerLogServiceHTTPServer(srv, r.appRunnerLog)
	v1.RegisterDashboardAppServiceHTTPServer(srv, r.dashboardApp)
	v1.RegisterApiTokenRouteServiceHTTPServer(srv, r.apiTokenRoute)
	v1.RegisterServiceAPIServiceHTTPServer(srv, r.serviceAPI)
	srv.Route("/").GET("/v1/files/{file_id}/preview", r.serviceAPI.HandlePreviewServiceAPIFile())
	v1.RegisterWebAppPublicServiceHTTPServer(srv, r.webAppPublic)
	v1.RegisterWebAppRouteServiceHTTPServer(srv, r.webAppRoute)
	v1.RegisterInnerLifecycleServiceHTTPServer(srv, r.innerLifecycle)
	v1.RegisterInnerSourceVersionDeploymentServiceHTTPServer(srv, r.innerSourceVersionDeployment)
}
