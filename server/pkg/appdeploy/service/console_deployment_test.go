package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type consoleDeploymentWorkflowUsecase struct {
	workflow.WorkflowUsecase
	versions []*workflow.DifyWorkflow
}

func (u *consoleDeploymentWorkflowUsecase) ListByApp(_ context.Context, _, _ uuid.UUID) ([]*workflow.DifyWorkflow, error) {
	return u.versions, nil
}

func TestWorkflowPrecheckResponseReportsCompatibilityFailures(t *testing.T) {
	response, err := workflowPrecheckResponse(&biz.RuntimeCompatibilityError{
		UnsupportedNodes: []biz.UnsupportedNode{{
			ID:    "knowledge-1",
			Type:  "knowledge-retrieval",
			Title: "查产品知识库",
		}},
		UnsupportedToolProviders: []biz.UnsupportedNode{{
			ID:    "tool-1",
			Type:  "tool",
			Title: "搜索 Notion 页面",
			Provider: &biz.NodeProvider{
				ProviderID:   "modelcontextprotocol/server",
				ProviderType: "mcp",
				ProviderName: "MCP Server",
			},
		}},
	})
	require.NoError(t, err)
	require.Len(t, response.GetUnsupportedNodes(), 2)

	node := response.GetUnsupportedNodes()[0]
	require.Equal(t, "knowledge-1", node.GetId())
	require.Equal(t, "knowledge-retrieval", node.GetType())
	require.Equal(t, "查产品知识库", node.GetTitle())
	require.Nil(t, node.GetProvider())

	tool := response.GetUnsupportedNodes()[1]
	require.Equal(t, "tool-1", tool.GetId())
	require.Equal(t, "tool", tool.GetType())
	require.Equal(t, "搜索 Notion 页面", tool.GetTitle())
	require.Equal(t, "mcp", tool.GetProvider().GetProviderType())
	require.Equal(t, "MCP Server", tool.GetProvider().GetProviderName())
}

func TestWorkflowPrecheckResponseCarriesPluginTriggerProvider(t *testing.T) {
	response, err := workflowPrecheckResponse(&biz.RuntimeCompatibilityError{
		UnsupportedNodes: []biz.UnsupportedNode{
			{
				ID:    "trigger-1",
				Type:  "trigger-plugin",
				Title: "收到 Slack 消息",
				Provider: &biz.NodeProvider{
					PluginID:     "langgenius/slack",
					ProviderID:   "slack",
					ProviderType: "trigger",
					ProviderName: "slack",
				},
			},
			{ID: "human-1", Type: "human-input", Title: "人工确认"},
		},
	})
	require.NoError(t, err)

	trigger := response.GetUnsupportedNodes()[0]
	require.Equal(t, "langgenius/slack", trigger.GetProvider().GetPluginId())
	require.Equal(t, "slack", trigger.GetProvider().GetProviderId())
	require.Equal(t, "trigger", trigger.GetProvider().GetProviderType())
	require.Equal(t, "slack", trigger.GetProvider().GetProviderName())
	require.Nil(t, response.GetUnsupportedNodes()[1].GetProvider())
}

func TestWorkflowPrecheckResponseCarriesWorkflowAsToolPaths(t *testing.T) {
	appID := uuid.New()
	rootWorkflowID := uuid.New()
	childWorkflowID := uuid.New()
	root := biz.WorkflowScope{AppID: appID, WorkflowID: rootWorkflowID, Name: "Finance APP", Root: true}
	child := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: childWorkflowID, Name: "Workflow B"}
	response, err := workflowPrecheckResponse(&biz.RuntimeCompatibilityError{
		UnsupportedNodes: []biz.UnsupportedNode{
			{ID: "root-node"},
			{ID: "child-node", Paths: []biz.WorkflowPath{{Workflows: []biz.WorkflowScope{root, child}}}},
		},
	})
	require.NoError(t, err)

	require.Nil(t, response.GetUnsupportedNodes()[0].GetWorkflowAsToolDependency())
	path := response.GetUnsupportedNodes()[1].GetWorkflowAsToolDependency().GetPaths()[0]
	require.Equal(t, appID.String(), path.GetWorkflows()[0].GetAppId())
	require.Equal(t, rootWorkflowID.String(), path.GetWorkflows()[0].GetWorkflowId())
	require.Equal(t, "Finance APP", path.GetWorkflows()[0].GetName())
	require.Equal(t, childWorkflowID.String(), path.GetWorkflows()[1].GetWorkflowId())
	require.Equal(t, "Workflow B", path.GetWorkflows()[1].GetName())
}

func TestWorkflowPrecheckJSONContractKeepsUnsupportedNodesEnvelope(t *testing.T) {
	root := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Finance APP", Root: true}
	child := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Workflow B"}
	response, err := workflowPrecheckResponse(&biz.RuntimeCompatibilityError{
		UnsupportedNodes: []biz.UnsupportedNode{{
			ID:    "knowledge-1",
			Type:  "knowledge-retrieval",
			Title: "Knowledge Retrieval",
			Paths: []biz.WorkflowPath{{Workflows: []biz.WorkflowScope{root, child}}},
		}},
	})
	require.NoError(t, err)

	payload, err := protojson.Marshal(response)

	require.NoError(t, err)
	require.JSONEq(t, `{
  "unsupported_nodes": [{
    "id": "knowledge-1",
    "type": "knowledge-retrieval",
    "title": "Knowledge Retrieval",
    "workflow_as_tool_dependency": {
      "paths": [{
        "workflows": [{
          "app_id": "`+root.AppID.String()+`",
          "workflow_id": "`+root.WorkflowID.String()+`",
          "name": "Finance APP"
        }, {
          "app_id": "`+child.AppID.String()+`",
          "workflow_id": "`+child.WorkflowID.String()+`",
          "name": "Workflow B"
        }]
      }]
    }
  }]
}`, string(payload))
}

func TestWorkflowPrecheckResponseReportsEmptyListsWhenDeployable(t *testing.T) {
	response, err := workflowPrecheckResponse(nil)
	require.NoError(t, err)
	require.Empty(t, response.GetUnsupportedNodes())
}

