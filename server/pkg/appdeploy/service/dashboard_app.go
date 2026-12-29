package service

import (
	"context"
	"log/slog"

	"github.com/go-kratos/kratos/v3/errors"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

const dashboardAppDefaultPageSize = 20

const (
	dashboardAppModeChat         = "chat"
	dashboardAppModeAgentChat    = "agent-chat"
	dashboardAppModeCompletion   = "completion"
	dashboardAppModeAdvancedChat = "advanced-chat"
	dashboardAppModeWorkflow     = "workflow"
	dashboardAppModeAgent        = "agent"
)

const (
	dashboardAppIconEmoji = "emoji"
	dashboardAppIconImage = "image"
)

type DashboardAppService struct {
	v1.UnimplementedDashboardAppServiceServer

	catalog       *biz.AppCatalogUsecase
	serviceAPIURL string
	webAppURL     string
}

var _ v1.DashboardAppServiceServer = (*DashboardAppService)(nil)

func NewDashboardAppService(
	catalog *biz.AppCatalogUsecase,
	serviceAPIURL DifyServiceAPIURL,
	webAppURL DifyWebAppURL,
) *DashboardAppService {
	return &DashboardAppService{
		catalog:       catalog,
		serviceAPIURL: string(serviceAPIURL),
		webAppURL:     string(webAppURL),
	}
}

func (s *DashboardAppService) ListApps(
	ctx context.Context,
	req *v1.ListAppsRequest,
) (*v1.ListAppsResponse, error) {
	sortBy, sortOrder, err := dashboardAppSortFromProto(req)
	if err != nil {
		return nil, err
	}
	query := biz.AppCatalogQuery{
		Search:    req.GetSearch(),
		SortBy:    sortBy,
		SortOrder: sortOrder,
		Page: pagination.NormalizePageOption(pagination.PageOption{
			PageNumber:    req.GetPageNumber(),
			ResultPerPage: req.GetResultsPerPage(),
		}, dashboardAppDefaultPageSize),
	}
	if query.WorkspaceIDs, err = parseUUIDs(req.GetWorkspaceIds()); err != nil {
		return nil, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String(),
			"invalid workspace_ids",
		)
	}
	for _, appType := range req.GetAppTypes() {
		mode := dashboardAppModeFromProto(appType)
		if mode == "" {
			return nil, errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"invalid app type",
			)
		}
		query.Modes = append(query.Modes, mode)
	}
	for _, filter := range req.GetStatuses() {
		status, ok := dashboardAppStatusFromProto(filter)
		if !ok {
			return nil, errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"invalid status",
			)
		}
		query.Statuses = append(query.Statuses, status)
	}

	page, err := s.catalog.List(ctx, query)
	if err != nil {
		return nil, mapError(err)
	}
	if page.InvocationsErr != nil {
		slog.WarnContext(ctx, "dashboard apps: listing without invocation counts", "err", page.InvocationsErr)
	}
	data := make([]*v1.DashboardApp, 0, len(page.Items))
	for _, item := range page.Items {
		out := dashboardAppToProto(item)
		if page.InvocationsErr == nil {
			out.Invocations = dashboardAppInvocationsToProto(item.Invocations)
		}
		data = append(data, out)
	}
	return &v1.ListAppsResponse{
		Data: data,
		Pagination: buildPagination(
			pagination.BuildPagination(page.Total, query.Page.ResultPerPage, query.Page.PageNumber),
		),
		InvocationsUnavailable: page.InvocationsErr != nil,
	}, nil
}

func (s *DashboardAppService) GetApp(
	ctx context.Context,
	req *v1.GetAppRequest,
) (*v1.GetAppResponse, error) {
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String())
	if err != nil {
		return nil, err
	}
	detail, err := s.catalog.Get(ctx, appID)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.GetAppResponse{
		App:         dashboardAppToProto(detail.AppCatalogItem),
		Deployments: make([]*v1.DashboardAppDeployment, 0, len(detail.Deployments)),
	}
	for _, deployment := range detail.Deployments {
		deploymentOut := dashboardAppDeploymentToProto(deployment)
		deploymentOut.Access = s.dashboardAppAccess(detail.Mode, deployment)
		out.Deployments = append(out.Deployments, deploymentOut)
	}
	return out, nil
}

