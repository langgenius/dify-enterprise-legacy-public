package biz

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/workflow"
)

var ErrConsoleDeploymentWorkflowList = errors.New("console deployment workflow list failed")

type ConsoleDeploymentScope struct {
	TenantID uuid.UUID
	AppID    uuid.UUID
}

type ConsoleAppEnvironment struct {
	Environment *Environment
	InUse       bool
}

type ConsoleEnvironmentAccess struct {
	SiteEnabled bool
	APIEnabled  bool
}

type ConsoleEnvironmentDeployment struct {
	DeploymentID uuid.UUID
	Environment  *Environment
	Access       ConsoleEnvironmentAccess
	Deployment   ConsoleDeploymentState
}

type ConsoleDeploymentState struct {
	// RuntimeState is what the app-runner is doing with this deployment right
	// now. How the last deploy itself went is LatestOperation's answer, never
	// this one's.
	RuntimeState    appdeploy.InstanceState
	CurrentVersion  *ConsoleWorkflowVersion
	VersionsBehind  *uint32
	DeployedAt      *time.Time
	DeployedBy      *ConsoleDeploymentOperator
	LatestOperation *ConsoleDeploymentOperation
}

type ConsoleWorkflowVersion struct {
	ID            uuid.UUID
	Version       string
	MarkedName    string
	MarkedComment string
	VersionNumber *int32
	DSLHash       string
	CreatedAt     time.Time
	CreatedBy     *ConsoleWorkflowVersionCreator
}

type ConsoleWorkflowVersionCreator struct {
	ID    string
	Name  string
	Email string
}

type ConsoleDeploymentOperator struct {
	Type        DeploymentOperatorType
	ID          *uuid.UUID
	DisplayName string
}

type ConsoleDeploymentOperation struct {
	ID            uuid.UUID
	Type          DeploymentOperationType
	Status        DeploymentOperationStatus
	Operator      *ConsoleDeploymentOperator
	ActivityAt    time.Time
	TargetVersion *ConsoleWorkflowVersion
}

type ConsoleDeploymentQueryUsecase struct {
	states         *DeploymentStateQueryUsecase
	webAppSettings *EnvironmentWebAppSettingUsecase
	apiSettings    *EnvironmentAPISettingUsecase
	environments   *EnvironmentQueryUsecase
	instances      *InstanceStateResolver
	workflows      workflow.WorkflowUsecase
}

func NewConsoleDeploymentQueryUsecase(
	states *DeploymentStateQueryUsecase,
	webAppSettings *EnvironmentWebAppSettingUsecase,
	apiSettings *EnvironmentAPISettingUsecase,
	environments *EnvironmentQueryUsecase,
	instances *InstanceStateResolver,
	workflows workflow.WorkflowUsecase,
) *ConsoleDeploymentQueryUsecase {
	return &ConsoleDeploymentQueryUsecase{
		states:         states,
		webAppSettings: webAppSettings,
		apiSettings:    apiSettings,
		environments:   environments,
		instances:      instances,
		workflows:      workflows,
	}
}

func (uc *ConsoleDeploymentQueryUsecase) ListAppEnvironments(
	ctx context.Context,
	scope ConsoleDeploymentScope,
) ([]ConsoleAppEnvironment, error) {
	states, err := uc.states.ListByApp(ctx, scope.TenantID, scope.AppID)
	if err != nil {
		return nil, err
	}
	stateByEnvironmentID := make(map[uuid.UUID]DeploymentState, len(states))
	for _, state := range states {
		stateByEnvironmentID[state.Deployment.EnvironmentID] = state
	}
	environments, err := uc.environments.List(ctx, ListEnvironmentsFilter{
		Status: appdeploy.EnvironmentStatusReady,
	})
	if err != nil {
		return nil, err
	}
	sortConsoleAppEnvironments(environments)
	items := make([]ConsoleAppEnvironment, 0, len(environments))
	for _, environment := range environments {
		state, ok := stateByEnvironmentID[environment.ID]
		items = append(items, ConsoleAppEnvironment{
			Environment: environment,
			InUse:       ok && consoleDeploymentInUse(state),
		})
	}
	return items, nil
}

func (uc *ConsoleDeploymentQueryUsecase) ListEnvironmentDeployments(
	ctx context.Context,
	scope ConsoleDeploymentScope,
) ([]ConsoleEnvironmentDeployment, error) {
	return uc.listEnvironmentDeployments(ctx, scope, ListEnvironmentsFilter{})
}

func (uc *ConsoleDeploymentQueryUsecase) GetEnvironmentDeployment(
	ctx context.Context,
	scope ConsoleDeploymentScope,
	environmentID uuid.UUID,
) (*ConsoleEnvironmentDeployment, error) {
	items, err := uc.listEnvironmentDeployments(ctx, scope, ListEnvironmentsFilter{
		EnvironmentID: environmentID,
	})
	if err != nil {
		return nil, err
	}
	if len(items) != 1 {
		return nil, ErrEnvironmentNotFound
	}
	return &items[0], nil
}