func TestWorkflowScopeToProtoMapsIconMetadata(t *testing.T) {
	iconURL := "https://assets.example.com/workflow.svg"
	converted := workflowScopeToProto(biz.WorkflowScope{
		AppID:          uuid.New(),
		WorkflowID:     uuid.New(),
		Name:           "Workflow B",
		Icon:           "robot",
		IconBackground: "#E4FBCC",
		IconType:       "emoji",
		IconURL:        iconURL,
	})

	require.Equal(t, "robot", converted.GetIcon())
	require.Equal(t, "#E4FBCC", converted.GetIconBackground())
	require.Equal(t, "emoji", converted.GetIconType())
	require.Equal(t, iconURL, converted.GetIconUrl())
	require.NotNil(t, converted.IconUrl)
	require.Nil(t, workflowScopeToProto(biz.WorkflowScope{}).IconUrl)
}

func TestWorkflowPrecheckResponseMapsSourceFailuresToHTTP(t *testing.T) {
	_, err := workflowPrecheckResponse(biz.ErrSourceVersionNotFound)
	apiError := kratoserrors.FromError(err)
	require.Equal(t, int32(404), apiError.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_FOUND.String(), apiError.Reason)

	_, err = workflowPrecheckResponse(biz.ErrSourceVersionNotDeployable)
	apiError = kratoserrors.FromError(err)
	require.Equal(t, int32(422), apiError.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_WORKFLOW_NOT_DEPLOYABLE.String(), apiError.Reason)
}

func TestMapConsoleDeploymentQueryErrorHidesWorkflowListFailure(t *testing.T) {
	err := mapConsoleDeploymentQueryError(biz.ErrConsoleDeploymentWorkflowList)
	apiError := kratoserrors.FromError(err)
	require.Equal(t, int32(500), apiError.Code)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_INTERNAL.String(), apiError.Reason)
}

func TestConsoleDeploymentServiceListAppEnvironmentsExcludesFailedEnvironments(t *testing.T) {
	consoleDB := newConsoleTestDB(t)
	principal := consoleDB.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := consoleDB.seedApp(t, principal.tenantID)
	repos := newServiceTestRepos(t)

	readyEnvironment := createDeploymentGroupingEnvironment(t, repos, "ready")
	failedEnvironment := createDeploymentGroupingEnvironment(t, repos, "failed")
	require.NoError(t, repos.environments.CASStatus(
		t.Context(),
		failedEnvironment.ID,
		failedEnvironment.Version,
		appdeploy.EnvironmentStatusFailed,
		"bootstrap failed",
		&biz.EnvironmentError{Code: "BOOTSTRAP_FAILED", Message: "bootstrap failed"},
	))

	states := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	environmentQuery := biz.NewEnvironmentQueryUsecase(repos.environments, biz.EnvironmentPlacement{})
	instances := biz.NewInstanceStateResolver(
		appdeploydata.NewRunnerRepo(consoleDB.enterprise),
		appdeploydata.NewRevisionRetirementRepo(consoleDB.enterprise),
		biz.DefaultInstanceStateThresholds(),
	)
	query := biz.NewConsoleDeploymentQueryUsecase(
		states, nil, nil, environmentQuery,
		instances, nil,
	)
	service := NewConsoleDeploymentService(
		nil,
		query,
		nil,
		environmentQuery,
	)

	response, err := service.ListAppEnvironments(
		newConsoleContext(t, consoleDB, principal, appID.String()),
		&v1.ListAppEnvironmentsRequest{AppId: appID.String()},
	)
	require.NoError(t, err)
	require.Len(t, response.GetData(), 1)
	require.Equal(t, readyEnvironment.ID.String(), response.GetData()[0].GetId())
}

