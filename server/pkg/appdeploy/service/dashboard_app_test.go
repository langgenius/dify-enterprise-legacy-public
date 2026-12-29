package service

import (
	"net/http"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestDashboardAppTypeMapsBothWaysForEveryKnownMode(t *testing.T) {
	modes := map[string]v1.AppType{
		"chat":          v1.AppType_APP_TYPE_CHAT,
		"agent-chat":    v1.AppType_APP_TYPE_AGENT_CHAT,
		"completion":    v1.AppType_APP_TYPE_COMPLETION,
		"advanced-chat": v1.AppType_APP_TYPE_ADVANCED_CHAT,
		"workflow":      v1.AppType_APP_TYPE_WORKFLOW,
		"agent":         v1.AppType_APP_TYPE_AGENT,
	}
	for mode, appType := range modes {
		t.Run(mode, func(t *testing.T) {
			require.Equal(t, appType, dashboardAppTypeToProto(mode))
			require.Equal(t, mode, dashboardAppModeFromProto(appType))
		})
	}
}

func TestDashboardAppOfAnUnknownKindIsStillListed(t *testing.T) {
	mapped := dashboardAppToProto(&biz.AppCatalogItem{
		AppID: uuid.New(),
		Name:  "something-new",
		Mode:  "mode-from-the-future",
	})
	require.NotNil(t, mapped)
	require.Equal(t, "something-new", mapped.GetName())
	require.Equal(t, v1.AppType_APP_TYPE_UNSPECIFIED, mapped.GetType())
}

func TestDashboardAppFilterRejectsAKindItCannotPlace(t *testing.T) {
	require.Empty(t, dashboardAppModeFromProto(v1.AppType_APP_TYPE_UNSPECIFIED))
	require.Empty(t, dashboardAppModeFromProto(v1.AppType(9999)))
}

func TestDashboardAppKeepsTheEmojiOfAnAppWithoutAnIconType(t *testing.T) {
	older := dashboardAppToProto(&biz.AppCatalogItem{IconType: "", Icon: "🤖"})
	require.Equal(t, "emoji", older.GetIcon().GetType())
	require.Equal(t, "🤖", older.GetIcon().GetValue())

	uploaded := dashboardAppToProto(&biz.AppCatalogItem{IconType: "image", Icon: "file-id"})
	require.Equal(t, "image", uploaded.GetIcon().GetType())
}

func TestDashboardAppToProtoCarriesOwnersAndAbsentOnes(t *testing.T) {
	appID := uuid.New()
	workspaceID := uuid.New()
	creatorID := uuid.New()
	createdAt := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)

	named := dashboardAppToProto(&biz.AppCatalogItem{
		AppID:          appID,
		Name:           "support-bot",
		Mode:           "workflow",
		IconType:       "emoji",
		Icon:           "🤖",
		IconBackground: "#E4FBCC",
		WorkspaceID:    workspaceID,
		WorkspaceName:  "Customer Support",
		Creator:        &biz.AppCatalogCreator{ID: creatorID, Name: "Ada", Email: "ada@example.com"},
		CreatedAt:      createdAt,
	})
	require.Equal(t, appID.String(), named.GetAppId())
	require.Equal(t, workspaceID.String(), named.GetWorkspace().GetId())
	require.Equal(t, "Customer Support", named.GetWorkspace().GetDisplayName())
	require.Equal(t, "emoji", named.GetIcon().GetType())
	require.Equal(t, "🤖", named.GetIcon().GetValue())
	require.Equal(t, "#E4FBCC", named.GetIcon().GetBackground())
	require.Equal(t, creatorID.String(), named.GetCreator().GetId())
	require.Equal(t, createdAt, named.GetCreatedAt().AsTime())

	orphaned := dashboardAppToProto(&biz.AppCatalogItem{
		AppID:       appID,
		Name:        "orphan",
		WorkspaceID: workspaceID,
	})
	require.Nil(t, orphaned.GetCreator(), "a departed creator is absent, never an internal id")
	require.Empty(t, orphaned.GetWorkspace().GetDisplayName())
	require.Equal(t, workspaceID.String(), orphaned.GetWorkspace().GetId())
}

