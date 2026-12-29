package service

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	enterprisebiz "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

type DashboardEnvironmentService struct {
	v1.UnimplementedDashboardEnvironmentServiceServer

	environmentQuery     *biz.EnvironmentQueryUsecase
	environmentCommands  *biz.EnvironmentCommandUsecase
	dockerComposeBundles *biz.DockerComposeBundleUsecase
	deployments          *biz.EnvironmentDeploymentDashboardUsecase
	deploymentResources  *biz.DeploymentResourcesUsecase
	deploymentCommands   *biz.DeploymentCommandUsecase
	dashboardUsers       *enterprisebiz.UserUsecase
	environmentActivity  *biz.EnvironmentActivityUsecase
	workflows            workflow.WorkflowUsecase
}

var _ v1.DashboardEnvironmentServiceServer = (*DashboardEnvironmentService)(nil)

func NewDashboardEnvironmentService(
	environmentQuery *biz.EnvironmentQueryUsecase,
	environmentCommands *biz.EnvironmentCommandUsecase,
	dockerComposeBundles *biz.DockerComposeBundleUsecase,
	deployments *biz.EnvironmentDeploymentDashboardUsecase,
	deploymentResources *biz.DeploymentResourcesUsecase,
	deploymentCommands *biz.DeploymentCommandUsecase,
	dashboardUsers *enterprisebiz.UserUsecase,
	environmentActivity *biz.EnvironmentActivityUsecase,
	workflows workflow.WorkflowUsecase,
) *DashboardEnvironmentService {
	return &DashboardEnvironmentService{
		environmentQuery:     environmentQuery,
		environmentCommands:  environmentCommands,
		dockerComposeBundles: dockerComposeBundles,
		deployments:          deployments,
		deploymentResources:  deploymentResources,
		deploymentCommands:   deploymentCommands,
		dashboardUsers:       dashboardUsers,
		environmentActivity:  environmentActivity,
		workflows:            workflows,
	}
}

const dashboardEnvironmentPageSize = 20

// poolBarSegments is how many apps the pool bar names before the rest become a
// remainder. Past a handful the segments are too thin to read.
const poolBarSegments = 5

func (s *DashboardEnvironmentService) GetEnvironmentCapabilities(context.Context, *v1.GetEnvironmentCapabilitiesRequest) (*v1.GetEnvironmentCapabilitiesResponse, error) {
	backend := s.environmentQuery.DefaultBackend()
	response := &v1.GetEnvironmentCapabilitiesResponse{
		Backend:        environmentBackendToProto(backend),
		SupportedModes: []v1.EnvironmentMode{v1.EnvironmentMode_ENVIRONMENT_MODE_SHARED},
	}
	if backend == appdeploy.EnvironmentBackendKubernetes {
		response.SupportedModes = append(response.SupportedModes, v1.EnvironmentMode_ENVIRONMENT_MODE_ISOLATED)
	}
	return response, nil
}

func (s *DashboardEnvironmentService) ListEnvironments(ctx context.Context, req *v1.ListEnvironmentsRequest) (*v1.ListEnvironmentsResponse, error) {
	filter := biz.ListEnvironmentsFilter{
		Name:            req.GetDisplayName(),
		Namespace:       req.GetNamespace(),
		ExcludeDeleting: true,
	}
	if req.GetEnvironmentId() != "" {
		id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
		if err != nil {
			return nil, err
		}
		filter.EnvironmentID = id
	}
	if req.Mode != nil {
		filter.Mode = environmentModeFromProto(req.GetMode())
	}
	if req.Status != nil {
		filter.Status = environmentStatusFromProto(req.GetStatus())
	}
	page := pagination.NormalizePageOption(pagination.PageOption{
		PageNumber:    req.GetPageNumber(),
		ResultPerPage: req.GetResultsPerPage(),
	}, dashboardEnvironmentPageSize)
	environments, total, err := s.environmentQuery.ListPaged(ctx, filter, page)
	if err != nil {
		return nil, mapError(err)
	}
	usage, err := s.deployments.PoolUsage(ctx, dividedPoolIDs(environments))
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]*v1.Environment, 0, len(environments))
	for _, env := range environments {
		item, err := environmentToProto(env)
		if err != nil {
			return nil, err
		}
		if biz.EnvironmentDividesCPUPool(env.Mode) {
			item.Usage, err = poolUsageToProto(usage[env.ID])
			if err != nil {
				return nil, err
			}
		}
		items = append(items, item)
	}
	return &v1.ListEnvironmentsResponse{
		Data:       items,
		Pagination: buildPagination(pagination.BuildPagination(int32(total), page.ResultPerPage, page.PageNumber)),
	}, nil
}