func TestConsoleDeploymentServiceListEnvironmentDeploymentsShowsRelevantStates(t *testing.T) {
	consoleDB := newConsoleTestDB(t)
	principal := consoleDB.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := consoleDB.seedApp(t, principal.tenantID)
	repos := newServiceTestRepos(t)

	failedEnvironment := createDeploymentGroupingEnvironment(t, repos, "failed-first-deploy")
	failedSourceVersionID := createDeploymentGroupingRevision(
		t,
		repos,
		principal.tenantID,
		appID,
		failedEnvironment.ID,
		appdeploy.RevisionStatusFailed,
	)
	historicalEnvironment := createDeploymentGroupingEnvironment(t, repos, "historically-deployed")
	createDeploymentGroupingRevision(
		t,
		repos,
		principal.tenantID,
		appID,
		historicalEnvironment.ID,
		appdeploy.RevisionStatusApplied,
	)
	unusedEnvironment := createDeploymentGroupingEnvironment(t, repos, "never-deployed")
	notReadyEnvironment := createDeploymentGroupingEnvironment(t, repos, "pending")
	require.NoError(t, repos.environments.CASStatus(
		t.Context(),
		notReadyEnvironment.ID,
		notReadyEnvironment.Version,
		appdeploy.EnvironmentStatusPending,
		"",
		nil,
	))

	states := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	environmentQuery := biz.NewEnvironmentQueryUsecase(repos.environments, biz.EnvironmentPlacement{})
	workflows := &consoleDeploymentWorkflowUsecase{versions: []*workflow.DifyWorkflow{
		{ID: failedSourceVersionID.String(), Version: "2026-07-02", MarkedName: "failed"},
	}}
	webAppSettingRepo := appdeploydata.NewEnvironmentWebAppSettingRepo(consoleDB.enterprise)
	apiSettingRepo := appdeploydata.NewEnvironmentAPISettingRepo(consoleDB.enterprise)
	now := time.Now().UTC()
	createDefaultEnvironmentWebAppSettingInTx(t, webAppSettingRepo, &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      principal.tenantID,
		AppID:         appID,
		EnvironmentID: failedEnvironment.ID,
		AppCode:       "env-" + uuid.NewString(),
		Enabled:       true,
		Mode:          access.ModePrivateAll,
		CreatedAt:     now,
		UpdatedAt:     now,
	})
	setEnvironmentAPISettingInTx(t, apiSettingRepo, biz.DeploymentRef{
		TenantID:      principal.tenantID,
		AppID:         appID,
		EnvironmentID: failedEnvironment.ID,
	}, true)
	instances := biz.NewInstanceStateResolver(
		appdeploydata.NewRunnerRepo(consoleDB.enterprise),
		appdeploydata.NewRevisionRetirementRepo(consoleDB.enterprise),
		biz.DefaultInstanceStateThresholds(),
	)
	query := biz.NewConsoleDeploymentQueryUsecase(
		states,
		biz.NewEnvironmentWebAppSettingUsecase(webAppSettingRepo, repos.environments, nil),
		biz.NewEnvironmentAPISettingUsecase(apiSettingRepo, repos.environments, nil),
		environmentQuery,
		instances,
		workflows,
	)
	service := NewConsoleDeploymentService(
		nil,
		query,
		nil,
		environmentQuery,
	)

	response, err := service.ListEnvironmentDeployments(
		newConsoleContext(t, consoleDB, principal, appID.String()),
		&v1.ListEnvironmentDeploymentsRequest{AppId: appID.String()},
	)
	require.NoError(t, err)
	require.Len(t, response.GetEnvironmentDeployments(), 1)
	require.Equal(t, failedEnvironment.ID.String(), response.GetEnvironmentDeployments()[0].GetEnvironment().GetId())
	deployment, err := repos.deployments.GetByRef(t.Context(), biz.DeploymentRef{
		TenantID: principal.tenantID, AppID: appID, EnvironmentID: failedEnvironment.ID,
	})
	require.NoError(t, err)
	require.Equal(t, deployment.ID.String(), response.GetEnvironmentDeployments()[0].GetDeploymentId())
	require.NotEqual(t, failedEnvironment.ID.String(), response.GetEnvironmentDeployments()[0].GetDeploymentId())

	rowsByEnvironmentID := make(map[string]*v1.EnvironmentDeployment, len(response.GetEnvironmentDeployments()))
	for _, row := range response.GetEnvironmentDeployments() {
		rowsByEnvironmentID[row.GetEnvironment().GetId()] = row
	}
	failedRow := rowsByEnvironmentID[failedEnvironment.ID.String()]
	require.NotNil(t, failedRow)
	require.Equal(t, failedEnvironment.Description, failedRow.GetEnvironment().GetDescription())
	require.Equal(t, v1.RuntimeState_RUNTIME_STATE_UNDEPLOYED, failedRow.GetDeployment().GetRuntimeState())
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_FAILED, failedRow.GetDeployment().GetLatestOperation().GetStatus())
	require.NotNil(t, failedRow.GetAccess())
	require.True(t, failedRow.GetAccess().GetEnableSite())
	require.True(t, failedRow.GetAccess().GetEnableApi())
	require.NotContains(t, rowsByEnvironmentID, historicalEnvironment.ID.String())
	require.NotContains(t, rowsByEnvironmentID, unusedEnvironment.ID.String())
	require.NotContains(t, rowsByEnvironmentID, notReadyEnvironment.ID.String())

	single, err := service.GetEnvironmentDeployment(
		newConsoleContext(t, consoleDB, principal, appID.String()),
		&v1.GetEnvironmentDeploymentRequest{
			AppId:         appID.String(),
			EnvironmentId: failedEnvironment.ID.String(),
		},
	)
	require.NoError(t, err)
	require.Equal(t, failedRow, single.GetEnvironmentDeployment())

	_, err = service.GetEnvironmentDeployment(
		newConsoleContext(t, consoleDB, principal, appID.String()),
		&v1.GetEnvironmentDeploymentRequest{
			AppId:         appID.String(),
			EnvironmentId: historicalEnvironment.ID.String(),
		},
	)
	require.Equal(t, 404, kratoserrors.Code(err))
}

func TestEnvironmentDeploymentOperationToProtoProjectsOperation(t *testing.T) {
	requestedAt := time.Date(2026, time.July, 17, 10, 42, 3, 0, time.UTC)
	sourceVersionID := uuid.New()
	operatorID := uuid.New()
	operation := &biz.ConsoleDeploymentOperation{
		ID:         uuid.New(),
		Type:       biz.DeploymentOperationTypeDeploy,
		Status:     biz.DeploymentOperationStatusDeploying,
		ActivityAt: requestedAt,
		Operator: &biz.ConsoleDeploymentOperator{
			Type:        biz.DeploymentOperatorTypeAccount,
			ID:          &operatorID,
			DisplayName: "Ming",
		},
		TargetVersion: &biz.ConsoleWorkflowVersion{ID: sourceVersionID},
	}
	got := consoleDeploymentOperationToProto(operation)

	require.Equal(t, v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_DEPLOY, got.GetType())
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS, got.GetStatus())
	require.Equal(t, sourceVersionID.String(), got.GetTargetVersion().GetId())
	require.Equal(t, v1.OperatorType_OPERATOR_TYPE_ACCOUNT, got.GetOperator().GetType())
	require.Equal(t, "Ming", got.GetOperator().GetDisplayName())
	require.Equal(t, unixSeconds(requestedAt), got.GetActivityAt())
}

func TestDeploymentOperationReceiptToProto(t *testing.T) {
	deploying := &biz.DeploymentRevision{
		ID:          uuid.New(),
		OperationID: uuid.New(),
		Status:      appdeploy.RevisionStatusPreparing,
		Target:      &biz.DeploymentTarget{},
	}
	undeploying := &biz.DeploymentRevision{
		ID:          uuid.New(),
		OperationID: uuid.New(),
		Status:      appdeploy.RevisionStatusReady,
	}
	undeployed := &biz.DeploymentRevision{
		ID:          uuid.New(),
		OperationID: uuid.New(),
		Status:      appdeploy.RevisionStatusApplied,
	}

	for _, tt := range []struct {
		name       string
		revision   *biz.DeploymentRevision
		wantType   v1.DeploymentOperationType
		wantStatus v1.DeploymentOperationStatus
	}{
		{
			name:       "deploy preparing",
			revision:   deploying,
			wantType:   v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_DEPLOY,
			wantStatus: v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS,
		},
		{
			name:       "undeploy ready",
			revision:   undeploying,
			wantType:   v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_UNDEPLOY,
			wantStatus: v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS,
		},
		{
			name:       "undeploy succeeded",
			revision:   undeployed,
			wantType:   v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_UNDEPLOY,
			wantStatus: v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_SUCCEEDED,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := deploymentOperationReceiptToProto(tt.revision)
			require.Equal(t, tt.revision.OperationID.String(), got.GetId())
			require.Equal(t, tt.wantType, got.GetType())
			require.Equal(t, tt.wantStatus, got.GetStatus())
		})
	}
}

