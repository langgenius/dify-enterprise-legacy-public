package service

import (
	"context"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

const dashboardDeploymentOperationPageSize = 20

type DashboardDeploymentOperationService struct {
	v1.UnimplementedDashboardDeploymentOperationServiceServer

	operations *biz.DeploymentOperationUsecase
}

var _ v1.DashboardDeploymentOperationServiceServer = (*DashboardDeploymentOperationService)(nil)

func NewDashboardDeploymentOperationService(
	operations *biz.DeploymentOperationUsecase,
) *DashboardDeploymentOperationService {
	return &DashboardDeploymentOperationService{operations: operations}
}

func (s *DashboardDeploymentOperationService) ListDeploymentOperations(
	ctx context.Context,
	req *v1.ListDeploymentOperationsRequest,
) (*v1.ListDeploymentOperationsResponse, error) {
	selector, err := deploymentOperationSelector(req)
	if err != nil {
		return nil, err
	}
	page := pagination.NormalizePageOption(pagination.PageOption{
		PageNumber:    req.GetPageNumber(),
		ResultPerPage: req.GetResultsPerPage(),
	}, dashboardDeploymentOperationPageSize)
	operations, total, err := s.operations.ListPage(ctx, selector, page)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]*v1.DeploymentOperation, 0, len(operations))
	for _, operation := range operations {
		items = append(items, deploymentOperationToProto(operation))
	}
	return &v1.ListDeploymentOperationsResponse{
		Data: items,
		Pagination: buildPagination(
			pagination.BuildPagination(int32(total), page.ResultPerPage, page.PageNumber),
		),
	}, nil
}

func (s *DashboardDeploymentOperationService) ListOperationApps(
	ctx context.Context,
	req *v1.ListOperationAppsRequest,
) (*v1.ListOperationAppsResponse, error) {
	query := biz.DeploymentOperationAppQuery{
		Search: req.GetSearch(),
		Page: pagination.NormalizePageOption(pagination.PageOption{
			PageNumber:    req.GetPageNumber(),
			ResultPerPage: req.GetResultsPerPage(),
		}, dashboardDeploymentOperationPageSize),
	}
	if req.GetEnvironmentId() != "" {
		environmentID, err := parseUUID(
			req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
		if err != nil {
			return nil, err
		}
		query.EnvironmentID = environmentID
	}
	if req.GetWorkspaceId() != "" {
		tenantID, err := parseUUID(
			req.GetWorkspaceId(), v1.ErrorReason_APPDEPLOY_INVALID_TENANT_ID.String())
		if err != nil {
			return nil, err
		}
		query.TenantID = tenantID
	}
	apps, total, err := s.operations.ListApps(ctx, query)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]*v1.OperationApp, 0, len(apps))
	for _, app := range apps {
		items = append(items, &v1.OperationApp{
			Id:          app.AppID.String(),
			WorkspaceId: app.TenantID.String(),
			DisplayName: app.AppName,
		})
	}
	return &v1.ListOperationAppsResponse{
		Data: items,
		Pagination: buildPagination(
			pagination.BuildPagination(int32(total), query.Page.ResultPerPage, query.Page.PageNumber),
		),
	}, nil
}

func deploymentOperationSelector(req *v1.ListDeploymentOperationsRequest) (biz.DeploymentOperationSelector, error) {
	selector := biz.DeploymentOperationSelector{}
	if (req.GetSince() == nil) != (req.GetUntil() == nil) {
		return selector, errors.BadRequest(
			v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
			"since and until must be provided together",
		)
	}
	if req.GetSince() != nil {
		since := req.GetSince().AsTime()
		until := req.GetUntil().AsTime()
		if !since.Before(until) {
			return selector, errors.BadRequest(
				v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
				"since must be before until",
			)
		}
		selector.Since = &since
		selector.Until = &until
	}
	var err error
	if selector.TenantIDs, err = parseUUIDs(req.GetWorkspaceIds()); err != nil {
		return selector, invalidDeploymentOperationFilter("workspace_ids")
	}
	if selector.AppIDs, err = parseUUIDs(req.GetAppIds()); err != nil {
		return selector, invalidDeploymentOperationFilter("app_ids")
	}
	if selector.EnvironmentIDs, err = parseUUIDs(req.GetEnvironmentIds()); err != nil {
		return selector, invalidDeploymentOperationFilter("environment_ids")
	}
	if selector.OperatorIDs, err = parseUUIDs(req.GetOperatorIds()); err != nil {
		return selector, invalidDeploymentOperationFilter("operator_ids")
	}
	for _, operationType := range req.GetOperationTypes() {
		switch operationType {
		case v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_DEPLOY:
			selector.Types = append(selector.Types, biz.DeploymentOperationTypeDeploy)
		case v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_UNDEPLOY:
			selector.Types = append(selector.Types, biz.DeploymentOperationTypeUndeploy)
		default:
			return selector, invalidDeploymentOperationFilter("operation_types")
		}
	}
	for _, outcome := range req.GetOutcomes() {
		switch outcome {
		case v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS:
			selector.Statuses = append(
				selector.Statuses,
				biz.DeploymentOperationStatusProcessing,
				biz.DeploymentOperationStatusDeploying,
			)
		case v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED:
			selector.Statuses = append(selector.Statuses, biz.DeploymentOperationStatusSucceeded)
		case v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_FAILED:
			selector.Statuses = append(selector.Statuses, biz.DeploymentOperationStatusFailed)
		default:
			return selector, invalidDeploymentOperationFilter("outcomes")
		}
	}
	for _, failureCode := range req.GetFailureCodes() {
		code := deploymentOperationFailureCodeFromProto(failureCode)
		if !code.Valid() {
			return selector, invalidDeploymentOperationFilter("failure_codes")
		}
		selector.FailureCodes = append(selector.FailureCodes, code)
	}
	return selector, nil
}

