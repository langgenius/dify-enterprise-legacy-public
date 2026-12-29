package biz

import (
	"context"
	"time"

	"github.com/google/wire"
)

func timeNow() time.Time { return time.Now().UTC() }

// Terminal writes must outlive the request that triggered them.
func detachedWriteContext(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), timeout)
}

var DeploymentSet = wire.NewSet(
	NewWorkflowBuilder,
	NewRuntimeRequirementsBuilder,
	wire.Struct(new(DeploymentDraftBuilderParams), "*"),
	NewDeploymentDraftBuilder,
	wire.Struct(new(DeploymentCommandUsecaseParams), "*"),
	NewDeploymentCommandUsecase,
	wire.Struct(new(DeploymentLifecycleParams), "*"),
	NewDeploymentLifecycle,
	NewDeploymentOperationUsecase,
	NewDeploymentOptionsUsecase,
	NewDeploymentResourcesUsecase,
	NewDeploymentProvisionFailureRecorder,
	wire.Bind(new(RunnerProvisionFailureRecorder), new(*DeploymentProvisionFailureRecorder)),
	NewDeploymentRecovery,
	NewRetirementReaper,
	NewDeploymentStateQueryUsecase,
	NewInstanceStateResolver,
	NewConsoleDeploymentQueryUsecase,
	NewEnvironmentDeploymentDashboardUsecase,
	NewAppCatalogUsecase,
	NewEnvironmentActivityUsecase,
	NewSourceVersionDeploymentQueryUsecase,
	NewDeletionGuardUsecase,
	NewDeletionCleanupUsecase,
)

var EnvironmentSet = wire.NewSet(
	NewEnvironmentQueryUsecase,
	wire.Struct(new(EnvironmentCommandUsecaseParams), "*"),
	NewEnvironmentCommandUsecase,
	NewEnvironmentReconciler,
	NewEnvironmentDestroyer,
	NewIsolatedRunnerReconciler,
)

var RunnerSet = wire.NewSet(
	NewRunnerJoinTokenUsecase,
	NewRunnerRegistrationUsecase,
	NewRunnerSessionUsecase,
	wire.Struct(new(RunnerControlUsecaseParams), "*"),
	NewRunnerControlUsecase,
	wire.Struct(new(RunnerMaterialUsecaseParams), "*"),
	NewRunnerMaterialUsecase,
	NewRuntimeMaterializer,
	NewDockerComposeBundleUsecase,
	NewFileGrantIssuer,
	NewChatTurnUsecase,
	NewChatQueryUsecase,
	NewConversationVariableUsecase,
	NewServiceAPIFileUsecase,
	wire.Struct(new(RunUsecaseParams), "*"),
	NewRunUsecase,
	NewAppRunnerLogUsecase,
	NewAppRunnerLogNameReader,
	NewAppRunnerLogVersionReader,
	NewAppRunnerLogLookback,
	NewAppRunnerLogRetentionUsecase,
)

var AccessSet = wire.NewSet(
	NewAPIKeyUsecase,
	wire.Struct(new(APITokenRouteUsecaseParams), "*"),
	NewAPITokenRouteUsecase,
	NewEnvironmentAPISettingUsecase,
	NewEnvironmentWebAppSettingUsecase,
	NewWebAppPassportUsecase,
	NewWebAppMetadataUsecase,
	NewWebAppAccessUsecase,
	NewDeploymentRouteProjector,
	wire.Struct(new(WebAppRouteUsecaseParams), "*"),
	NewWebAppRouteUsecase,
)

var ProviderSet = wire.NewSet(
	DeploymentSet,
	EnvironmentSet,
	RunnerSet,
	AccessSet,
)