func TestDeploymentStateToProtoIncludesLatestOperation(t *testing.T) {
	operationID := uuid.New()
	sourceVersionID := uuid.New()
	operatorID := uuid.New()
	finalizedAt := time.Now().UTC()
	state := biz.ConsoleDeploymentState{
		RuntimeState: appdeploy.InstanceStateUndeployed,
		LatestOperation: &biz.ConsoleDeploymentOperation{
			ID:         operationID,
			Type:       biz.DeploymentOperationTypeDeploy,
			Status:     biz.DeploymentOperationStatusFailed,
			ActivityAt: finalizedAt,
			Operator: &biz.ConsoleDeploymentOperator{
				Type:        biz.DeploymentOperatorTypeAccount,
				ID:          &operatorID,
				DisplayName: "Ming",
			},
			TargetVersion: &biz.ConsoleWorkflowVersion{ID: sourceVersionID},
		},
	}
	got := consoleDeploymentStateToProto(state)
	require.Equal(t, v1.RuntimeState_RUNTIME_STATE_UNDEPLOYED, got.GetRuntimeState())
	require.Equal(t, operationID.String(), got.GetLatestOperation().GetId())
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_FAILED, got.GetLatestOperation().GetStatus())
	require.Equal(t, sourceVersionID.String(), got.GetLatestOperation().GetTargetVersion().GetId())
	require.Equal(t, operatorID.String(), got.GetLatestOperation().GetOperator().GetId())
	require.Equal(t, "Ming", got.GetLatestOperation().GetOperator().GetDisplayName())
	require.Equal(t, unixSeconds(finalizedAt), got.GetLatestOperation().GetActivityAt())
}

func TestConsoleDeploymentStateToProtoMapsResolvedVersion(t *testing.T) {
	currentSourceVersionID := uuid.New()
	operatorID := uuid.New()
	deployedAt := time.Date(2026, time.July, 17, 12, 0, 0, 0, time.UTC)
	versionsBehind := uint32(1)
	state := biz.ConsoleDeploymentState{
		RuntimeState: appdeploy.InstanceStateRunning,
		CurrentVersion: &biz.ConsoleWorkflowVersion{
			ID:            currentSourceVersionID,
			Version:       "2026-07-17",
			MarkedName:    "release",
			MarkedComment: "stable",
		},
		VersionsBehind: &versionsBehind,
		DeployedAt:     &deployedAt,
		DeployedBy: &biz.ConsoleDeploymentOperator{
			Type:        biz.DeploymentOperatorTypeAccount,
			ID:          &operatorID,
			DisplayName: "Ming",
		},
	}
	got := consoleDeploymentStateToProto(state)
	require.Equal(t, currentSourceVersionID.String(), got.GetCurrentVersion().GetId())
	require.Equal(t, "2026-07-17", got.GetCurrentVersion().GetVersion())
	require.Equal(t, "release", got.GetCurrentVersion().GetMarkedName())
	require.Equal(t, "stable", got.GetCurrentVersion().GetMarkedComment())
	require.Equal(t, uint32(1), got.GetVersionsBehind())
	require.NotNil(t, got.VersionsBehind)
	require.Equal(t, unixSeconds(deployedAt), got.GetDeployedAt())
	require.Equal(t, "Ming", got.GetDeployedBy().GetDisplayName())
}

func TestConsoleDeploymentStateToProtoOmitsAbsentVersionsBehind(t *testing.T) {
	sourceVersionID := uuid.New()
	state := biz.ConsoleDeploymentState{
		RuntimeState:   appdeploy.InstanceStateRunning,
		CurrentVersion: &biz.ConsoleWorkflowVersion{ID: sourceVersionID},
	}
	got := consoleDeploymentStateToProto(state)
	require.Nil(t, got.VersionsBehind)
}

func TestConsoleDeploymentStateToProtoMapsWorkflowMetadata(t *testing.T) {
	currentSourceVersionID := uuid.New()
	targetSourceVersionID := uuid.New()
	authorID := uuid.New()
	currentNumber := int32(7)
	targetNumber := int32(9)
	publishedAt := time.Date(2026, time.July, 17, 8, 30, 0, 0, time.UTC)
	state := biz.ConsoleDeploymentState{
		RuntimeState: appdeploy.InstanceStateRunning,
		CurrentVersion: &biz.ConsoleWorkflowVersion{
			ID:            currentSourceVersionID,
			VersionNumber: &currentNumber,
			CreatedAt:     publishedAt,
			CreatedBy: &biz.ConsoleWorkflowVersionCreator{
				ID: authorID.String(), Name: "Ming", Email: "ming@example.com",
			},
		},
		LatestOperation: &biz.ConsoleDeploymentOperation{
			ID:            uuid.New(),
			Type:          biz.DeploymentOperationTypeDeploy,
			Status:        biz.DeploymentOperationStatusDeploying,
			ActivityAt:    time.Date(2026, time.August, 5, 9, 0, 0, 0, time.UTC),
			TargetVersion: &biz.ConsoleWorkflowVersion{ID: targetSourceVersionID, VersionNumber: &targetNumber},
		},
	}
	got := consoleDeploymentStateToProto(state)

	require.Equal(t, currentNumber, got.GetCurrentVersion().GetVersionNumber())
	require.Equal(t, unixSeconds(publishedAt), got.GetCurrentVersion().GetCreatedAt())
	require.Equal(t, authorID.String(), got.GetCurrentVersion().GetCreatedBy().GetId())
	require.Equal(t, "Ming", got.GetCurrentVersion().GetCreatedBy().GetName())
	require.Equal(t, "ming@example.com", got.GetCurrentVersion().GetCreatedBy().GetEmail())
	require.Equal(t, targetNumber, got.GetLatestOperation().GetTargetVersion().GetVersionNumber())
}

func TestConsoleDeploymentStateToProtoOmitsAbsentVersionNumber(t *testing.T) {
	sourceVersionID := uuid.New()
	state := biz.ConsoleDeploymentState{
		RuntimeState:   appdeploy.InstanceStateRunning,
		CurrentVersion: &biz.ConsoleWorkflowVersion{ID: sourceVersionID, Version: "2026-07-17", MarkedName: "release"},
	}
	got := consoleDeploymentStateToProto(state)

	require.Nil(t, got.GetCurrentVersion().VersionNumber)
}

