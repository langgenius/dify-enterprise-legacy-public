package worker

import (
	"github.com/google/wire"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

var ProviderSet = wire.NewSet(
	NewDeploymentReaperWorker,
	NewEnvironmentConvergenceWorker,
	NewAppRunnerLogCleanupWorker,
	wire.Bind(new(biz.EnvironmentConvergeRequester), new(*EnvironmentConvergenceWorker)),
	NewServer,
)