func (s *DashboardAppService) GetAppActivity(
	ctx context.Context,
	req *v1.GetAppActivityRequest,
) (*v1.GetAppActivityResponse, error) {
	appID, err := parseUUID(req.GetAppId(), v1.ErrorReason_APPDEPLOY_INVALID_APP_ID.String())
	if err != nil {
		return nil, err
	}
	activity, err := s.catalog.Activity(ctx, appID)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.GetAppActivityResponse{
		Since:        protoTime(activity.Since),
		Environments: make([]*v1.DashboardAppEnvironmentActivity, 0, len(activity.Environments)),
	}
	for _, environment := range activity.Environments {
		out.Environments = append(out.Environments, dashboardAppEnvironmentActivityToProto(environment))
	}
	return out, nil
}

func dashboardAppEnvironmentActivityToProto(activity biz.AppEnvironmentActivity) *v1.DashboardAppEnvironmentActivity {
	out := &v1.DashboardAppEnvironmentActivity{
		BuiltIn:         activity.EnvironmentID == "",
		InvocationCount: activity.InvocationCount,
		ErrorCount:      activity.ErrorCount,
	}
	if !out.BuiltIn {
		out.EnvironmentId = &activity.EnvironmentID
	}
	if activity.LastInvokedAt != nil {
		out.LastInvokedAt = protoTime(*activity.LastInvokedAt)
	}
	return out
}

func (s *DashboardAppService) dashboardAppAccess(mode string, deployment biz.AppCatalogDeployment) *v1.DashboardAppAccess {
	access := deployment.Access
	webApp := &v1.DashboardAppChannel{Enabled: access.WebAppEnabled}
	serviceAPI := &v1.DashboardAppChannel{Enabled: access.APIEnabled}
	webAppBase := normalizeBaseURL(s.webAppURL)
	if deployment.BuiltIn() {
		serviceAPI.Endpoint = difyServiceAPIBaseURL(s.serviceAPIURL, "/v1")
		if webAppBase != "" && access.WebAppCode != "" {
			webApp.Endpoint = webAppBase + "/" + builtInWebAppRoute(mode) + "/" + access.WebAppCode
		}
	} else {
		serviceAPI.Endpoint = normalizeDifyAPIBaseURL(s.serviceAPIURL)
		if webAppBase != "" && access.WebAppCode != "" {
			webApp.Endpoint = webAppBase + "/environment/" + environmentWebAppRoute(mode) + "/" + access.WebAppCode
		}
	}
	return &v1.DashboardAppAccess{
		WebApp:     webApp,
		ServiceApi: serviceAPI,
		Mcp:        s.dashboardAppMCP(access),
		Trigger:    dashboardAppTriggers(access.Triggers),
	}
}

const maskedMCPServerCode = "••••••"

// Matches the URL Studio shows, with the server code -- the credential -- masked.
func (s *DashboardAppService) dashboardAppMCP(access biz.AppCatalogAccess) *v1.DashboardAppMCPChannel {
	out := &v1.DashboardAppMCPChannel{Enabled: access.MCPEnabled}
	if base := difyServiceAPIBaseURL(s.serviceAPIURL, ""); access.MCPEnabled && base != "" {
		out.MaskedEndpoint = base + "/mcp/server/" + maskedMCPServerCode + "/mcp"
	}
	return out
}

func dashboardAppTriggers(triggers []biz.AppCatalogTrigger) *v1.DashboardAppTriggerChannel {
	out := &v1.DashboardAppTriggerChannel{Triggers: make([]*v1.DashboardAppTrigger, 0, len(triggers))}
	for _, trigger := range triggers {
		entry := &v1.DashboardAppTrigger{
			Type:   dashboardAppTriggerTypeToProto(trigger.Type),
			Title:  trigger.Title,
			Status: dashboardAppTriggerStatusToProto(trigger.Status),
		}
		if trigger.ProviderName != "" {
			entry.ProviderName = &trigger.ProviderName
		}
		out.Enabled = out.Enabled || entry.Status == v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_ENABLED
		out.Triggers = append(out.Triggers, entry)
	}
	return out
}

// Spelled as Dify's AppTriggerType, which reuses the trigger node types.
func dashboardAppTriggerTypeToProto(triggerType string) v1.DashboardAppTriggerType {
	switch triggerType {
	case "trigger-webhook":
		return v1.DashboardAppTriggerType_DASHBOARD_APP_TRIGGER_TYPE_WEBHOOK
	case "trigger-schedule":
		return v1.DashboardAppTriggerType_DASHBOARD_APP_TRIGGER_TYPE_SCHEDULE
	case "trigger-plugin":
		return v1.DashboardAppTriggerType_DASHBOARD_APP_TRIGGER_TYPE_PLUGIN
	default:
		return v1.DashboardAppTriggerType_DASHBOARD_APP_TRIGGER_TYPE_UNSPECIFIED
	}
}