func TestEnvironmentDeploymentOperationUsesLatestActivityTime(t *testing.T) {
	requestedAt := time.Date(2026, time.July, 18, 9, 0, 0, 0, time.UTC)
	completedAt := requestedAt.Add(3 * time.Minute)
	operation := &biz.ConsoleDeploymentOperation{
		ID:         uuid.New(),
		Type:       biz.DeploymentOperationTypeDeploy,
		Status:     biz.DeploymentOperationStatusDeploying,
		ActivityAt: requestedAt,
	}

	running := consoleDeploymentOperationToProto(operation)
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS, running.GetStatus())
	require.Equal(t, unixSeconds(requestedAt), running.GetActivityAt())

	operation.Status = biz.DeploymentOperationStatusDeploying
	cuttingOver := consoleDeploymentOperationToProto(operation)
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS, cuttingOver.GetStatus())
	require.Equal(t, unixSeconds(requestedAt), cuttingOver.GetActivityAt())

	operation.Status = biz.DeploymentOperationStatusSucceeded
	operation.ActivityAt = completedAt
	completed := consoleDeploymentOperationToProto(operation)
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_SUCCEEDED, completed.GetStatus())
	require.Equal(t, unixSeconds(completedAt), completed.GetActivityAt())

	operation.Status = biz.DeploymentOperationStatusProcessing
	operation.ActivityAt = requestedAt
	inProgress := consoleDeploymentOperationToProto(operation)
	require.Equal(t, v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS, inProgress.GetStatus())
}

func TestEnvironmentVariableSlotToProtoExposesObfuscatedSecretConfiguredValue(t *testing.T) {
	got, err := environmentVariableSlotToProto(biz.EnvVarSlot{
		Key:                  "TOKEN",
		ValueType:            appdeploy.EnvVarValueTypeSecret,
		HasConfiguredValue:   true,
		HasLastDeployedValue: true,
		ConfiguredValue:      "sk-123************bc",
		LastDeployedValue:    "********************",
	})
	require.NoError(t, err)

	require.True(t, got.GetHasConfiguredValue())
	require.True(t, got.GetHasLastDeployedValue())
	require.Equal(t, "sk-123************bc", got.GetConfiguredValue().GetStringValue())
	require.Equal(t, "********************", got.GetLastDeployedValue().GetStringValue())
}

func TestEnvironmentVariableSlotToProtoExposesNonSecretConfiguredValue(t *testing.T) {
	got, err := environmentVariableSlotToProto(biz.EnvVarSlot{
		Key:                "REGION",
		ValueType:          appdeploy.EnvVarValueTypeString,
		HasConfiguredValue: true,
		ConfiguredValue:    "us-east-1",
	})
	require.NoError(t, err)

	require.True(t, got.GetHasConfiguredValue())
	require.False(t, got.GetHasLastDeployedValue())
	require.Equal(t, "us-east-1", got.GetConfiguredValue().GetStringValue())
}

func TestEnvironmentVariableSlotToProtoOmitsConfiguredValueWhenUndeclared(t *testing.T) {
	got, err := environmentVariableSlotToProto(biz.EnvVarSlot{
		Key:       "REGION",
		ValueType: appdeploy.EnvVarValueTypeString,
	})
	require.NoError(t, err)

	require.False(t, got.GetHasConfiguredValue())
	require.Nil(t, got.ConfiguredValue)
	require.Nil(t, got.LastDeployedValue)
}

func TestEnvironmentVariableSlotToProtoUsesNativeNumberAndLLMValues(t *testing.T) {
	number, err := environmentVariableSlotToProto(biz.EnvVarSlot{
		Key:                "PORT",
		ValueType:          appdeploy.EnvVarValueTypeNumber,
		HasConfiguredValue: true,
		ConfiguredValue:    "2",
	})
	require.NoError(t, err)
	require.Equal(t, float64(2), number.GetConfiguredValue().GetNumberValue())

	llm, err := environmentVariableSlotToProto(biz.EnvVarSlot{
		Key:                "MODEL",
		ValueType:          appdeploy.EnvVarValueTypeLLM,
		HasConfiguredValue: true,
		ConfiguredValue:    `{"provider":"langgenius/openai/openai","name":"gpt-5.4","mode":"chat","completion_params":{}}`,
	})
	require.NoError(t, err)
	require.Equal(t, "gpt-5.4", llm.GetConfiguredValue().GetStructValue().GetFields()["name"].GetStringValue())
}

func TestEnvironmentVariableGroupsToProtoMapsWorkflowOwners(t *testing.T) {
	root := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Finance APP", Root: true}
	via := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Translation"}
	child := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Workflow B"}
	paths := []biz.WorkflowPath{
		{Workflows: []biz.WorkflowScope{root, child}},
		{Workflows: []biz.WorkflowScope{root, via, child}},
	}

	groups, err := environmentVariableGroupsToProto([]biz.EnvironmentVariableGroup{
		{Owner: root, Slots: []biz.EnvVarSlot{{Key: "ROOT", ValueType: appdeploy.EnvVarValueTypeString}}},
		{Owner: child, Paths: paths, Slots: []biz.EnvVarSlot{{Key: "CHILD", ValueType: appdeploy.EnvVarValueTypeString}}},
	})

	require.NoError(t, err)
	require.Equal(t, root.AppID.String(), groups[0].GetFromApp().GetAppId())
	require.Nil(t, groups[0].GetFromWorkflowAsTool())
	require.Equal(t, child.WorkflowID.String(), groups[1].GetFromWorkflowAsTool().GetWorkflow().GetWorkflowId())
	require.Len(t, groups[1].GetFromWorkflowAsTool().GetPaths(), 2)
	require.Equal(t, []string{"Finance APP", "Translation", "Workflow B"}, []string{
		groups[1].GetFromWorkflowAsTool().GetPaths()[1].GetWorkflows()[0].GetName(),
		groups[1].GetFromWorkflowAsTool().GetPaths()[1].GetWorkflows()[1].GetName(),
		groups[1].GetFromWorkflowAsTool().GetPaths()[1].GetWorkflows()[2].GetName(),
	})
	require.Nil(t, groups[1].GetFromApp())
}

func TestCredentialSlotToProtoMapsWorkflowAsToolDependency(t *testing.T) {
	root := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Finance APP", Root: true}
	child := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Workflow B"}

	converted := credentialSlotToProto(biz.CredentialSlot{
		ProviderID: "langgenius/github/github",
		Category:   appdeploy.PluginCategoryTool,
		WorkflowAsToolDependency: &biz.WorkflowAsToolDependency{
			Paths: []biz.WorkflowPath{{Workflows: []biz.WorkflowScope{root, child}}},
		},
	})

	path := converted.GetWorkflowAsToolDependency().GetPaths()[0]
	require.Equal(t, []string{"Finance APP", "Workflow B"}, []string{
		path.GetWorkflows()[0].GetName(),
		path.GetWorkflows()[1].GetName(),
	})
	require.Nil(t, credentialSlotToProto(biz.CredentialSlot{}).GetWorkflowAsToolDependency())
}