func TestDashboardAppToProtoCarriesEveryEnvironmentWithBuiltInUnnamed(t *testing.T) {
	prod := &biz.Environment{ID: uuid.New(), Name: "prod"}

	mapped := dashboardAppToProto(&biz.AppCatalogItem{
		AppID: uuid.New(),
		Environments: []biz.AppCatalogEnvironment{
			{Status: biz.AppDeploymentStatusRunning},
			{Environment: prod, Status: biz.AppDeploymentStatusFailed},
		},
	})
	require.Len(t, mapped.GetEnvironments(), 2)
	builtIn, deployed := mapped.GetEnvironments()[0], mapped.GetEnvironments()[1]
	require.True(t, builtIn.GetBuiltIn())
	require.Nil(t, builtIn.GetEnvironment())
	require.Equal(t, v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_RUNNING, builtIn.GetStatus())
	require.False(t, deployed.GetBuiltIn())
	require.Equal(t, prod.ID.String(), deployed.GetEnvironment().GetId())
	require.Equal(t, "prod", deployed.GetEnvironment().GetDisplayName())
	require.Equal(t, v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_FAILED, deployed.GetStatus())

	undeployed := dashboardAppToProto(&biz.AppCatalogItem{AppID: uuid.New()})
	require.NotNil(t, undeployed.GetEnvironments(), "an app that runs nowhere still sends the list")
	require.Empty(t, undeployed.GetEnvironments())
}

func TestAppDeploymentStatusMapsEveryStatus(t *testing.T) {
	statuses := map[biz.AppDeploymentStatus]v1.AppDeploymentStatus{
		biz.AppDeploymentStatusRunning:     v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_RUNNING,
		biz.AppDeploymentStatusDeploying:   v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_DEPLOYING,
		biz.AppDeploymentStatusUndeploying: v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_UNDEPLOYING,
		biz.AppDeploymentStatusFailed:      v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_FAILED,
		biz.AppDeploymentStatusAbnormal:    v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_ABNORMAL,
	}
	for status, want := range statuses {
		require.Equal(t, want, appDeploymentStatusToProto(status))
	}
}

func TestDashboardAppStatusFilterMapsEveryChoice(t *testing.T) {
	filters := map[v1.DashboardAppStatusFilter]biz.AppDeploymentStatus{
		v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_RUNNING:      biz.AppDeploymentStatusRunning,
		v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_DEPLOYING:    biz.AppDeploymentStatusDeploying,
		v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_UNDEPLOYING:  biz.AppDeploymentStatusUndeploying,
		v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_FAILED:       biz.AppDeploymentStatusFailed,
		v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_ABNORMAL:     biz.AppDeploymentStatusAbnormal,
		v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_NOT_DEPLOYED: biz.AppDeploymentStatusNone,
	}
	for filter, want := range filters {
		got, ok := dashboardAppStatusFromProto(filter)
		require.True(t, ok, filter.String())
		require.Equal(t, want, got)
	}
	require.Len(t, filters, len(v1.DashboardAppStatusFilter_name)-1, "every choice but unspecified is mapped")
}

func TestListAppsRejectsAMalformedRequestBeforeReadingAnything(t *testing.T) {
	service := NewDashboardAppService(nil, "", "")

	tests := map[string]*v1.ListAppsRequest{
		"a workspace id that is not one": {WorkspaceIds: []string{"not-a-uuid"}},
		"an app type with no mode": {
			AppTypes: []v1.AppType{v1.AppType_APP_TYPE_UNSPECIFIED},
		},
		"a status with no meaning": {
			Statuses: []v1.DashboardAppStatusFilter{v1.DashboardAppStatusFilter_DASHBOARD_APP_STATUS_FILTER_UNSPECIFIED},
		},
		"half a sort": {
			SortBy: v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_NAME.Enum(),
		},
	}
	for name, req := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := service.ListApps(t.Context(), req)
			require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
		})
	}
}

