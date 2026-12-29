package service

import (
	"context"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

func (s *DashboardEnvironmentService) ListEnvironmentDeployedApps(
	ctx context.Context,
	req *v1.ListEnvironmentDeployedAppsRequest,
) (*v1.ListEnvironmentDeployedAppsResponse, error) {
	environmentID, err := parseUUID(
		req.GetEnvironmentId(),
		v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String(),
	)
	if err != nil {
		return nil, err
	}
	environment, err := s.environmentQuery.Get(ctx, environmentID)
	if err != nil {
		return nil, mapError(err)
	}
	sortBy, sortOrder, err := environmentDeployedAppSortFromProto(req)
	if err != nil {
		return nil, err
	}
	if sortBy == biz.EnvironmentDeployedAppSortByCPU && !biz.EnvironmentDividesCPUPool(environment.Mode) {
		return nil, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"cpu sorting is only available for isolated environments",
		)
	}
	query := biz.EnvironmentDeployedAppQuery{
		Search:    req.GetSearch(),
		SortBy:    sortBy,
		SortOrder: sortOrder,
		Page: pagination.NormalizePageOption(pagination.PageOption{
			PageNumber:    req.GetPageNumber(),
			ResultPerPage: req.GetResultsPerPage(),
		}, dashboardEnvironmentPageSize),
	}
	if query.WorkspaceIDs, err = parseUUIDs(req.GetWorkspaceIds()); err != nil {
		return nil, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String(),
			"invalid workspace_ids",
		)
	}
	if query.AppIDs, err = parseUUIDs(req.GetAppIds()); err != nil {
		return nil, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String(),
			"invalid app_ids",
		)
	}
	for _, runtimeState := range req.GetRuntimeStates() {
		converted := runtimeStateFromProto(runtimeState)
		if !converted.Valid() {
			return nil, errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"invalid runtime state",
			)
		}
		query.RuntimeStates = append(query.RuntimeStates, converted)
	}
	page, err := s.deployments.List(ctx, environment, query)
	if err != nil {
		return nil, mapError(err)
	}
	versions, err := newDashboardWorkflowVersionCatalog(ctx, s.workflows, deployedAppVersionIDs(page.Apps))
	if err != nil {
		return nil, mapError(err)
	}
	data := make([]*v1.EnvironmentDeployedApp, 0, len(page.Apps))
	for _, item := range page.Apps {
		mapped, err := environmentDeployedAppToProto(item, environment.Mode, versions)
		if err != nil {
			return nil, err
		}
		data = append(data, mapped)
	}
	workspaceOptions := make([]*v1.NamedRef, 0, len(page.Workspaces))
	for _, workspace := range page.Workspaces {
		workspaceOptions = append(workspaceOptions, &v1.NamedRef{
			Id:          workspace.ID.String(),
			DisplayName: workspace.Name,
		})
	}
	return &v1.ListEnvironmentDeployedAppsResponse{
		Data:             data,
		WorkspaceOptions: workspaceOptions,
		Pagination: buildPagination(
			pagination.BuildPagination(int32(page.Total), query.Page.ResultPerPage, query.Page.PageNumber),
		),
	}, nil
}

func environmentDeployedAppToProto(
	item *biz.EnvironmentDeployedApp,
	mode appdeploy.EnvironmentMode,
	versions dashboardWorkflowVersionCatalog,
) (*v1.EnvironmentDeployedApp, error) {
	if item == nil || item.Deployment == nil {
		return nil, nil
	}
	out := &v1.EnvironmentDeployedApp{
		DeploymentId: item.Deployment.ID.String(),
		Workspace: &v1.NamedRef{
			Id:          item.Deployment.TenantID.String(),
			DisplayName: item.WorkspaceName,
		},
		App: &v1.NamedRef{
			Id:          item.Deployment.AppID.String(),
			DisplayName: item.AppName,
		},
		RuntimeState: runtimeStateToProto(item.RuntimeState),
		CurrentVersion: dashboardServingWorkflowVersionToProto(
			item.ServingRevision,
			item.ServingOperation,
			versions,
		),
		LatestAttempt:         environmentDeployedAppAttemptToProto(item.LatestOperation),
		OccupiesPool:          item.OccupiesPool,
		RecentInvocationCount: item.RecentInvocationCount,
		VersionsBehind:        item.VersionsBehind,
	}
	if biz.EnvironmentDividesCPUPool(mode) {
		isolatedCPU, err := cpuMillicoresToProto(item.Deployment.IsolatedCPU)
		if err != nil {
			return nil, err
		}
		out.Sizing = &v1.RunnerSizing{
			IsolatedCpuMillicores: isolatedCPU,
			Memory: runnerMemoryToProto(biz.DashboardRunnerMemory(
				item.Deployment.IsolatedCPU, item.Deployment.MaxMemoryMiB)),
		}
	}

	if item.DeployedAt != nil {
		out.DeployedAt = protoTime(*item.DeployedAt)
	}
	if item.ServingOperation != nil {
		out.DeployedBy = deploymentOperationOperatorToProto(item.ServingOperation)
	}
	return out, nil
}