func (uc *ConsoleDeploymentQueryUsecase) listEnvironmentDeployments(
	ctx context.Context,
	scope ConsoleDeploymentScope,
	environmentFilter ListEnvironmentsFilter,
) ([]ConsoleEnvironmentDeployment, error) {
	states, err := uc.states.ListByApp(ctx, scope.TenantID, scope.AppID)
	if err != nil {
		return nil, err
	}
	workflowVersions, err := uc.workflows.ListByApp(ctx, scope.TenantID, scope.AppID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrConsoleDeploymentWorkflowList, err)
	}
	webAppSettings, err := uc.webAppSettings.ListByApp(ctx, scope.TenantID, scope.AppID)
	if err != nil {
		return nil, err
	}
	apiSettings, err := uc.apiSettings.ListByApp(ctx, scope.TenantID, scope.AppID)
	if err != nil {
		return nil, err
	}
	environments, err := uc.environments.List(ctx, environmentFilter)
	if err != nil {
		return nil, err
	}
	instanceStates, err := uc.instances.Resolve(ctx, states, environments)
	if err != nil {
		return nil, err
	}
	return consoleEnvironmentDeploymentItems(
		states,
		environments,
		consoleEnvironmentAccessByID(webAppSettings, apiSettings),
		newConsoleWorkflowVersionCatalog(workflowVersions),
		instanceStates,
	), nil
}

func sortConsoleAppEnvironments(environments []*Environment) {
	sort.Slice(environments, func(i, j int) bool {
		left, right := environments[i], environments[j]
		if left.CreatedAt.Equal(right.CreatedAt) {
			return left.ID.String() < right.ID.String()
		}
		return left.CreatedAt.Before(right.CreatedAt)
	})
}

func consoleDeploymentInUse(state DeploymentState) bool {
	return state.ServingRevision != nil
}

func consoleEnvironmentDeploymentItems(
	states []DeploymentState,
	environments []*Environment,
	accessByEnvironmentID map[uuid.UUID]ConsoleEnvironmentAccess,
	versions consoleWorkflowVersionCatalog,
	instanceStates map[uuid.UUID]appdeploy.InstanceState,
) []ConsoleEnvironmentDeployment {
	environmentsByID := make(map[uuid.UUID]*Environment, len(environments))
	for _, environment := range environments {
		environmentsByID[environment.ID] = environment
	}
	items := make([]ConsoleEnvironmentDeployment, 0, len(states))
	for _, state := range states {
		instanceState := instanceStates[state.Deployment.ID]
		if !consoleDeploymentVisible(instanceState, state.LatestOperation) {
			continue
		}
		environment, ok := environmentsByID[state.Deployment.EnvironmentID]
		if !ok {
			continue
		}
		items = append(items, ConsoleEnvironmentDeployment{
			DeploymentID: state.Deployment.ID,
			Environment:  environment,
			Access:       accessByEnvironmentID[environment.ID],
			Deployment:   consoleDeploymentState(state, versions, instanceState),
		})
	}
	return items
}

func consoleEnvironmentAccessByID(
	webAppSettings []*EnvironmentWebAppSetting,
	apiSettings []*EnvironmentAPISetting,
) map[uuid.UUID]ConsoleEnvironmentAccess {
	accessByEnvironmentID := make(map[uuid.UUID]ConsoleEnvironmentAccess, len(webAppSettings)+len(apiSettings))
	for _, setting := range webAppSettings {
		access := accessByEnvironmentID[setting.EnvironmentID]
		access.SiteEnabled = setting.Enabled
		accessByEnvironmentID[setting.EnvironmentID] = access
	}
	for _, setting := range apiSettings {
		access := accessByEnvironmentID[setting.EnvironmentID]
		access.APIEnabled = setting.Enabled
		accessByEnvironmentID[setting.EnvironmentID] = access
	}
	return accessByEnvironmentID
}

func consoleDeploymentState(
	state DeploymentState,
	versions consoleWorkflowVersionCatalog,
	instanceState appdeploy.InstanceState,
) ConsoleDeploymentState {
	out := ConsoleDeploymentState{
		RuntimeState:    instanceState,
		LatestOperation: consoleDeploymentOperation(state.LatestOperation, versions),
	}
	if state.ServingRevision == nil {
		return out
	}
	out.CurrentVersion = consoleServingWorkflowVersion(state.ServingRevision, state.ServingOperation, versions)
	out.VersionsBehind = versions.lag(state.ServingRevision)
	out.DeployedAt = state.ServingRevision.FinalizedAt
	out.DeployedBy = consoleDeploymentOperator(state.ServingOperation)
	return out
}

// A deployment nothing is serving and nothing is moving has no row on the
// console. A deploy that failed on its way to the first revision is exactly
// that state and still needs its row: the instance state no longer carries the
// failure, so the operation on the row is what the console reads it from.
func consoleDeploymentVisible(instanceState appdeploy.InstanceState, latestOperation *DeploymentOperation) bool {
	return instanceState != appdeploy.InstanceStateUndeployed || latestOperation.FailedDeploy()
}