func TestDashboardAppSortFromProto(t *testing.T) {
	tests := map[string]struct {
		req       *v1.ListAppsRequest
		wantBy    biz.AppCatalogSortBy
		wantOrder biz.AppCatalogSortOrder
		wantError bool
	}{
		"leaves the default to the use case": {
			req: &v1.ListAppsRequest{},
		},
		"maps name ascending": {
			req: &v1.ListAppsRequest{
				SortBy:    v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_NAME.Enum(),
				SortOrder: v1.DashboardAppSortOrder_DASHBOARD_APP_SORT_ORDER_ASCENDING.Enum(),
			},
			wantBy:    biz.AppCatalogSortByName,
			wantOrder: biz.AppCatalogSortOrderAscending,
		},
		"maps creation time descending": {
			req: &v1.ListAppsRequest{
				SortBy:    v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_CREATED_AT.Enum(),
				SortOrder: v1.DashboardAppSortOrder_DASHBOARD_APP_SORT_ORDER_DESCENDING.Enum(),
			},
			wantBy:    biz.AppCatalogSortByCreatedAt,
			wantOrder: biz.AppCatalogSortOrderDescending,
		},
		"maps invocations descending": {
			req: &v1.ListAppsRequest{
				SortBy:    v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_INVOCATIONS.Enum(),
				SortOrder: v1.DashboardAppSortOrder_DASHBOARD_APP_SORT_ORDER_DESCENDING.Enum(),
			},
			wantBy:    biz.AppCatalogSortByInvocations,
			wantOrder: biz.AppCatalogSortOrderDescending,
		},
		"rejects an incomplete pair": {
			req: &v1.ListAppsRequest{
				SortBy: v1.DashboardAppSortBy_DASHBOARD_APP_SORT_BY_NAME.Enum(),
			},
			wantError: true,
		},
		"rejects an order without a column": {
			req: &v1.ListAppsRequest{
				SortOrder: v1.DashboardAppSortOrder_DASHBOARD_APP_SORT_ORDER_ASCENDING.Enum(),
			},
			wantError: true,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			gotBy, gotOrder, err := dashboardAppSortFromProto(tt.req)
			if tt.wantError {
				require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantBy, gotBy)
			require.Equal(t, tt.wantOrder, gotOrder)
		})
	}
}

func TestDashboardAppDeploymentCarriesVersionAndTime(t *testing.T) {
	prod := &biz.Environment{ID: uuid.New(), Name: "prod"}
	number := int32(10)
	behind := uint32(2)
	deployedAt := time.Date(2026, 6, 20, 8, 0, 0, 0, time.UTC)

	mapped := dashboardAppDeploymentToProto(biz.AppCatalogDeployment{
		AppCatalogEnvironment: biz.AppCatalogEnvironment{Environment: prod, Status: biz.AppDeploymentStatusRunning},
		Version:               &biz.ConsoleWorkflowVersion{ID: uuid.New(), VersionNumber: &number},
		VersionsBehind:        &behind,
		DeployedAt:            &deployedAt,
	})
	require.False(t, mapped.GetBuiltIn())
	require.Equal(t, "prod", mapped.GetEnvironment().GetDisplayName())
	require.Equal(t, v1.AppDeploymentStatus_APP_DEPLOYMENT_STATUS_RUNNING, mapped.GetStatus())
	require.Equal(t, int32(10), mapped.GetVersion().GetVersionNumber())
	require.Equal(t, uint32(2), mapped.GetVersionsBehind())
	require.Equal(t, deployedAt, mapped.GetDeployedAt().AsTime())

	failed := dashboardAppDeploymentToProto(biz.AppCatalogDeployment{
		AppCatalogEnvironment: biz.AppCatalogEnvironment{Environment: prod, Status: biz.AppDeploymentStatusFailed},
	})
	require.Nil(t, failed.Version)
	require.Nil(t, failed.VersionsBehind, "an unplaced version is not the latest one")
	require.Nil(t, failed.DeployedAt)
}