func (s *DashboardEnvironmentService) CreateEnvironment(ctx context.Context, req *v1.CreateEnvironmentRequest) (*v1.CreateEnvironmentResponse, error) {
	accountID, err := dashboardAccountID(ctx)
	if err != nil {
		return nil, err
	}
	cmd := biz.CreateEnvironmentCmd{
		CreatedBy:    accountID,
		Name:         req.GetDisplayName(),
		Description:  req.GetDescription(),
		Mode:         environmentModeFromProto(req.GetMode()),
		Namespace:    req.GetNamespace(),
		CPUPool:      appdeploy.MilliCPU(req.GetCpuPoolMillicores()),
		MaxMemoryMiB: req.MaxMemoryMib,
	}
	env, err := s.environmentCommands.Create(ctx, cmd)
	if err != nil {
		return nil, mapError(err)
	}
	mapped, err := environmentToProto(env)
	if err != nil {
		return nil, err
	}
	return &v1.CreateEnvironmentResponse{Environment: mapped}, nil
}

func (s *DashboardEnvironmentService) GetEnvironment(ctx context.Context, req *v1.GetEnvironmentRequest) (*v1.GetEnvironmentResponse, error) {
	id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	env, err := s.environmentQuery.Get(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}
	mapped, err := environmentToProto(env)
	if err != nil {
		return nil, err
	}
	response := &v1.GetEnvironmentResponse{Environment: mapped}
	if !biz.EnvironmentDividesCPUPool(env.Mode) {
		return response, nil
	}
	composition, err := s.deployments.PoolComposition(ctx, env.ID, poolBarSegments)
	if err != nil {
		return nil, mapError(err)
	}
	response.Environment.Usage, err = poolUsageToProto(composition.EnvironmentPoolUsage)
	if err != nil {
		return nil, err
	}
	response.Pool, err = poolCompositionToProto(composition)
	if err != nil {
		return nil, err
	}
	return response, nil
}

func (s *DashboardEnvironmentService) UpdateEnvironment(ctx context.Context, req *v1.UpdateEnvironmentRequest) (*v1.UpdateEnvironmentResponse, error) {
	id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	var cpuPool *appdeploy.MilliCPU
	if req.CpuPoolMillicores != nil {
		value := appdeploy.MilliCPU(req.GetCpuPoolMillicores())
		cpuPool = &value
	}
	maxMemoryMiB, clearMaxMemoryMiB := memoryCeilingEdit(req.MaxMemoryMib)
	cmd := biz.UpdateEnvironmentCmd{
		ID:                id,
		Name:              req.DisplayName,
		Description:       req.Description,
		CPUPool:           cpuPool,
		MaxMemoryMiB:      maxMemoryMiB,
		ClearMaxMemoryMiB: clearMaxMemoryMiB,
	}
	if cmd.Empty() {
		return nil, errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), "at least one update field is required")
	}
	env, err := s.environmentCommands.Update(ctx, cmd)
	if err != nil {
		return nil, mapError(err)
	}
	mapped, err := environmentToProto(env)
	if err != nil {
		return nil, err
	}
	return &v1.UpdateEnvironmentResponse{Environment: mapped}, nil
}

// Zero clears the ceiling; an absent value leaves it unchanged.
func memoryCeilingEdit(requested *int64) (set *int64, clear bool) {
	if requested == nil {
		return nil, false
	}
	if *requested == 0 {
		return nil, true
	}
	return requested, false
}

func (s *DashboardEnvironmentService) DeleteEnvironment(ctx context.Context, req *v1.DeleteEnvironmentRequest) (*v1.DeleteEnvironmentResponse, error) {
	id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	if err := s.environmentCommands.Delete(ctx, id); err != nil {
		return nil, mapError(err)
	}
	return &v1.DeleteEnvironmentResponse{}, nil
}

func (s *DashboardEnvironmentService) RetryEnvironmentBootstrap(
	ctx context.Context,
	req *v1.RetryEnvironmentBootstrapRequest,
) (*v1.RetryEnvironmentBootstrapResponse, error) {
	id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	environment, err := s.environmentCommands.RetryBootstrap(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}
	mapped, err := environmentToProto(environment)
	if err != nil {
		return nil, err
	}
	return &v1.RetryEnvironmentBootstrapResponse{Environment: mapped}, nil
}