func environmentDeployedAppSortFromProto(
	req *v1.ListEnvironmentDeployedAppsRequest,
) (biz.EnvironmentDeployedAppSortBy, biz.EnvironmentDeployedAppSortOrder, error) {
	if (req.SortBy == nil) != (req.SortOrder == nil) {
		return "", "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"sort_by and sort_order must be set together",
		)
	}
	if req.SortBy == nil {
		return "", "", nil
	}

	var sortBy biz.EnvironmentDeployedAppSortBy
	switch req.GetSortBy() {
	case v1.EnvironmentDeployedAppSortBy_ENVIRONMENT_DEPLOYED_APP_SORT_BY_RECENT_INVOCATION_COUNT:
		sortBy = biz.EnvironmentDeployedAppSortByRecentInvocationCount
	case v1.EnvironmentDeployedAppSortBy_ENVIRONMENT_DEPLOYED_APP_SORT_BY_CPU:
		sortBy = biz.EnvironmentDeployedAppSortByCPU
	default:
		return "", "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"invalid sort_by",
		)
	}

	var sortOrder biz.EnvironmentDeployedAppSortOrder
	switch req.GetSortOrder() {
	case v1.EnvironmentDeployedAppSortOrder_ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_ASCENDING:
		sortOrder = biz.EnvironmentDeployedAppSortOrderAscending
	case v1.EnvironmentDeployedAppSortOrder_ENVIRONMENT_DEPLOYED_APP_SORT_ORDER_DESCENDING:
		sortOrder = biz.EnvironmentDeployedAppSortOrderDescending
	default:
		return "", "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"invalid sort_order",
		)
	}
	return sortBy, sortOrder, nil
}

func environmentDeployedAppAttemptToProto(
	operation *biz.DeploymentOperation,
) *v1.EnvironmentDeployedAppAttempt {
	if operation == nil {
		return nil
	}
	out := &v1.EnvironmentDeployedAppAttempt{
		OperationId:    operation.ID.String(),
		Type:           deploymentOperationTypeValueToProto(operation.Type),
		Outcome:        deploymentOperationOutcomeToProto(operation.Status),
		FailureCode:    deploymentOperationFailureCodeToProto(operation.FailureCode),
		FailureMessage: operation.FailureText(),
		RequestedAt:    protoTime(operation.RequestedAt),
	}
	if operation.FinalizedAt != nil {
		out.FinalizedAt = protoTime(*operation.FinalizedAt)
	}
	return out
}

func (s *DashboardEnvironmentService) UndeployEnvironmentApp(
	ctx context.Context,
	req *v1.UndeployEnvironmentAppRequest,
) (*v1.UndeployEnvironmentAppResponse, error) {
	accountID, err := dashboardAccountID(ctx)
	if err != nil {
		return nil, err
	}
	environmentID, deploymentID, err := parseEnvironmentDeployment(
		req.GetEnvironmentId(), req.GetDeploymentId())
	if err != nil {
		return nil, err
	}
	account, err := s.dashboardUsers.Get(ctx, accountID.String())
	if err != nil {
		return nil, mapError(err)
	}
	operationID, err := s.deploymentCommands.ForceUndeployFromDashboard(ctx, biz.ForceUndeployCmd{
		EnvironmentID: environmentID,
		DeploymentID:  deploymentID,
		OperatorID:    accountID,
		OperatorName:  account.Name,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.UndeployEnvironmentAppResponse{OperationId: operationID.String()}, nil
}

func parseEnvironmentDeployment(environmentID, deploymentID string) (uuid.UUID, uuid.UUID, error) {
	environment, err := parseUUID(environmentID, v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	deployment, err := parseUUID(deploymentID, v1.ErrorReason_APPDEPLOY_INVALID_DEPLOYMENT_ID.String())
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return environment, deployment, nil
}

func (s *DashboardEnvironmentService) UpdateEnvironmentDeployedAppResources(
	ctx context.Context,
	req *v1.UpdateEnvironmentDeployedAppResourcesRequest,
) (*v1.UpdateEnvironmentDeployedAppResourcesResponse, error) {
	environmentID, err := parseUUID(
		req.GetEnvironmentId(),
		v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String(),
	)
	if err != nil {
		return nil, err
	}
	deploymentID, err := parseUUID(
		req.GetDeploymentId(),
		v1.ErrorReason_APPDEPLOY_INVALID_DEPLOYMENT_ID.String(),
	)
	if err != nil {
		return nil, err
	}
	allocation, err := s.deploymentResources.Allocate(ctx, biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: environmentID,
		DeploymentID:  deploymentID,
		IsolatedCPU:   appdeploy.MilliCPU(req.GetIsolatedCpuMillicores()),
		MaxMemoryMiB:  req.MaxMemoryMib,
	})
	if err != nil {
		return nil, mapError(err)
	}
	isolatedCPU, err := cpuMillicoresToProto(allocation.Deployment.IsolatedCPU)
	if err != nil {
		return nil, err
	}
	allocatedCPU, err := cpuMillicoresToProto(allocation.Allocated)
	if err != nil {
		return nil, err
	}
	poolCPU, err := cpuMillicoresToProto(allocation.Pool)
	if err != nil {
		return nil, err
	}
	return &v1.UpdateEnvironmentDeployedAppResourcesResponse{
		DeploymentId:           allocation.Deployment.ID.String(),
		IsolatedCpuMillicores:  isolatedCPU,
		AllocatedCpuMillicores: allocatedCPU,
		PoolCpuMillicores:      poolCPU,
		Memory: runnerMemoryToProto(biz.DashboardRunnerMemory(
			allocation.Deployment.IsolatedCPU, allocation.Deployment.MaxMemoryMiB)),
	}, nil
}

// deployedAppVersionIDs collects the versions a page refers to, deduplicated
// because several apps may serve the same one.
func deployedAppVersionIDs(items []*biz.EnvironmentDeployedApp) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(items))
	ids := make([]uuid.UUID, 0, len(items))
	for _, item := range items {
		if item.ServingRevision == nil || item.ServingRevision.IsUndeploy() {
			continue
		}
		id := item.ServingRevision.Target.SourceVersionID
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}