func TestWorkflowDeploymentOptionsJSONContract(t *testing.T) {
	root := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Finance APP", Root: true}
	child := biz.WorkflowScope{AppID: uuid.New(), WorkflowID: uuid.New(), Name: "Workflow B"}
	groups, err := environmentVariableGroupsToProto([]biz.EnvironmentVariableGroup{
		{
			Owner: root,
			Slots: []biz.EnvVarSlot{{
				Key:                "MODEL",
				ValueType:          appdeploy.EnvVarValueTypeLLM,
				Description:        "model",
				HasConfiguredValue: true,
				ConfiguredValue:    `{"provider":"langgenius/openai/openai","name":"gpt-5.4","mode":"chat","completion_params":{}}`,
			}},
		},
		{
			Owner: child,
			Paths: []biz.WorkflowPath{{Workflows: []biz.WorkflowScope{root, child}}},
			Slots: []biz.EnvVarSlot{{
				Key:         "PORT",
				ValueType:   appdeploy.EnvVarValueTypeNumber,
				Description: "port",
			}},
		},
	})
	require.NoError(t, err)
	credential := credentialSlotToProto(biz.CredentialSlot{
		ProviderID: "langgenius/github/github",
		Category:   appdeploy.PluginCategoryTool,
		Icon:       "github.svg",
		WorkflowAsToolDependency: &biz.WorkflowAsToolDependency{
			Paths: []biz.WorkflowPath{{Workflows: []biz.WorkflowScope{root, child}}},
		},
	})

	payload, err := protojson.Marshal(&v1.GetWorkflowDeploymentOptionsResponse{
		EnvironmentVariableGroups: groups,
		CredentialSlots:           []*v1.CredentialSlot{credential},
	})

	require.NoError(t, err)
	require.JSONEq(t, `{
  "environment_variable_groups": [{
    "from_app": {
      "app_id": "`+root.AppID.String()+`",
      "workflow_id": "`+root.WorkflowID.String()+`",
      "name": "Finance APP"
    },
    "environment_variable_slots": [{
      "key": "MODEL",
      "value_type": "ENV_VAR_VALUE_TYPE_LLM",
      "description": "model",
      "has_configured_value": true,
      "configured_value": {
        "provider": "langgenius/openai/openai",
        "name": "gpt-5.4",
        "mode": "chat",
        "completion_params": {}
      }
    }]
  }, {
    "from_workflow_as_tool": {
      "workflow": {
        "app_id": "`+child.AppID.String()+`",
        "workflow_id": "`+child.WorkflowID.String()+`",
        "name": "Workflow B"
      },
      "paths": [{
        "workflows": [{
          "app_id": "`+root.AppID.String()+`",
          "workflow_id": "`+root.WorkflowID.String()+`",
          "name": "Finance APP"
        }, {
          "app_id": "`+child.AppID.String()+`",
          "workflow_id": "`+child.WorkflowID.String()+`",
          "name": "Workflow B"
        }]
      }]
    },
    "environment_variable_slots": [{
      "key": "PORT",
      "value_type": "ENV_VAR_VALUE_TYPE_NUMBER",
      "description": "port"
    }]
  }],
  "credential_slots": [{
    "provider_id": "langgenius/github/github",
    "category": "PLUGIN_CATEGORY_TOOL",
    "icon": "github.svg",
    "workflow_as_tool_dependency": {
      "paths": [{
        "workflows": [{
          "app_id": "`+root.AppID.String()+`",
          "workflow_id": "`+root.WorkflowID.String()+`",
          "name": "Finance APP"
        }, {
          "app_id": "`+child.AppID.String()+`",
          "workflow_id": "`+child.WorkflowID.String()+`",
          "name": "Workflow B"
        }]
      }]
    }
  }]
}`, string(payload))
}

func TestEnvironmentVariableGroupsFromProtoPreservesJSONValueShape(t *testing.T) {
	workflowID := uuid.New()
	model, err := structpb.NewValue(map[string]any{
		"provider":          "langgenius/openai/openai",
		"name":              "gpt-5.4",
		"mode":              "chat",
		"completion_params": map[string]any{},
	})
	require.NoError(t, err)

	groups, err := environmentVariableGroupsFromProto([]*v1.WorkflowEnvironmentVariableInputGroup{{
		WorkflowId: workflowID.String(),
		EnvironmentVariables: []*v1.EnvironmentVariableInput{
			{Key: "PORT", ValueSource: v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM, Value: structpb.NewNumberValue(2)},
			{Key: "PORT_TEXT", ValueSource: v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM, Value: structpb.NewStringValue("2")},
			{Key: "EMPTY", ValueSource: v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM, Value: structpb.NewStringValue("")},
			{Key: "MISSING", ValueSource: v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM},
			{Key: "MODEL", ValueSource: v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM, Value: model},
		},
	}})
	require.NoError(t, err)
	require.Equal(t, workflowID, groups[0].WorkflowID)
	require.Equal(t, json.RawMessage(`2`), groups[0].EnvVars[0].Value)
	require.Equal(t, json.RawMessage(`"2"`), groups[0].EnvVars[1].Value)
	require.Equal(t, json.RawMessage(`""`), groups[0].EnvVars[2].Value)
	require.Nil(t, groups[0].EnvVars[3].Value)
	require.JSONEq(t, `{"provider":"langgenius/openai/openai","name":"gpt-5.4","mode":"chat","completion_params":{}}`, string(groups[0].EnvVars[4].Value))
}

