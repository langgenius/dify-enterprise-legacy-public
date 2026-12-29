package k8s

import (
	"github.com/google/wire"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

var SubProviderSet = wire.NewSet(
	NewProbeClientFactory,
	NewAppRunnerRuntimeConfig,
	wire.Struct(new(BackendProvisionerParams), "*"),
	NewBackendProvisioner,
	ProvideRunnerJoinTokens,
)

func ProvideRunnerJoinTokens(joinTokens *biz.RunnerJoinTokenUsecase) RunnerJoinTokens {
	return joinTokens
}