// Spelled as Dify's AppTriggerStatus.
func dashboardAppTriggerStatusToProto(status string) v1.DashboardAppTriggerStatus {
	switch status {
	case "enabled":
		return v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_ENABLED
	case "disabled":
		return v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_DISABLED
	case "unauthorized":
		return v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_UNAUTHORIZED
	case "rate_limited":
		return v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_RATE_LIMITED
	default:
		return v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_UNSPECIFIED
	}
}

func builtInWebAppRoute(mode string) string {
	switch mode {
	case dashboardAppModeCompletion, dashboardAppModeWorkflow:
		return mode
	default:
		return dashboardAppModeChat
	}
}

func environmentWebAppRoute(mode string) string {
	if mode == dashboardAppModeAdvancedChat {
		return dashboardAppModeChat
	}
	return dashboardAppModeWorkflow
}

func dashboardAppDeploymentToProto(deployment biz.AppCatalogDeployment) *v1.DashboardAppDeployment {
	environment := dashboardAppEnvironmentToProto(deployment.AppCatalogEnvironment)
	out := &v1.DashboardAppDeployment{
		Environment:    environment.Environment,
		BuiltIn:        environment.BuiltIn,
		Status:         environment.Status,
		Version:        consoleWorkflowVersionToProto(deployment.Version),
		VersionsBehind: deployment.VersionsBehind,
	}
	if deployment.DeployedAt != nil {
		out.DeployedAt = protoTime(*deployment.DeployedAt)
	}
	return out
}

func dashboardAppToProto(item *biz.AppCatalogItem) *v1.DashboardApp {
	if item == nil {
		return nil
	}
	out := &v1.DashboardApp{
		AppId: item.AppID.String(),
		Name:  item.Name,
		Type:  dashboardAppTypeToProto(item.Mode),
		Icon: &v1.AppIcon{
			Type:       dashboardAppIconType(item.IconType),
			Value:      item.Icon,
			Background: item.IconBackground,
		},
		Workspace: &v1.NamedRef{
			Id:          item.WorkspaceID.String(),
			DisplayName: item.WorkspaceName,
		},
		CreatedAt:    protoTime(item.CreatedAt),
		Environments: make([]*v1.DashboardAppEnvironment, 0, len(item.Environments)),
	}
	for _, deployed := range item.Environments {
		out.Environments = append(out.Environments, dashboardAppEnvironmentToProto(deployed))
	}
	if item.Creator != nil {
		out.Creator = &v1.SimpleAccount{
			Id:    item.Creator.ID.String(),
			Name:  item.Creator.Name,
			Email: item.Creator.Email,
		}
	}
	return out
}

func dashboardAppInvocationsToProto(invocations *biz.AppCatalogInvocations) *v1.DashboardAppInvocations {
	if invocations == nil {
		return nil
	}
	out := &v1.DashboardAppInvocations{
		Total:        invocations.Total,
		Environments: make([]*v1.DashboardAppEnvironmentInvocations, 0, len(invocations.Environments)),
	}
	for _, environment := range invocations.Environments {
		entry := &v1.DashboardAppEnvironmentInvocations{
			BuiltIn: environment.EnvironmentID == "",
			Count:   environment.Count,
		}
		if !entry.BuiltIn {
			entry.Environment = &v1.NamedRef{Id: environment.EnvironmentID}
			if environment.Environment != nil {
				entry.Environment.DisplayName = environment.Environment.Name
			}
		}
		out.Environments = append(out.Environments, entry)
	}
	return out
}

func dashboardAppEnvironmentToProto(deployed biz.AppCatalogEnvironment) *v1.DashboardAppEnvironment {
	out := &v1.DashboardAppEnvironment{
		BuiltIn: deployed.BuiltIn(),
		Status:  appDeploymentStatusToProto(deployed.Status),
	}
	if !deployed.BuiltIn() {
		out.Environment = &v1.NamedRef{
			Id:          deployed.Environment.ID.String(),
			DisplayName: deployed.Environment.Name,
		}
	}
	return out
}