func TestGetAppRejectsAnIDThatIsNotOne(t *testing.T) {
	_, err := NewDashboardAppService(nil, "", "").GetApp(t.Context(), &v1.GetAppRequest{AppId: "not-a-uuid"})
	require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
}

func TestDashboardAppAccessSpellsEachEnvironmentsEndpoints(t *testing.T) {
	service := NewDashboardAppService(nil, "https://api.example.com/v1/", "https://web.example.com/")
	builtIn := biz.AppCatalogDeployment{Access: biz.AppCatalogAccess{WebAppEnabled: true, WebAppCode: "abc", APIEnabled: false}}
	prod := biz.AppCatalogDeployment{
		AppCatalogEnvironment: biz.AppCatalogEnvironment{Environment: &biz.Environment{ID: uuid.New()}},
		Access:                biz.AppCatalogAccess{WebAppEnabled: false, WebAppCode: "xyz", APIEnabled: true},
	}

	access := service.dashboardAppAccess(dashboardAppModeAgentChat, builtIn)
	require.True(t, access.GetWebApp().GetEnabled())
	require.Equal(t, "https://web.example.com/chat/abc", access.GetWebApp().GetEndpoint())
	require.False(t, access.GetServiceApi().GetEnabled())
	require.Equal(t, "https://api.example.com/v1", access.GetServiceApi().GetEndpoint())

	access = service.dashboardAppAccess(dashboardAppModeWorkflow, builtIn)
	require.Equal(t, "https://web.example.com/workflow/abc", access.GetWebApp().GetEndpoint())

	access = service.dashboardAppAccess(dashboardAppModeAdvancedChat, prod)
	require.False(t, access.GetWebApp().GetEnabled())
	require.Equal(t, "https://web.example.com/environment/chat/xyz", access.GetWebApp().GetEndpoint())
	require.True(t, access.GetServiceApi().GetEnabled())
	require.Equal(t, "https://api.example.com/v2", access.GetServiceApi().GetEndpoint())

	prod.Access.WebAppCode = ""
	access = service.dashboardAppAccess(dashboardAppModeWorkflow, prod)
	require.Empty(t, access.GetWebApp().GetEndpoint(), "no site yet means nothing to link, not a half URL")
	require.False(t, access.GetMcp().GetEnabled())
	require.Empty(t, access.GetMcp().GetMaskedEndpoint())
	require.False(t, access.GetTrigger().GetEnabled())
	require.Empty(t, access.GetTrigger().GetTriggers())
}