func TestConsoleDeploymentServiceUsesFrozenMetadataWhenWorkflowVersionIsMissing(t *testing.T) {
	consoleDB := newConsoleTestDB(t)
	principal := consoleDB.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := consoleDB.seedApp(t, principal.tenantID)
	repos := newServiceTestRepos(t)

	environment := createDeploymentGroupingEnvironment(t, repos, "deleted-source-version")
	createDeploymentGroupingRevision(
		t,
		repos,
		principal.tenantID,
		appID,
		environment.ID,
		appdeploy.RevisionStatusFailed,
	)

	states := biz.NewDeploymentStateQueryUsecase(repos.deployments, repos.revisions, repos.operations)
	environmentQuery := biz.NewEnvironmentQueryUsecase(repos.environments, biz.EnvironmentPlacement{})
	workflows := &consoleDeploymentWorkflowUsecase{versions: nil}
	instances := biz.NewInstanceStateResolver(
		appdeploydata.NewRunnerRepo(consoleDB.enterprise),
		appdeploydata.NewRevisionRetirementRepo(consoleDB.enterprise),
		biz.DefaultInstanceStateThresholds(),
	)
	query := biz.NewConsoleDeploymentQueryUsecase(
		states,
		biz.NewEnvironmentWebAppSettingUsecase(appdeploydata.NewEnvironmentWebAppSettingRepo(consoleDB.enterprise), repos.environments, nil),
		biz.NewEnvironmentAPISettingUsecase(appdeploydata.NewEnvironmentAPISettingRepo(consoleDB.enterprise), repos.environments, nil),
		environmentQuery,
		instances,
		workflows,
	)
	service := NewConsoleDeploymentService(
		nil,
		query,
		nil,
		environmentQuery,
	)

	response, err := service.ListEnvironmentDeployments(
		newConsoleContext(t, consoleDB, principal, appID.String()),
		&v1.ListEnvironmentDeploymentsRequest{AppId: appID.String()},
	)
	require.NoError(t, err)
	require.Len(t, response.GetEnvironmentDeployments(), 1)
	operation := response.GetEnvironmentDeployments()[0].GetDeployment().GetLatestOperation()
	require.Equal(t, "v1", operation.GetTargetVersion().GetVersion())
}

func TestConsoleDeploymentStateToProtoMapsVersionSnapshots(t *testing.T) {
	servingSourceVersionID := uuid.New()
	operationSourceVersionID := uuid.New()
	operatorID := uuid.New()
	deployedAt := time.Date(2026, time.July, 20, 8, 0, 0, 0, time.UTC)
	operationAt := deployedAt.Add(time.Hour)
	state := biz.ConsoleDeploymentState{
		RuntimeState: appdeploy.InstanceStateRunning,
		CurrentVersion: &biz.ConsoleWorkflowVersion{
			ID: servingSourceVersionID, Version: "2026-07-19", MarkedName: "frozen serving",
		},
		DeployedAt: &deployedAt,
		DeployedBy: &biz.ConsoleDeploymentOperator{
			Type: biz.DeploymentOperatorTypeAccount, ID: &operatorID, DisplayName: "Ming",
		},
		LatestOperation: &biz.ConsoleDeploymentOperation{
			ID:         uuid.New(),
			Type:       biz.DeploymentOperationTypeDeploy,
			Status:     biz.DeploymentOperationStatusFailed,
			ActivityAt: operationAt,
			TargetVersion: &biz.ConsoleWorkflowVersion{
				ID: operationSourceVersionID, Version: "2026-07-20", MarkedName: "frozen operation",
			},
		},
	}

	got := consoleDeploymentStateToProto(state)
	require.Equal(t, servingSourceVersionID.String(), got.GetCurrentVersion().GetId())
	require.Equal(t, "2026-07-19", got.GetCurrentVersion().GetVersion())
	require.Equal(t, "frozen serving", got.GetCurrentVersion().GetMarkedName())
	require.Empty(t, got.GetCurrentVersion().GetMarkedComment())
	require.Nil(t, got.VersionsBehind)
	require.Equal(t, operationSourceVersionID.String(), got.GetLatestOperation().GetTargetVersion().GetId())
	require.Equal(t, "2026-07-20", got.GetLatestOperation().GetTargetVersion().GetVersion())
	require.Equal(t, "frozen operation", got.GetLatestOperation().GetTargetVersion().GetMarkedName())
}

func TestConsoleDeploymentServiceDeployDoesNotPersistWebAppSettingForMissingEnvironment(t *testing.T) {
	consoleDB := newConsoleTestDB(t)
	principal := consoleDB.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := consoleDB.seedApp(t, principal.tenantID)

	webAppSettingRepo := appdeploydata.NewEnvironmentWebAppSettingRepo(consoleDB.enterprise)
	command := biz.NewDeploymentCommandUsecase(biz.DeploymentCommandUsecaseParams{
		Operations:   appdeploydata.NewDeploymentOperationRepo(consoleDB.enterprise),
		Environments: appdeploydata.NewEnvironmentRepo(consoleDB.enterprise),
		CPULimiter:   staticCPULimiter{limit: 1_000_000},
		Logger:       slog.New(slog.DiscardHandler),
	})
	service := NewConsoleDeploymentService(
		command,
		nil,
		nil,
		nil,
	)

	_, err := service.DeployWorkflow(
		newConsoleContext(t, consoleDB, principal, appID.String()),
		&v1.DeployWorkflowRequest{
			AppId:         appID.String(),
			EnvironmentId: uuid.NewString(),
			WorkflowId:    uuid.NewString(),
		},
	)
	apiError := kratoserrors.FromError(err)
	require.Equal(t, int32(404), apiError.Code)
	require.Equal(t, "APPDEPLOY_TARGET_ENVIRONMENT_REMOVED", apiError.Reason)

	stored, listErr := webAppSettingRepo.ListByApp(t.Context(), principal.tenantID, appID)
	require.NoError(t, listErr)
	require.Empty(t, stored)
}

