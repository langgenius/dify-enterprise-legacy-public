package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/structpb"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
)

type ConsoleDeploymentService struct {
	v1.UnimplementedConsoleDeploymentServiceServer

	command          *biz.DeploymentCommandUsecase
	query            *biz.ConsoleDeploymentQueryUsecase
	options          *biz.DeploymentOptionsUsecase
	environmentQuery *biz.EnvironmentQueryUsecase
}

var _ v1.ConsoleDeploymentServiceServer = (*ConsoleDeploymentService)(nil)

func NewConsoleDeploymentService(
	command *biz.DeploymentCommandUsecase,
	query *biz.ConsoleDeploymentQueryUsecase,
	options *biz.DeploymentOptionsUsecase,
	environmentQuery *biz.EnvironmentQueryUsecase,
) *ConsoleDeploymentService {
	return &ConsoleDeploymentService{
		command:          command,
		query:            query,
		options:          options,
		environmentQuery: environmentQuery,
	}
}

func (s *ConsoleDeploymentService) ListAppEnvironments(
	ctx context.Context,
	req *v1.ListAppEnvironmentsRequest,
) (*v1.ListAppEnvironmentsResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	items, err := s.query.ListAppEnvironments(ctx, biz.ConsoleDeploymentScope{
		TenantID: principal.TenantID,
		AppID:    principal.AppID,
	})
	if err != nil {
		return nil, mapConsoleDeploymentQueryError(err)
	}
	data := make([]*v1.AppEnvironment, 0, len(items))
	for _, item := range items {
		data = append(data, consoleAppEnvironmentToProto(item))
	}
	return &v1.ListAppEnvironmentsResponse{Data: data}, nil
}

func (s *ConsoleDeploymentService) ListEnvironmentDeployments(
	ctx context.Context,
	req *v1.ListEnvironmentDeploymentsRequest,
) (*v1.ListEnvironmentDeploymentsResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	items, err := s.query.ListEnvironmentDeployments(ctx, biz.ConsoleDeploymentScope{
		TenantID: principal.TenantID,
		AppID:    principal.AppID,
	})
	if err != nil {
		return nil, mapConsoleDeploymentQueryError(err)
	}
	data := make([]*v1.EnvironmentDeployment, 0, len(items))
	for _, item := range items {
		data = append(data, consoleEnvironmentDeploymentToProto(item))
	}
	return &v1.ListEnvironmentDeploymentsResponse{
		EnvironmentDeployments: data,
	}, nil
}

func (s *ConsoleDeploymentService) GetEnvironmentDeployment(
	ctx context.Context,
	req *v1.GetEnvironmentDeploymentRequest,
) (*v1.GetEnvironmentDeploymentResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	environmentID, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	item, err := s.query.GetEnvironmentDeployment(ctx, biz.ConsoleDeploymentScope{
		TenantID: principal.TenantID,
		AppID:    principal.AppID,
	}, environmentID)
	if err != nil {
		return nil, mapConsoleDeploymentQueryError(err)
	}
	return &v1.GetEnvironmentDeploymentResponse{EnvironmentDeployment: consoleEnvironmentDeploymentToProto(*item)}, nil
}

func mapConsoleDeploymentQueryError(err error) error {
	if errors.Is(err, biz.ErrConsoleDeploymentWorkflowList) {
		return genericInternalError(err)
	}
	return mapError(err)
}

func (s *ConsoleDeploymentService) PrecheckWorkflowDeployment(ctx context.Context, req *v1.PrecheckWorkflowDeploymentRequest) (*v1.PrecheckWorkflowDeploymentResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	workflowID, err := parseUUID(req.GetWorkflowId(), v1.ErrorReason_APPDEPLOY_INVALID_WORKFLOW_ID.String())
	if err != nil {
		return nil, err
	}
	err = s.options.Precheck(ctx, biz.PrecheckQuery{
		TenantID:        principal.TenantID,
		AppID:           principal.AppID,
		SourceVersionID: workflowID,
	})
	return workflowPrecheckResponse(err)
}