func (s *DashboardEnvironmentService) TestConnection(ctx context.Context, req *v1.TestConnectionRequest) (*v1.TestConnectionResponse, error) {
	id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	result, err := s.environmentCommands.TestConnection(ctx, id)
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.TestConnectionResponse{Reachable: result.OK, Message: result.Message}, nil
}

func (s *DashboardEnvironmentService) CreateDockerComposeBundle(
	ctx context.Context,
	req *v1.CreateDockerComposeBundleRequest,
) (*v1.CreateDockerComposeBundleResponse, error) {
	id, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	bundle, err := s.dockerComposeBundles.Create(ctx, id, req.GetDockerNetwork())
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.CreateDockerComposeBundleResponse{
		Bundle: &v1.DockerComposeBundle{
			Filename:    bundle.Filename,
			Archive:     bundle.Archive,
			ComposeYaml: bundle.ComposeYAML,
			ConfigYaml:  bundle.ConfigYAML,
		},
	}, nil
}

func dashboardAccountID(ctx context.Context) (uuid.UUID, error) {
	claims, ok := jwtctx.FromContext(ctx)
	if !ok {
		return uuid.Nil, errors.Unauthorized(v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String(), "unauthenticated dashboard caller")
	}
	var userID string
	switch c := claims.(type) {
	case interface{ GetUserID() string }:
		userID = c.GetUserID()
	case *jwt.MapClaims:
		userID, _ = (*c)["user_id"].(string)
	}
	if userID == "" {
		return uuid.Nil, errors.Unauthorized(v1.ErrorReason_APPDEPLOY_UNAUTHORIZED.String(), "unauthenticated dashboard caller")
	}
	id, err := uuid.Parse(userID)
	if err != nil {
		return uuid.Nil, errors.BadRequest(v1.ErrorReason_APPDEPLOY_INVALID_ACCOUNT.String(), "invalid account id")
	}
	return id, nil
}

// dividedPoolIDs narrows the usage query to the environments that divide a pool;
// elsewhere every app runs on the environment's own runner and holds no share.
func dividedPoolIDs(environments []*biz.Environment) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(environments))
	for _, env := range environments {
		if biz.EnvironmentDividesCPUPool(env.Mode) {
			ids = append(ids, env.ID)
		}
	}
	return ids
}

func poolUsageToProto(usage biz.EnvironmentPoolUsage) (*v1.EnvironmentPoolUsage, error) {
	occupied, err := cpuMillicoresToProto(usage.OccupiedCPU)
	if err != nil {
		return nil, err
	}
	return &v1.EnvironmentPoolUsage{
		OccupiedCpuMillicores: occupied,
		AppCount:              int32(usage.AppCount),
	}, nil
}

func environmentToProto(env *biz.Environment) (*v1.Environment, error) {
	if env == nil {
		return nil, nil
	}
	cpuPool, err := cpuMillicoresToProto(env.CPUPool)
	if err != nil {
		return nil, err
	}
	out := &v1.Environment{
		Id:                env.ID.String(),
		DisplayName:       env.Name,
		Description:       env.Description,
		Mode:              environmentModeToProto(env.Mode),
		Backend:           environmentBackendToProto(env.Backend),
		Status:            environmentStatusToProto(env.Status),
		StatusMessage:     env.StatusMessage,
		Namespace:         env.Namespace,
		CpuPoolMillicores: cpuPool,
		CreatedAt:         protoTime(env.CreatedAt),
		UpdatedAt:         protoTime(env.UpdatedAt),
	}
	// Only a shared environment owns a runner; an isolated one's apps size theirs.
	if !biz.EnvironmentDividesCPUPool(env.Mode) {
		out.Memory = runnerMemoryToProto(biz.DashboardRunnerMemory(env.CPUPool, env.MaxMemoryMiB))
	}
	if env.LastError != nil {
		out.LastError = &v1.Error{
			Reason:     bootstrapErrorReason(env.LastError.Code),
			Message:    env.LastError.Message,
			DetailCode: env.LastError.Code,
		}
	}
	return out, nil
}