func appDeploymentStatusToProto(status biz.AppDeploymentStatus) v1.AppDeploymentStatus {
	switch status {
	case biz.AppDeploymentStatusRunning:
		return v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_RUNNING
	case biz.AppDeploymentStatusDeploying:
		return v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_DEPLOYING
	case biz.AppDeploymentStatusUndeploying:
		return v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_UNDEPLOYING
	case biz.AppDeploymentStatusFailed:
		return v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_FAILED
	case biz.AppDeploymentStatusAbnormal:
		return v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_ABNORMAL
	default:
		return v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_UNSPECIFIED
	}
}

// Dify leaves icon_type null on apps older than image icons; Studio reads anything but an image as an emoji.
func dashboardAppIconType(iconType string) string {
	if iconType == dashboardAppIconImage {
		return dashboardAppIconImage
	}
	return dashboardAppIconEmoji
}

// An unknown mode maps to UNSPECIFIED and the row is still returned: an app the
// console cannot label is the last one to hide from an administrator.
func dashboardAppTypeToProto(mode string) v1.AppType {
	switch mode {
	case dashboardAppModeChat:
		return v1.AppType_APP_TYPE_CHAT
	case dashboardAppModeAgentChat:
		return v1.AppType_APP_TYPE_AGENT_CHAT
	case dashboardAppModeCompletion:
		return v1.AppType_APP_TYPE_COMPLETION
	case dashboardAppModeAdvancedChat:
		return v1.AppType_APP_TYPE_ADVANCED_CHAT
	case dashboardAppModeWorkflow:
		return v1.AppType_APP_TYPE_WORKFLOW
	case dashboardAppModeAgent:
		return v1.AppType_APP_TYPE_AGENT
	default:
		return v1.AppType_APP_TYPE_UNSPECIFIED
	}
}

func dashboardAppModeFromProto(appType v1.AppType) string {
	switch appType {
	case v1.AppType_APP_TYPE_CHAT:
		return dashboardAppModeChat
	case v1.AppType_APP_TYPE_AGENT_CHAT:
		return dashboardAppModeAgentChat
	case v1.AppType_APP_TYPE_COMPLETION:
		return dashboardAppModeCompletion
	case v1.AppType_APP_TYPE_ADVANCED_CHAT:
		return dashboardAppModeAdvancedChat
	case v1.AppType_APP_TYPE_WORKFLOW:
		return dashboardAppModeWorkflow
	case v1.AppType_APP_TYPE_AGENT:
		return dashboardAppModeAgent
	default:
		return ""
	}
}

func dashboardAppStatusFromProto(filter v1.DashboardAppStatusFilter) (biz.AppDeploymentStatus, bool) {
	switch filter {
	case v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_RUNNING:
		return biz.AppDeploymentStatusRunning, true
	case v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_DEPLOYING:
		return biz.AppDeploymentStatusDeploying, true
	case v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_UNDEPLOYING:
		return biz.AppDeploymentStatusUndeploying, true
	case v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_FAILED:
		return biz.AppDeploymentStatusFailed, true
	case v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_ABNORMAL:
		return biz.AppDeploymentStatusAbnormal, true
	case v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_NOT_DEPLOYED:
		return biz.AppDeploymentStatusNone, true
	default:
		return "", false
	}
}

func dashboardAppSortFromProto(
	req *v1.ListAppsRequest,
) (biz.AppCatalogSortBy, biz.AppCatalogSortOrder, error) {
	if (req.SortBy == nil) != (req.SortOrder == nil) {
		return "", "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"sort_by and sort_order must be set together",
		)
	}
	if req.SortBy == nil {
		return "", "", nil
	}

	var sortBy biz.AppCatalogSortBy
	switch req.GetSortBy() {
	case v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_NAME:
		sortBy = biz.AppCatalogSortByName
	case v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_CREATED_AT:
		sortBy = biz.AppCatalogSortByCreatedAt
	case v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_INVOCATIONS:
		sortBy = biz.AppCatalogSortByInvocations
	default:
		return "", "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"invalid sort_by",
		)
	}

	var sortOrder biz.AppCatalogSortOrder
	switch req.GetSortOrder() {
	case v1.DashboardAppSortOrder_DASHBOARD_APP_SORT_ORDER_ASCENDING:
		sortOrder = biz.AppCatalogSortOrderAscending
	case v1.DashboardAppSortOrder_DASHBOARD_APP_SORT_ORDER_DESCENDING:
		sortOrder = biz.AppCatalogSortOrderDescending
	default:
		return "", "", errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"invalid sort_order",
		)
	}
	return sortBy, sortOrder, nil
}