func (s *ConsoleDeploymentService) GetWorkflowDeploymentOptions(ctx context.Context, req *v1.GetWorkflowDeploymentOptionsRequest) (*v1.GetWorkflowDeploymentOptionsResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	workflowID, err := parseUUID(req.GetWorkflowId(), v1.ErrorReason_APPDEPLOY_INVALID_WORKFLOW_ID.String())
	if err != nil {
		return nil, err
	}
	environmentID, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	if _, err := s.environmentQuery.GetIncludingDeleting(ctx, environmentID); err != nil {
		return nil, mapError(err)
	}
	options, err := s.options.Options(ctx, biz.OptionsQuery{
		TenantID:        principal.TenantID,
		AppID:           principal.AppID,
		SourceVersionID: workflowID,
		EnvironmentID:   environmentID,
	})
	if err != nil {
		return nil, mapWorkflowDeploymentError(err)
	}
	environmentVariableGroups, err := environmentVariableGroupsToProto(options.EnvironmentVariableGroups)
	if err != nil {
		return nil, mapWorkflowDeploymentError(err)
	}
	credentialSlots := make([]*v1.CredentialSlot, 0, len(options.CredentialSlots))
	for _, slot := range options.CredentialSlots {
		credentialSlots = append(credentialSlots, credentialSlotToProto(slot))
	}
	return &v1.GetWorkflowDeploymentOptionsResponse{
		EnvironmentVariableGroups: environmentVariableGroups,
		CredentialSlots:           credentialSlots,
	}, nil
}

func (s *ConsoleDeploymentService) DeployWorkflow(
	ctx context.Context,
	req *v1.DeployWorkflowRequest,
) (*v1.DeployWorkflowResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	environmentID, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	workflowID, err := parseUUID(req.GetWorkflowId(), v1.ErrorReason_APPDEPLOY_INVALID_WORKFLOW_ID.String())
	if err != nil {
		return nil, err
	}
	deployment := req.GetDeployment()
	credentials, err := credentialSelectionsFromProto(deployment.GetCredentials())
	if err != nil {
		return nil, err
	}
	environmentVariableGroups, err := environmentVariableGroupsFromProto(deployment.GetEnvironmentVariableGroups())
	if err != nil {
		return nil, mapWorkflowDeploymentError(err)
	}
	revision, err := s.command.DeployWorkflow(ctx, biz.DeployWorkflowCmd{
		TenantID:        principal.TenantID,
		TenantName:      principal.TenantName,
		OperatorID:      principal.AccountID,
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorName:    principal.AccountName,
		AppID:           principal.AppID,
		AppName:         principal.AppName,
		EnvironmentID:   environmentID,
		SourceVersionID: workflowID,
		EnvVarGroups:    environmentVariableGroups,
		Credentials:     credentials,
	})
	if err != nil {
		return nil, mapWorkflowDeploymentError(err)
	}
	return &v1.DeployWorkflowResponse{Operation: deploymentOperationReceiptToProto(revision)}, nil
}