func createDeploymentGroupingEnvironment(t *testing.T, repos *serviceTestRepos, name string) *biz.Environment {
	t.Helper()
	now := time.Now().UTC()
	environment := &biz.Environment{
		ID:                 uuid.New(),
		Name:               name,
		Description:        name + " description",
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "dify-" + uuid.NewString(),
		CPUPool:            appdeploy.MilliCPUPerCore,
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	createEnvironmentInTx(t, repos.environments, environment)
	return environment
}

func createDeploymentGroupingRevision(
	t *testing.T,
	repos *serviceTestRepos,
	tenantID, appID, environmentID uuid.UUID,
	status appdeploy.RevisionStatus,
) uuid.UUID {
	t.Helper()
	deployment := createDeployment(t, repos.deployments, biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: environmentID})
	artifact := &appdeploy.Artifact{
		Kind: appdeploy.KindWorkflow,
		DSL:  []byte("app:\n  name: Console App\n"),
	}
	artifact.DSLHash = artifact.ComputeDSLHash()
	artifact.Digest = artifact.ComputeDigest()
	artifactID := createArtifactInTx(t, repos.artifacts, tenantID, appID, artifact)
	sourceVersionID := uuid.New()
	finalizedAt := time.Now().UTC()
	revisionID := uuid.New()
	operationID := uuid.New()
	environment, err := repos.environments.Get(t.Context(), environmentID)
	require.NoError(t, err)
	operatorID := uuid.New()
	operatorName := "Ming"
	version := "v1"
	operation := &biz.DeploymentOperation{
		ID:              operationID,
		TenantID:        tenantID,
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		OperatorName:    &operatorName,
		AppID:           appID,
		AppName:         "Console App",
		EnvironmentID:   environmentID,
		SourceVersionID: sourceVersionID,
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     finalizedAt.Add(-time.Second),
	}
	require.NoError(t, repos.operations.CreateProcessing(t.Context(), operation))
	require.NoError(t, repos.operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
		ID: operationID,
		Snapshot: biz.DeploymentOperationSnapshot{
			EnvironmentName:   &environment.Name,
			SourceVersion:     &version,
			SourceVersionName: nil,
		},
		StartedAt: operation.RequestedAt,
	}))
	revision := &biz.DeploymentRevision{
		ID:           revisionID,
		DeploymentID: deployment.ID,
		OperationID:  operationID,
		Status:       appdeploy.RevisionStatusPreparing,
		Target: &biz.DeploymentTarget{
			ArtifactID:      artifactID,
			SourceVersionID: sourceVersionID,
			Kind:            appdeploy.KindWorkflow,
		},
		CreatedAt: finalizedAt.Add(-time.Second),
	}
	createRevisionInTx(t, repos.revisions, revision)
	switch status {
	case appdeploy.RevisionStatusApplied:
		forceRevisionReady(t, repos.enterprise, revisionID)
		require.NoError(t, succeedRevisionInTx(t.Context(), repos.revisions, biz.SucceedRevisionCmd{
			RevisionID:                  revisionID,
			ServingAssignmentGeneration: 1,
			FinalizedAt:                 finalizedAt,
		}))
		require.NoError(t, succeedDeploymentOperationInTx(t.Context(), repos.operations, biz.FinalizeDeploymentOperationCmd{
			ID: operationID,
			Snapshot: biz.DeploymentOperationSnapshot{
				EnvironmentName: &environment.Name,
				SourceVersion:   &version,
			},
			FinalizedAt: finalizedAt,
		}))
	case appdeploy.RevisionStatusFailed:
		require.NoError(t, failRevisionInTx(t.Context(), repos.revisions, biz.FailRevisionCmd{
			RevisionID: revisionID, FinalizedAt: finalizedAt,
		}))
		failure := biz.DeploymentOperationFailure{
			Code:    biz.DeploymentOperationFailureCodeVersionNotDeployable,
			Message: "the requested version cannot be deployed",
		}
		require.NoError(t, repos.operations.Fail(t.Context(), biz.FinalizeDeploymentOperationCmd{
			ID: operationID,
			Snapshot: biz.DeploymentOperationSnapshot{
				EnvironmentName: &environment.Name,
				SourceVersion:   &version,
			},
			Failure:     &failure,
			FinalizedAt: finalizedAt,
		}))
	default:
		t.Fatalf("unsupported terminal revision status %q", status)
	}
	return sourceVersionID
}

func TestConsoleWorkflowVersionToProtoMapsVersionFields(t *testing.T) {
	id := uuid.New()
	number := int32(5)
	got := consoleWorkflowVersionToProto(&biz.ConsoleWorkflowVersion{
		ID:            id,
		Version:       "2026-08-05",
		MarkedName:    "v1.3",
		VersionNumber: &number,
		DSLHash:       "sha256:abc",
	})

	require.Equal(t, "v1.3", got.GetMarkedName(), "the name renamed in Dify after the deploy")
	require.Equal(t, number, got.GetVersionNumber())
	require.Equal(t, "sha256:abc", got.GetDslHash(), "the hash only the snapshot holds")
}

func TestConsoleWorkflowVersionToProtoOmitsAbsentVersionNumber(t *testing.T) {
	id := uuid.New()
	got := consoleWorkflowVersionToProto(&biz.ConsoleWorkflowVersion{
		ID: id, Version: "2026-01-01", MarkedName: "legacy",
	})

	require.Equal(t, "legacy", got.GetMarkedName())
	require.Nil(t, got.VersionNumber)
}

// Every instance state has to reach the console as its own wire value, and no
// wire value may be left with nothing producing it: an enum entry the mapping
// forgot is a badge the frontend can never render.
func TestRuntimeStateToProtoCoversTheWholeEnum(t *testing.T) {
	mapped := map[appdeploy.InstanceState]v1.RuntimeState{
		appdeploy.InstanceStateUndeployed: v1.RuntimeState_RUNTIME_STATE_UNDEPLOYED,
		appdeploy.InstanceStateStarting:   v1.RuntimeState_RUNTIME_STATE_STARTING,
		appdeploy.InstanceStateRunning:    v1.RuntimeState_RUNTIME_STATE_RUNNING,
		appdeploy.InstanceStateStopping:   v1.RuntimeState_RUNTIME_STATE_STOPPING,
		appdeploy.InstanceStateError:      v1.RuntimeState_RUNTIME_STATE_ERROR,
		appdeploy.InstanceStateUnknown:    v1.RuntimeState_RUNTIME_STATE_UNKNOWN,
	}
	produced := map[v1.RuntimeState]appdeploy.InstanceState{
		v1.RuntimeState_RUNTIME_STATE_UNSPECIFIED: "",
	}
	for state, want := range mapped {
		require.True(t, state.Valid(), "%q is not a member of the instance state enum", state)
		got := runtimeStateToProto(state)
		require.Equal(t, want, got)
		require.NotContains(t, produced, got, "two instance states map to %q", got)
		produced[got] = state
		require.Equal(t, state, runtimeStateFromProto(want))
	}
	for value := range v1.RuntimeState_name {
		require.Contains(t, produced, v1.RuntimeState(value), "no instance state produces %q", v1.RuntimeState(value))
	}
	require.Equal(
		t,
		v1.RuntimeState_RUNTIME_STATE_UNSPECIFIED,
		runtimeStateToProto(appdeploy.InstanceState("future")),
	)
	require.Empty(t, runtimeStateFromProto(v1.RuntimeState_RUNTIME_STATE_UNSPECIFIED))
}