func parseUUIDs(values []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(values))
	for _, value := range values {
		id, err := uuid.Parse(value)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func invalidDeploymentOperationFilter(field string) error {
	return errors.BadRequest(
		v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(),
		"invalid deployment operation "+field,
	)
}

func deploymentOperationToProto(operation *biz.DeploymentOperation) *v1.DeploymentOperation {
	if operation == nil {
		return nil
	}
	out := &v1.DeploymentOperation{
		Id:      operation.ID.String(),
		Type:    deploymentOperationTypeValueToProto(operation.Type),
		Outcome: deploymentOperationOutcomeToProto(operation.Status),
		Workspace: &v1.NamedRef{
			Id:          operation.TenantID.String(),
			DisplayName: operation.TenantName,
		},
		Operator: deploymentOperationOperatorToProto(operation),
		App: &v1.NamedRef{
			Id:          operation.AppID.String(),
			DisplayName: operation.AppName,
		},
		Environment: &v1.NamedRef{
			Id:          operation.EnvironmentID.String(),
			DisplayName: stringValue(operation.EnvironmentName),
		},
		Version: &v1.WorkflowVersion{
			Id:            operation.SourceVersionID.String(),
			Version:       stringValue(operation.SourceVersion),
			MarkedName:    stringValue(operation.SourceVersionName),
			VersionNumber: operation.SourceVersionNumber,
			DslHash:       stringValue(operation.SourceDSLHash),
		},
		FailureCode:    deploymentOperationFailureCodeToProto(operation.FailureCode),
		FailureMessage: operation.FailureText(),
		RequestedAt:    protoTime(operation.RequestedAt),
	}
	if operation.FinalizedAt != nil {
		out.FinalizedAt = protoTime(*operation.FinalizedAt)
		out.DurationMilliseconds = new(operation.FinalizedAt.Sub(operation.RequestedAt).Milliseconds())
	}
	return out
}

func deploymentOperationOperatorToProto(operation *biz.DeploymentOperation) *v1.Operator {
	if operation == nil {
		return nil
	}
	operator := &v1.Operator{
		Type:        deploymentOperatorTypeToProto(operation.OperatorType),
		DisplayName: stringValue(operation.OperatorName),
	}
	if operation.OperatorID != nil {
		operator.Id = operation.OperatorID.String()
	}
	return operator
}

func deploymentOperatorTypeToProto(operatorType biz.DeploymentOperatorType) v1.OperatorType {
	switch operatorType {
	case biz.DeploymentOperatorTypeAccount:
		return v1.OperatorType_OPERATOR_TYPE_ACCOUNT
	case biz.DeploymentOperatorTypeServiceAccount:
		return v1.OperatorType_OPERATOR_TYPE_SERVICE_ACCOUNT
	case biz.DeploymentOperatorTypeDashboardAccount:
		return v1.OperatorType_OPERATOR_TYPE_DASHBOARD_ACCOUNT
	case biz.DeploymentOperatorTypeSystem:
		return v1.OperatorType_OPERATOR_TYPE_SYSTEM
	default:
		return v1.OperatorType_OPERATOR_TYPE_UNSPECIFIED
	}
}

func deploymentOperationTypeValueToProto(operationType biz.DeploymentOperationType) v1.DeploymentOperationType {
	switch operationType {
	case biz.DeploymentOperationTypeDeploy:
		return v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_DEPLOY
	case biz.DeploymentOperationTypeUndeploy:
		return v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_UNDEPLOY
	default:
		return v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_UNSPECIFIED
	}
}

func deploymentOperationOutcomeToProto(status biz.DeploymentOperationStatus) v1.DeploymentOperationOutcome {
	switch status {
	case biz.DeploymentOperationStatusProcessing, biz.DeploymentOperationStatusDeploying:
		return v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_IN_PROGRESS
	case biz.DeploymentOperationStatusSucceeded:
		return v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_SUCCEEDED
	case biz.DeploymentOperationStatusFailed:
		return v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_FAILED
	default:
		return v1.DeploymentOperationOutcome_DEPLOYMENT_OPERATION_OUTCOME_UNSPECIFIED
	}
}

// The two mappings below are derived from the naming law that
// deployment_failure_mapping_test.go enforces: a biz failure code maps to the
// proto value whose name is the code prefixed.
const deploymentOperationFailureCodeProtoPrefix = "DEPLOYMENT_OPERATION_FAILURE_CODE_"

func deploymentOperationFailureCodeToProto(
	code *biz.DeploymentOperationFailureCode,
) v1.DeploymentOperationFailureCode {
	if code == nil {
		return v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_UNSPECIFIED
	}
	// A code this build has no name for is one row reading as unspecified. The
	// test below keeps the two enums in step, so reaching this is a row written
	// by a build that knew a code this one does not -- during a rolling upgrade,
	// or after a downgrade -- render it as UNSPECIFIED rather than fail the page.
	value, ok := v1.DeploymentOperationFailureCode_value[deploymentOperationFailureCodeProtoPrefix+string(*code)]
	if !ok {
		return v1.DeploymentOperationFailureCode_DEPLOYMENT_OPERATION_FAILURE_CODE_UNSPECIFIED
	}
	return v1.DeploymentOperationFailureCode(value)
}

func deploymentOperationFailureCodeFromProto(
	code v1.DeploymentOperationFailureCode,
) biz.DeploymentOperationFailureCode {
	converted := biz.DeploymentOperationFailureCode(strings.TrimPrefix(code.String(), deploymentOperationFailureCodeProtoPrefix))
	if !converted.Valid() {
		return ""
	}
	return converted
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