func TestDashboardAppAccessMasksMCPAndReadsTriggers(t *testing.T) {
	service := NewDashboardAppService(nil, "https://api.example.com/v1/", "https://web.example.com/")
	builtIn := biz.AppCatalogDeployment{Access: biz.AppCatalogAccess{
		MCPEnabled: true,
		Triggers: []biz.AppCatalogTrigger{
			{Type: "trigger-schedule", Title: "Daily", Status: "disabled"},
			{Type: "trigger-plugin", Title: "Mentioned", ProviderName: "slack", Status: "enabled"},
			{Type: "unknown", Title: "Legacy", Status: "paused"},
		},
	}}

	access := service.dashboardAppAccess(dashboardAppModeWorkflow, builtIn)
	require.True(t, access.GetMcp().GetEnabled())
	require.Equal(t, "https://api.example.com/mcp/server/••••••/mcp", access.GetMcp().GetMaskedEndpoint())

	trigger := access.GetTrigger()
	require.True(t, trigger.GetEnabled(), "one enabled trigger is enough to start the app")
	require.Len(t, trigger.GetTriggers(), 3)
	require.Equal(t, v1.DashboardAppTriggerType_DASHBOARD_APP_TRIGGER_TYPE_SCHEDULE, trigger.GetTriggers()[0].GetType())
	require.Equal(t, v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_DISABLED, trigger.GetTriggers()[0].GetStatus())
	require.Nil(t, trigger.GetTriggers()[0].ProviderName)
	require.Equal(t, "slack", trigger.GetTriggers()[1].GetProviderName())
	require.Equal(t, v1.DashboardAppTriggerType_DASHBOARD_APP_TRIGGER_TYPE_UNSPECIFIED, trigger.GetTriggers()[2].GetType())
	require.Equal(t, v1.DashboardAppTriggerStatus_DASHBOARD_APP_TRIGGER_STATUS_UNSPECIFIED, trigger.GetTriggers()[2].GetStatus())

	builtIn.Access.Triggers = builtIn.Access.Triggers[:1]
	require.False(t, service.dashboardAppAccess(dashboardAppModeWorkflow, builtIn).GetTrigger().GetEnabled())
}

func TestDashboardAppEnvironmentActivityLeavesBuiltInUnnamed(t *testing.T) {
	lastInvokedAt := time.Date(2026, 6, 20, 8, 0, 0, 0, time.UTC)
	builtIn := dashboardAppEnvironmentActivityToProto(biz.AppEnvironmentActivity{InvocationCount: 3, ErrorCount: 1, LastInvokedAt: &lastInvokedAt})
	require.True(t, builtIn.GetBuiltIn())
	require.Nil(t, builtIn.EnvironmentId)
	require.Equal(t, int64(3), builtIn.GetInvocationCount())
	require.Equal(t, int64(1), builtIn.GetErrorCount())
	require.Equal(t, lastInvokedAt, builtIn.GetLastInvokedAt().AsTime())

	prodID := uuid.NewString()
	prod := dashboardAppEnvironmentActivityToProto(biz.AppEnvironmentActivity{EnvironmentID: prodID})
	require.False(t, prod.GetBuiltIn())
	require.Equal(t, prodID, prod.GetEnvironmentId())
	require.Nil(t, prod.LastInvokedAt)
}

func TestGetAppActivityRejectsAnIDThatIsNotOne(t *testing.T) {
	_, err := NewDashboardAppService(nil, "", "").GetAppActivity(t.Context(), &v1.GetAppActivityRequest{AppId: "not-a-uuid"})
	require.Equal(t, http.StatusBadRequest, int(kratoserrors.Code(err)))
}

func TestDashboardAppInvocationsNameEachEnvironmentTheyCanAndLeaveBuiltInUnnamed(t *testing.T) {
	prod := &biz.Environment{ID: uuid.New(), Name: "prod"}
	gone := uuid.NewString()

	out := dashboardAppInvocationsToProto(&biz.AppCatalogInvocations{
		Total: 7,
		Environments: []biz.AppCatalogEnvironmentInvocations{
			{EnvironmentID: "", Count: 1},
			{EnvironmentID: prod.ID.String(), Environment: prod, Count: 4},
			{EnvironmentID: gone, Count: 2},
		},
	})

	require.Equal(t, int64(7), out.GetTotal())
	require.True(t, out.GetEnvironments()[0].GetBuiltIn())
	require.Nil(t, out.GetEnvironments()[0].Environment)
	require.Equal(t, "prod", out.GetEnvironments()[1].GetEnvironment().GetDisplayName())
	require.Equal(t, gone, out.GetEnvironments()[2].GetEnvironment().GetId())
	require.Empty(t, out.GetEnvironments()[2].GetEnvironment().GetDisplayName())
	require.Nil(t, dashboardAppInvocationsToProto(nil))
}
