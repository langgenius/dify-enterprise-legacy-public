package service

import (
	"context"
	"testing"
	"time"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

func TestDeploymentOperationSelector_ExpandsInProgressOutcome(t *testing.T) {
	since := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	until := since.Add(24 * time.Hour)
	workspaceID := uuid.New()
	selector, err := deploymentOperationSelector(&v1.ListDeploymentOperationsRequest{
		Since:        timestamppb.New(since),
		Until:        timestamppb.New(until),
		WorkspaceIds: []string{workspaceID.String()},
		OperationTypes: []v1.DeploymentOperationType{
			v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_DEPLOY,
		},
		Outcomes: []v1.DeploymentOperationOutcome{
			v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS,
		},
	})

	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{workspaceID}, selector.TenantIDs)
	require.Equal(t, []biz.DeploymentOperationType{biz.DeploymentOperationTypeDeploy}, selector.Types)
	require.Equal(t, []biz.DeploymentOperationStatus{
		biz.DeploymentOperationStatusProcessing,
		biz.DeploymentOperationStatusDeploying,
	}, selector.Statuses)
	require.True(t, selector.Since.Equal(since))
	require.True(t, selector.Until.Equal(until))
}

func TestDeploymentOperationToProto_PresentsFailureWithoutInternalStatus(t *testing.T) {
	requestedAt := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	finalizedAt := requestedAt.Add(1500 * time.Millisecond)
	operatorID := uuid.New()
	environmentName := "Production"
	version := "4"
	versionName := "Stable"
	failureCode := biz.DeploymentOperationFailureCodeDeploymentInProgress
	operation := &biz.DeploymentOperation{
		ID:                uuid.New(),
		TenantID:          uuid.New(),
		TenantName:        "Workspace",
		OperatorType:      biz.DeploymentOperatorTypeAccount,
		OperatorID:        &operatorID,
		AppID:             uuid.New(),
		AppName:           "App",
		EnvironmentID:     uuid.New(),
		EnvironmentName:   &environmentName,
		SourceVersionID:   uuid.New(),
		SourceVersion:     &version,
		SourceVersionName: &versionName,
		Type:              biz.DeploymentOperationTypeDeploy,
		Status:            biz.DeploymentOperationStatusFailed,
		FailureCode:       &failureCode,
		RequestedAt:       requestedAt,
		FinalizedAt:       &finalizedAt,
	}

	got := deploymentOperationToProto(operation)

	require.Equal(t, v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_FAILED, got.GetOutcome())
	require.Equal(t, v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_DEPLOYMENT_IN_PROGRESS, got.GetFailureCode())
	require.Equal(t, int64(1500), got.GetDurationMilliseconds())
	require.Equal(t, operation.SourceVersionID.String(), got.GetVersion().GetId())
	require.Equal(t, environmentName, got.GetEnvironment().GetDisplayName())
}

func TestDeploymentOperationToProto_MapsVersionSnapshot(t *testing.T) {
	versionNumber := int32(5)
	dslHash := "sha256:version"
	operation := &biz.DeploymentOperation{
		SourceVersionID:     uuid.New(),
		SourceVersionNumber: &versionNumber,
		SourceDSLHash:       &dslHash,
	}

	got := deploymentOperationToProto(operation)

	require.Equal(t, versionNumber, got.GetVersion().GetVersionNumber())
	require.Equal(t, dslHash, got.GetVersion().GetDslHash())
}

// A failure code the client sends is input, not a code this binary produced: a
// value the mapping does not know must be refused like any other malformed
// filter, rather than being dropped or crashing the handler.
func TestDeploymentOperationSelector_FailureCodeFilter(t *testing.T) {
	tests := map[string]struct {
		failureCode v1.DeploymentOperationFailureCode
		// want empty means the filter must be refused with a 400.
		want []biz.DeploymentOperationFailureCode
	}{
		"unspecified": {
			failureCode: v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_UNSPECIFIED,
		},
		"unknown": {
			failureCode: v1.DeploymentOperationFailureCode(9999),
		},
		"recognized": {
			failureCode: v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_RUNTIME_UNAVAILABLE,
			want:        []biz.DeploymentOperationFailureCode{biz.DeploymentOperationFailureCodeRuntimeUnavailable},
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			selector, err := deploymentOperationSelector(&v1.ListDeploymentOperationsRequest{
				FailureCodes: []v1.DeploymentOperationFailureCode{test.failureCode},
			})

			if len(test.want) == 0 {
				require.Equal(t, 400, kratoserrors.Code(err))
				require.Empty(t, selector.FailureCodes)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, selector.FailureCodes)
		})
	}
}

type operationAppRepoStub struct {
	biz.DeploymentOperationRepo

	query biz.DeploymentOperationAppQuery
	apps  []*biz.DeploymentOperationApp
	total int
}

func (r *operationAppRepoStub) ListApps(
	_ context.Context,
	query biz.DeploymentOperationAppQuery,
) ([]*biz.DeploymentOperationApp, int, error) {
	r.query = query
	return r.apps, r.total, nil
}

func newOperationAppService(repo biz.DeploymentOperationRepo) *DashboardDeploymentOperationService {
	return NewDashboardDeploymentOperationService(biz.NewDeploymentOperationUsecase(repo))
}

func TestDashboardDeploymentOperationService_ListOperationApps(t *testing.T) {
	workspaceID := uuid.New()
	appID := uuid.New()
	repo := &operationAppRepoStub{
		apps: []*biz.DeploymentOperationApp{{
			AppID:    appID,
			TenantID: workspaceID,
			AppName:  "Contract Review",
		}},
		total: 1,
	}
	environmentID := uuid.New()
	environmentIDFilter := environmentID.String()
	workspaceIDFilter := workspaceID.String()
	search := "Contract"

	response, err := newOperationAppService(repo).ListOperationApps(t.Context(), &v1.ListOperationAppsRequest{
		EnvironmentId:  &environmentIDFilter,
		WorkspaceId:    &workspaceIDFilter,
		Search:         &search,
		PageNumber:     2,
		ResultsPerPage: 10,
	})

	require.NoError(t, err)
	require.Equal(t, environmentID, repo.query.EnvironmentID)
	require.Equal(t, workspaceID, repo.query.TenantID)
	require.Equal(t, "Contract", repo.query.Search)
	require.Equal(t, int32(2), repo.query.Page.PageNumber)
	require.Equal(t, int32(10), repo.query.Page.ResultPerPage)
	require.Len(t, response.GetData(), 1)
	require.Equal(t, appID.String(), response.GetData()[0].GetId())
	require.Equal(t, workspaceID.String(), response.GetData()[0].GetWorkspaceId())
	require.Equal(t, "Contract Review", response.GetData()[0].GetDisplayName())
	require.Equal(t, int32(1), response.GetPagination().GetTotalCount())
}

func TestDashboardDeploymentOperationService_ListOperationAppsRejectsUnparsableFilters(t *testing.T) {
	service := newOperationAppService(&operationAppRepoStub{})
	invalid := "not-a-uuid"

	_, err := service.ListOperationApps(t.Context(), &v1.ListOperationAppsRequest{EnvironmentId: &invalid})
	require.Error(t, err)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String(), kratoserrors.Reason(err))

	_, err = service.ListOperationApps(t.Context(), &v1.ListOperationAppsRequest{WorkspaceId: &invalid})
	require.Error(t, err)
	require.Equal(t, v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String(), kratoserrors.Reason(err))
}