func (s *ConsoleDeploymentService) UndeployWorkflow(
	ctx context.Context,
	req *v1.UndeployWorkflowRequest,
) (*v1.UndeployWorkflowResponse, error) {
	principal, err := consoleauth.RequirePrincipal(ctx, req.GetAppId())
	if err != nil {
		return nil, err
	}
	environmentID, err := parseUUID(req.GetEnvironmentId(), v1.ErrorReason_APPDEPLOY_INVALID_ENVIRONMENT_ID.String())
	if err != nil {
		return nil, err
	}
	workflowID, err := parseUUID(req.GetWorkflowId(), v1.ErrorReason_APPDEPLOY_INVALID_WORKFLOW_ID.String())
	if err != nil {
		return nil, err
	}
	revision, err := s.command.Undeploy(ctx, biz.UndeployCmd{
		TenantID:                principal.TenantID,
		TenantName:              principal.TenantName,
		OperatorID:              principal.AccountID,
		OperatorType:            biz.DeploymentOperatorTypeAccount,
		OperatorName:            principal.AccountName,
		AppID:                   principal.AppID,
		AppName:                 principal.AppName,
		EnvironmentID:           environmentID,
		ExpectedSourceVersionID: workflowID,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return &v1.UndeployWorkflowResponse{Operation: deploymentOperationReceiptToProto(revision)}, nil
}

func workflowPrecheckResponse(err error) (*v1.PrecheckWorkflowDeploymentResponse, error) {
	if err == nil {
		return &v1.PrecheckWorkflowDeploymentResponse{}, nil
	}
	var compatibilityErr *biz.RuntimeCompatibilityError
	if !errors.As(err, &compatibilityErr) {
		return nil, mapWorkflowDeploymentError(err)
	}
	unsupportedNodes := make(
		[]*v1.UnsupportedNode,
		0,
		len(compatibilityErr.UnsupportedNodes)+len(compatibilityErr.UnsupportedToolProviders),
	)
	for _, node := range compatibilityErr.UnsupportedNodes {
		unsupportedNodes = append(unsupportedNodes, unsupportedNodeToProto(node))
	}
	for _, node := range compatibilityErr.UnsupportedToolProviders {
		unsupportedNodes = append(unsupportedNodes, unsupportedNodeToProto(node))
	}
	return &v1.PrecheckWorkflowDeploymentResponse{UnsupportedNodes: unsupportedNodes}, nil
}

func unsupportedNodeToProto(node biz.UnsupportedNode) *v1.UnsupportedNode {
	out := &v1.UnsupportedNode{Id: node.ID, Type: node.Type, Title: node.Title}
	if node.Provider != nil {
		out.Provider = &v1.UnsupportedNodeProvider{
			PluginId:     node.Provider.PluginID,
			ProviderId:   node.Provider.ProviderID,
			ProviderType: node.Provider.ProviderType,
			ProviderName: node.Provider.ProviderName,
		}
	}
	if len(node.Paths) > 0 {
		out.WorkflowAsToolDependency = workflowAsToolDependencyToProto(node.Paths)
	}
	return out
}

func workflowScopeToProto(scope biz.WorkflowScope) *v1.WorkflowReference {
	out := &v1.WorkflowReference{
		AppId:          scope.AppID.String(),
		WorkflowId:     scope.WorkflowID.String(),
		Name:           scope.Name,
		Icon:           scope.Icon,
		IconBackground: scope.IconBackground,
		IconType:       scope.IconType,
	}
	if scope.IconURL != "" {
		out.IconUrl = &scope.IconURL
	}
	return out
}

func workflowPathToProto(path biz.WorkflowPath) *v1.WorkflowPath {
	workflows := make([]*v1.WorkflowReference, 0, len(path.Workflows))
	for _, workflow := range path.Workflows {
		workflows = append(workflows, workflowScopeToProto(workflow))
	}
	return &v1.WorkflowPath{Workflows: workflows}
}

func workflowAsToolDependencyToProto(paths []biz.WorkflowPath) *v1.WorkflowAsToolDependency {
	return &v1.WorkflowAsToolDependency{Paths: workflowPathsToProto(paths)}
}

func workflowPathsToProto(paths []biz.WorkflowPath) []*v1.WorkflowPath {
	converted := make([]*v1.WorkflowPath, 0, len(paths))
	for _, path := range paths {
		converted = append(converted, workflowPathToProto(path))
	}
	return converted
}

func envVarValueSourceFromProto(s v1.EnvVarValueSource) appdeploy.EnvVarValueSource {
	switch s {
	case v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CONFIGURED:
		return appdeploy.EnvVarValueSourceConfigured
	case v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_LAST_DEPLOYED:
		return appdeploy.EnvVarValueSourceLastDeployed
	case v1.EnvVarValueSource_ENV_VAR_VALUE_SOURCE_CUSTOM:
		return appdeploy.EnvVarValueSourceCustom
	default:
		return ""
	}
}

func environmentVariableGroupsFromProto(groups []*v1.WorkflowEnvironmentVariableInputGroup) ([]biz.WorkflowEnvVarInputGroup, error) {
	out := make([]biz.WorkflowEnvVarInputGroup, 0, len(groups))
	for _, group := range groups {
		workflowID, err := uuid.Parse(group.GetWorkflowId())
		if err != nil {
			return nil, fmt.Errorf("workflow env group has invalid workflow id %q: %w", group.GetWorkflowId(), biz.ErrInvalidArgument)
		}
		inputs := make([]biz.EnvVarInput, 0, len(group.GetEnvironmentVariables()))
		for _, in := range group.GetEnvironmentVariables() {
			value, err := environmentVariableInputValue(in.GetValue())
			if err != nil {
				return nil, fmt.Errorf("env var %q value: %w", in.GetKey(), err)
			}
			inputs = append(inputs, biz.EnvVarInput{
				Key:         in.GetKey(),
				Value:       value,
				ValueSource: envVarValueSourceFromProto(in.GetValueSource()),
			})
		}
		out = append(out, biz.WorkflowEnvVarInputGroup{WorkflowID: workflowID, EnvVars: inputs})
	}
	return out, nil
}

func environmentVariableInputValue(value *structpb.Value) (json.RawMessage, error) {
	if value == nil {
		return nil, nil
	}
	raw, err := json.Marshal(value.AsInterface())
	if err != nil {
		return nil, fmt.Errorf("encode json value: %w", err)
	}
	return raw, nil
}

func credentialSelectionsFromProto(inputs []*v1.CredentialSelectionInput) ([]biz.CredentialSelection, error) {
	out := make([]biz.CredentialSelection, 0, len(inputs))
	for _, in := range inputs {
		credentialID, err := parseUUID(in.GetCredentialId(), v1.ErrorReason_APPDEPLOY_INVALID_CREDENTIAL_ID.String())
		if err != nil {
			return nil, err
		}
		out = append(out, biz.CredentialSelection{
			ProviderID:   in.GetProviderId(),
			Category:     pluginCategoryFromProto(in.GetCategory()),
			CredentialID: credentialID,
		})
	}
	return out, nil
}

func pluginCategoryFromProto(c v1.PluginCategory) appdeploy.PluginCategory {
	switch c {
	case v1.PluginCategory_PLUGIN_CATEGORY_MODEL:
		return appdeploy.PluginCategoryModel
	case v1.PluginCategory_PLUGIN_CATEGORY_TOOL:
		return appdeploy.PluginCategoryTool
	default:
		return ""
	}
}

func consoleAppEnvironmentToProto(item biz.ConsoleAppEnvironment) *v1.AppEnvironment {
	environment := item.Environment
	return &v1.AppEnvironment{
		Id:          environment.ID.String(),
		DisplayName: environment.Name,
		Description: environment.Description,
		Status:      environmentStatusToProto(environment.Status),
		InUse:       item.InUse,
	}
}

func consoleEnvironmentDeploymentToProto(item biz.ConsoleEnvironmentDeployment) *v1.EnvironmentDeployment {
	environment := item.Environment
	return &v1.EnvironmentDeployment{
		DeploymentId: item.DeploymentID.String(),
		Environment: &v1.DeploymentEnvironment{
			Id:          environment.ID.String(),
			DisplayName: environment.Name,
			Description: environment.Description,
			Status:      environmentStatusToProto(environment.Status),
		},
		Deployment: consoleDeploymentStateToProto(item.Deployment),
		Access: &v1.EnvironmentAccess{
			EnableSite: item.Access.SiteEnabled,
			EnableApi:  item.Access.APIEnabled,
		},
	}
}

func consoleDeploymentStateToProto(state biz.ConsoleDeploymentState) *v1.EnvironmentDeploymentState {
	return &v1.EnvironmentDeploymentState{
		RuntimeState:    runtimeStateToProto(state.RuntimeState),
		CurrentVersion:  consoleWorkflowVersionToProto(state.CurrentVersion),
		VersionsBehind:  state.VersionsBehind,
		DeployedAt:      unixSecondsPtr(state.DeployedAt),
		DeployedBy:      consoleDeploymentOperatorToProto(state.DeployedBy),
		LatestOperation: consoleDeploymentOperationToProto(state.LatestOperation),
	}
}

func consoleWorkflowVersionToProto(version *biz.ConsoleWorkflowVersion) *v1.WorkflowVersion {
	if version == nil {
		return nil
	}
	out := &v1.WorkflowVersion{
		Id:            version.ID.String(),
		Version:       version.Version,
		MarkedName:    version.MarkedName,
		MarkedComment: version.MarkedComment,
		VersionNumber: version.VersionNumber,
		DslHash:       version.DSLHash,
		CreatedAt:     unixSeconds(version.CreatedAt),
	}
	if version.CreatedBy != nil {
		out.CreatedBy = &v1.SimpleAccount{
			Id:    version.CreatedBy.ID,
			Name:  version.CreatedBy.Name,
			Email: version.CreatedBy.Email,
		}
	}
	return out
}

func consoleDeploymentOperationToProto(operation *biz.ConsoleDeploymentOperation) *v1.EnvironmentDeploymentOperation {
	if operation == nil {
		return nil
	}
	return &v1.EnvironmentDeploymentOperation{
		Id:            operation.ID.String(),
		Type:          deploymentOperationTypeValueToProto(operation.Type),
		Status:        consoleDeploymentOperationStatusToProto(operation.Status),
		Operator:      consoleDeploymentOperatorToProto(operation.Operator),
		ActivityAt:    unixSeconds(operation.ActivityAt),
		TargetVersion: consoleWorkflowVersionToProto(operation.TargetVersion),
	}
}

func consoleDeploymentOperatorToProto(operator *biz.ConsoleDeploymentOperator) *v1.Operator {
	if operator == nil {
		return nil
	}
	out := &v1.Operator{
		Type:        deploymentOperatorTypeToProto(operator.Type),
		DisplayName: operator.DisplayName,
	}
	if operator.ID != nil {
		out.Id = operator.ID.String()
	}
	return out
}

func deploymentOperationReceiptToProto(revision *biz.DeploymentRevision) *v1.DeploymentOperationReceipt {
	return &v1.DeploymentOperationReceipt{
		Id:     revision.OperationID.String(),
		Type:   deploymentOperationTypeToProto(revision),
		Status: deploymentRevisionOperationStatusToProto(revision),
	}
}

func environmentVariableGroupsToProto(groups []biz.EnvironmentVariableGroup) ([]*v1.EnvironmentVariableGroup, error) {
	out := make([]*v1.EnvironmentVariableGroup, 0, len(groups))
	for _, group := range groups {
		slots := make([]*v1.EnvironmentVariableSlot, 0, len(group.Slots))
		for _, slot := range group.Slots {
			converted, err := environmentVariableSlotToProto(slot)
			if err != nil {
				return nil, err
			}
			slots = append(slots, converted)
		}
		converted := &v1.EnvironmentVariableGroup{EnvironmentVariableSlots: slots}
		if group.Owner.Root {
			converted.Owner = &v1.EnvironmentVariableGroup_FromApp{FromApp: workflowScopeToProto(group.Owner)}
		} else {
			converted.Owner = &v1.EnvironmentVariableGroup_FromWorkflowAsTool{FromWorkflowAsTool: &v1.WorkflowAsToolSource{
				Workflow: workflowScopeToProto(group.Owner),
				Paths:    workflowPathsToProto(group.Paths),
			}}
		}
		out = append(out, converted)
	}
	return out, nil
}

func environmentVariableSlotToProto(slot biz.EnvVarSlot) (*v1.EnvironmentVariableSlot, error) {
	out := &v1.EnvironmentVariableSlot{
		Key:                  slot.Key,
		ValueType:            envVarValueTypeToProto(slot.ValueType),
		Description:          slot.Description,
		HasConfiguredValue:   slot.HasConfiguredValue,
		HasLastDeployedValue: slot.HasLastDeployedValue,
	}
	if slot.HasConfiguredValue {
		value, err := environmentVariableValueToProto(slot.ValueType, slot.ConfiguredValue)
		if err != nil {
			return nil, fmt.Errorf("env var %q configured value: %w", slot.Key, err)
		}
		out.ConfiguredValue = value
	}
	if slot.HasLastDeployedValue {
		value, err := environmentVariableValueToProto(slot.ValueType, slot.LastDeployedValue)
		if err != nil {
			return nil, fmt.Errorf("env var %q last deployed value: %w", slot.Key, err)
		}
		out.LastDeployedValue = value
	}
	return out, nil
}

func environmentVariableValueToProto(valueType appdeploy.EnvVarValueType, value string) (*structpb.Value, error) {
	switch valueType {
	case appdeploy.EnvVarValueTypeString, appdeploy.EnvVarValueTypeSecret:
		return structpb.NewStringValue(value), nil
	case appdeploy.EnvVarValueTypeNumber:
		number, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, fmt.Errorf("parse number: %w", err)
		}
		return structpb.NewNumberValue(number), nil
	case appdeploy.EnvVarValueTypeLLM:
		var decoded any
		if err := json.Unmarshal([]byte(value), &decoded); err != nil {
			return nil, fmt.Errorf("parse llm value: %w", err)
		}
		converted, err := structpb.NewValue(decoded)
		if err != nil {
			return nil, fmt.Errorf("encode llm value: %w", err)
		}
		return converted, nil
	default:
		return nil, fmt.Errorf("unsupported env var value type %q: %w", valueType, biz.ErrInvalidArgument)
	}
}

func deploymentOperationTypeToProto(revision *biz.DeploymentRevision) v1.DeploymentOperationType {
	if revision.IsUndeploy() {
		return v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_UNDEPLOY
	}
	return v1.DeploymentOperationType_DEPLOYMENT_OPERATION_TYPE_DEPLOY
}

func deploymentRevisionOperationStatusToProto(revision *biz.DeploymentRevision) v1.DeploymentOperationStatus {
	switch revision.Status {
	case appdeploy.RevisionStatusPreparing, appdeploy.RevisionStatusReady:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS
	case appdeploy.RevisionStatusApplied:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_SUCCEEDED
	case appdeploy.RevisionStatusFailed:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_FAILED
	default:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_UNSPECIFIED
	}
}

func consoleDeploymentOperationStatusToProto(status biz.DeploymentOperationStatus) v1.DeploymentOperationStatus {
	switch status {
	case biz.DeploymentOperationStatusProcessing, biz.DeploymentOperationStatusDeploying:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_IN_PROGRESS
	case biz.DeploymentOperationStatusSucceeded:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_SUCCEEDED
	case biz.DeploymentOperationStatusFailed:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_FAILED
	default:
		return v1.DeploymentOperationStatus_DEPLOYMENT_OPERATION_STATUS_UNSPECIFIED
	}
}

func runtimeStateToProto(state appdeploy.InstanceState) v1.RuntimeState {
	switch state {
	case appdeploy.InstanceStateUndeployed:
		return v1.RuntimeState_RUNTIME_STATE_UNDEPLOYED
	case appdeploy.InstanceStateStarting:
		return v1.RuntimeState_RUNTIME_STATE_STARTING
	case appdeploy.InstanceStateRunning:
		return v1.RuntimeState_RUNTIME_STATE_RUNNING
	case appdeploy.InstanceStateStopping:
		return v1.RuntimeState_RUNTIME_STATE_STOPPING
	case appdeploy.InstanceStateError:
		return v1.RuntimeState_RUNTIME_STATE_ERROR
	case appdeploy.InstanceStateUnknown:
		return v1.RuntimeState_RUNTIME_STATE_UNKNOWN
	default:
		return v1.RuntimeState_RUNTIME_STATE_UNSPECIFIED
	}
}

func runtimeStateFromProto(state v1.RuntimeState) appdeploy.InstanceState {
	switch state {
	case v1.RuntimeState_RUNTIME_STATE_UNDEPLOYED:
		return appdeploy.InstanceStateUndeployed
	case v1.RuntimeState_RUNTIME_STATE_STARTING:
		return appdeploy.InstanceStateStarting
	case v1.RuntimeState_RUNTIME_STATE_RUNNING:
		return appdeploy.InstanceStateRunning
	case v1.RuntimeState_RUNTIME_STATE_STOPPING:
		return appdeploy.InstanceStateStopping
	case v1.RuntimeState_RUNTIME_STATE_ERROR:
		return appdeploy.InstanceStateError
	case v1.RuntimeState_RUNTIME_STATE_UNKNOWN:
		return appdeploy.InstanceStateUnknown
	default:
		return ""
	}
}

func unixSecondsPtr(t *time.Time) float64 {
	if t == nil {
		return 0
	}
	return unixSeconds(*t)
}

func credentialSlotToProto(slot biz.CredentialSlot) *v1.CredentialSlot {
	candidates := make([]*v1.CredentialCandidate, 0, len(slot.Candidates))
	for _, c := range slot.Candidates {
		candidates = append(candidates, &v1.CredentialCandidate{
			CredentialId:   c.ID.String(),
			ProviderId:     c.ProviderID,
			Category:       pluginCategoryToProto(c.Category),
			DisplayName:    c.DisplayName,
			FromEnterprise: c.FromEnterprise,
		})
	}
	out := &v1.CredentialSlot{
		ProviderId: slot.ProviderID,
		Category:   pluginCategoryToProto(slot.Category),
		Candidates: candidates,
		Icon:       slot.Icon,
		IconDark:   slot.IconDark,
	}
	if id := slot.LastDeployedCredentialID; id != nil {
		credentialID := id.String()
		out.LastDeployedCredentialId = &credentialID
	}
	if dependency := slot.WorkflowAsToolDependency; dependency != nil {
		out.WorkflowAsToolDependency = workflowAsToolDependencyToProto(dependency.Paths)
	}
	return out
}