func bootstrapErrorReason(code string) v1.ErrorReason {
	switch biz.BootstrapErrorCode(code) {
	case biz.BootstrapErrAuthRejected:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_AUTH_REJECTED
	case biz.BootstrapErrNamespaceMissing:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_NAMESPACE_MISSING
	case biz.BootstrapErrInsufficientRBAC:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_INSUFFICIENT_RBAC
	case biz.BootstrapErrDecryptFailed:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_DECRYPT_FAILED
	case biz.BootstrapErrInvalidK8sConfig:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_INVALID_K8S_CONFIG
	case biz.BootstrapErrResourceCollision:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_RESOURCE_COLLISION
	case biz.BootstrapErrApplyFailed:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_APPLY_FAILED
	case biz.BootstrapErrSigningKeyMissing:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_SIGNING_KEY_MISSING
	case biz.BootstrapErrControlEndpointInvalid:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_CONTROL_ENDPOINT_INVALID
	case biz.BootstrapErrK8sUnreachable:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_K8S_UNREACHABLE
	case biz.BootstrapErrSSARUnavailable:
		return v1.ErrorReason_APPDEPLOY_ENVIRONMENT_BOOTSTRAP_SSAR_UNAVAILABLE
	default:
		return v1.ErrorReason_APPDEPLOY_INTERNAL
	}
}

func poolCompositionToProto(composition biz.EnvironmentPoolComposition) (*v1.EnvironmentPoolComposition, error) {
	shares := make([]*v1.EnvironmentPoolShare, 0, len(composition.TopApps))
	for _, share := range composition.TopApps {
		isolatedCPU, err := cpuMillicoresToProto(share.IsolatedCPU)
		if err != nil {
			return nil, err
		}
		shares = append(shares, &v1.EnvironmentPoolShare{
			App:                   &v1.NamedRef{Id: share.AppID.String(), DisplayName: share.AppName},
			IsolatedCpuMillicores: isolatedCPU,
		})
	}
	otherCPU, err := cpuMillicoresToProto(composition.OtherCPU)
	if err != nil {
		return nil, err
	}
	return &v1.EnvironmentPoolComposition{
		TopApps:            shares,
		OtherCpuMillicores: otherCPU,
		OtherAppCount:      int32(composition.OtherAppCount),
	}, nil
}

func environmentModeToProto(m appdeploy.EnvironmentMode) v1.EnvironmentMode {
	switch m {
	case appdeploy.EnvironmentModeShared:
		return v1.EnvironmentMode_ENVIRONMENT_MODE_SHARED
	case appdeploy.EnvironmentModeIsolated:
		return v1.EnvironmentMode_ENVIRONMENT_MODE_ISOLATED
	default:
		return v1.EnvironmentMode_ENVIRONMENT_MODE_UNSPECIFIED
	}
}

func environmentModeFromProto(m v1.EnvironmentMode) appdeploy.EnvironmentMode {
	switch m {
	case v1.EnvironmentMode_ENVIRONMENT_MODE_SHARED:
		return appdeploy.EnvironmentModeShared
	case v1.EnvironmentMode_ENVIRONMENT_MODE_ISOLATED:
		return appdeploy.EnvironmentModeIsolated
	default:
		return ""
	}
}

func environmentStatusFromProto(s v1.EnvironmentStatus) appdeploy.EnvironmentStatus {
	switch s {
	case v1.EnvironmentStatus_ENVIRONMENT_STATUS_PENDING:
		return appdeploy.EnvironmentStatusPending
	case v1.EnvironmentStatus_ENVIRONMENT_STATUS_READY:
		return appdeploy.EnvironmentStatusReady
	case v1.EnvironmentStatus_ENVIRONMENT_STATUS_FAILED:
		return appdeploy.EnvironmentStatusFailed
	case v1.EnvironmentStatus_ENVIRONMENT_STATUS_DELETING:
		return appdeploy.EnvironmentStatusDeleting
	default:
		return ""
	}
}

func environmentBackendToProto(b appdeploy.EnvironmentBackend) v1.EnvironmentBackend {
	switch b {
	case appdeploy.EnvironmentBackendKubernetes:
		return v1.EnvironmentBackend_ENVIRONMENT_BACKEND_KUBERNETES
	case appdeploy.EnvironmentBackendExternal:
		return v1.EnvironmentBackend_ENVIRONMENT_BACKEND_EXTERNAL
	default:
		return v1.EnvironmentBackend_ENVIRONMENT_BACKEND_UNSPECIFIED
	}
}

func runnerMemoryToProto(memory biz.RunnerMemory) *v1.RunnerMemory {
	return &v1.RunnerMemory{
		MaxMib:          memory.Max,
		EffectiveMaxMib: memory.EffectiveMax,
		MinMib:          memory.Min,
	}
}