func consoleServingWorkflowVersion(
	revision *DeploymentRevision,
	operation *DeploymentOperation,
	versions consoleWorkflowVersionCatalog,
) *ConsoleWorkflowVersion {
	if revision.IsUndeploy() {
		return nil
	}
	return resolveConsoleWorkflowVersion(
		revision.Target.SourceVersionID,
		versions,
		consoleWorkflowVersionSnapshotFor(operation),
	)
}

func consoleDeploymentOperation(
	operation *DeploymentOperation,
	versions consoleWorkflowVersionCatalog,
) *ConsoleDeploymentOperation {
	if operation == nil {
		return nil
	}
	activityAt := operation.RequestedAt
	if operation.FinalizedAt != nil {
		activityAt = *operation.FinalizedAt
	}
	out := &ConsoleDeploymentOperation{
		ID:         operation.ID,
		Type:       operation.Type,
		Status:     operation.Status,
		Operator:   consoleDeploymentOperator(operation),
		ActivityAt: activityAt,
	}
	if operation.Type == DeploymentOperationTypeUndeploy {
		return out
	}
	out.TargetVersion = resolveConsoleWorkflowVersion(
		operation.SourceVersionID,
		versions,
		consoleWorkflowVersionSnapshotFor(operation),
	)
	return out
}

func consoleDeploymentOperator(operation *DeploymentOperation) *ConsoleDeploymentOperator {
	if operation == nil {
		return nil
	}
	return &ConsoleDeploymentOperator{
		Type:        operation.OperatorType,
		ID:          operation.OperatorID,
		DisplayName: consoleStringValue(operation.OperatorName),
	}
}

const consoleDraftWorkflowVersion = "draft"

type consoleWorkflowVersionCatalog struct {
	versionsBehind map[string]uint32
	published      map[string]*workflow.DifyWorkflow
}

func newConsoleWorkflowVersionCatalog(items []*workflow.DifyWorkflow) consoleWorkflowVersionCatalog {
	catalog := consoleWorkflowVersionCatalog{
		versionsBehind: make(map[string]uint32, len(items)),
		published:      make(map[string]*workflow.DifyWorkflow, len(items)),
	}
	var publishedCount uint32
	for _, item := range items {
		if item == nil || item.Version == consoleDraftWorkflowVersion {
			continue
		}
		catalog.versionsBehind[item.ID] = publishedCount
		publishedCount++
		catalog.published[item.ID] = item
	}
	return catalog
}

func (c consoleWorkflowVersionCatalog) lag(revision *DeploymentRevision) *uint32 {
	if revision == nil || revision.IsUndeploy() || revision.Target.SourceVersionID == uuid.Nil {
		return nil
	}
	return c.lagOf(revision.Target.SourceVersionID)
}

func (c consoleWorkflowVersionCatalog) lagOf(sourceVersionID uuid.UUID) *uint32 {
	lag, ok := c.versionsBehind[sourceVersionID.String()]
	if !ok {
		return nil
	}
	return &lag
}

type consoleWorkflowVersionSnapshot struct {
	Version    string
	MarkedName string
	Number     *int32
	DSLHash    string
}

func resolveConsoleWorkflowVersion(
	sourceVersionID uuid.UUID,
	catalog consoleWorkflowVersionCatalog,
	snapshot consoleWorkflowVersionSnapshot,
) *ConsoleWorkflowVersion {
	out := &ConsoleWorkflowVersion{
		ID:            sourceVersionID,
		Version:       snapshot.Version,
		MarkedName:    snapshot.MarkedName,
		VersionNumber: snapshot.Number,
		DSLHash:       snapshot.DSLHash,
	}
	published, ok := catalog.published[sourceVersionID.String()]
	if !ok {
		return out
	}
	out.Version = published.Version
	out.MarkedName = published.MarkedName
	out.MarkedComment = published.MarkedComment
	if published.VersionNumber != nil {
		out.VersionNumber = published.VersionNumber
	}
	out.CreatedAt = published.CreatedAt
	out.CreatedBy = &ConsoleWorkflowVersionCreator{
		ID:    published.CreatedByID,
		Name:  published.CreatedByName,
		Email: published.CreatedByEmail,
	}
	return out
}

func consoleWorkflowVersionSnapshotFor(operation *DeploymentOperation) consoleWorkflowVersionSnapshot {
	if operation == nil {
		return consoleWorkflowVersionSnapshot{}
	}
	return consoleWorkflowVersionSnapshot{
		Version:    consoleStringValue(operation.SourceVersion),
		MarkedName: consoleStringValue(operation.SourceVersionName),
		Number:     operation.SourceVersionNumber,
		DSLHash:    consoleStringValue(operation.SourceDSLHash),
	}
}

func consoleStringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
