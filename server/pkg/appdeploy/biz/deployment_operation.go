package biz

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

var (
	ErrDeploymentOperationNotFound = errors.New("deployment operation not found")
	ErrDeploymentOperationConflict = errors.New("deployment operation state changed")
)

type DeploymentOperationType string

const (
	DeploymentOperationTypeDeploy   DeploymentOperationType = "deploy"
	DeploymentOperationTypeUndeploy DeploymentOperationType = "undeploy"
)

var deploymentOperationTypes = []DeploymentOperationType{
	DeploymentOperationTypeDeploy,
	DeploymentOperationTypeUndeploy,
}

func (t DeploymentOperationType) Valid() bool {
	return slices.Contains(deploymentOperationTypes, t)
}

type DeploymentOperationStatus string

// There is deliberately no rejected status: an operation a guard turned away
// and an operation that failed mid-flight both end failed, and the failure
// code carries the difference.
const (
	DeploymentOperationStatusProcessing DeploymentOperationStatus = "processing"
	DeploymentOperationStatusDeploying  DeploymentOperationStatus = "deploying"
	DeploymentOperationStatusSucceeded  DeploymentOperationStatus = "succeeded"
	DeploymentOperationStatusFailed     DeploymentOperationStatus = "failed"
)

func (s DeploymentOperationStatus) Terminal() bool {
	return s == DeploymentOperationStatusSucceeded ||
		s == DeploymentOperationStatusFailed
}

type DeploymentOperatorType string

const (
	DeploymentOperatorTypeAccount        DeploymentOperatorType = "account"
	DeploymentOperatorTypeServiceAccount DeploymentOperatorType = "service_account"
	DeploymentOperatorTypeSystem         DeploymentOperatorType = "system"
	// DeploymentOperatorTypeDashboardAccount is a platform administrator acting
	// from the dashboard rather than a member of the tenant that owns the app.
	// Audit has to tell the two apart: one is the app's own team, the other is
	// someone with authority over every tenant.
	DeploymentOperatorTypeDashboardAccount DeploymentOperatorType = "dashboard_account"
)

var deploymentOperatorTypes = []DeploymentOperatorType{
	DeploymentOperatorTypeAccount,
	DeploymentOperatorTypeServiceAccount,
	DeploymentOperatorTypeSystem,
	DeploymentOperatorTypeDashboardAccount,
}

func (t DeploymentOperatorType) Valid() bool {
	return slices.Contains(deploymentOperatorTypes, t)
}

type DeploymentOperationFailureCode string

const (
	DeploymentOperationFailureCodeDeploymentInProgress           DeploymentOperationFailureCode = "DEPLOYMENT_IN_PROGRESS"
	DeploymentOperationFailureCodeNothingToUndeploy              DeploymentOperationFailureCode = "NOTHING_TO_UNDEPLOY"
	DeploymentOperationFailureCodeDeploymentStateChanged         DeploymentOperationFailureCode = "DEPLOYMENT_STATE_CHANGED"
	DeploymentOperationFailureCodeApplicationUnavailable         DeploymentOperationFailureCode = "APPLICATION_UNAVAILABLE"
	DeploymentOperationFailureCodeTargetEnvironmentUnavailable   DeploymentOperationFailureCode = "TARGET_ENVIRONMENT_UNAVAILABLE"
	DeploymentOperationFailureCodeTargetEnvironmentRemoved       DeploymentOperationFailureCode = "TARGET_ENVIRONMENT_REMOVED"
	DeploymentOperationFailureCodeTargetEnvironmentInvalid       DeploymentOperationFailureCode = "TARGET_ENVIRONMENT_INVALID"
	DeploymentOperationFailureCodeTargetEnvironmentAccessDenied  DeploymentOperationFailureCode = "TARGET_ENVIRONMENT_ACCESS_DENIED"
	DeploymentOperationFailureCodeVersionUnavailable             DeploymentOperationFailureCode = "VERSION_UNAVAILABLE"
	DeploymentOperationFailureCodeVersionNotDeployable           DeploymentOperationFailureCode = "VERSION_NOT_DEPLOYABLE"
	DeploymentOperationFailureCodeRequiredConfigurationMissing   DeploymentOperationFailureCode = "REQUIRED_CONFIGURATION_MISSING"
	DeploymentOperationFailureCodeDeploymentConfigurationInvalid DeploymentOperationFailureCode = "DEPLOYMENT_CONFIGURATION_INVALID"
	DeploymentOperationFailureCodeCredentialUnavailable          DeploymentOperationFailureCode = "CREDENTIAL_UNAVAILABLE"
	DeploymentOperationFailureCodeRuntimeUnavailable             DeploymentOperationFailureCode = "RUNTIME_UNAVAILABLE"
	DeploymentOperationFailureCodeDeploymentTimeout              DeploymentOperationFailureCode = "DEPLOYMENT_TIMEOUT"
	DeploymentOperationFailureCodeDeploymentInterrupted          DeploymentOperationFailureCode = "DEPLOYMENT_INTERRUPTED"
	DeploymentOperationFailureCodeInternalError                  DeploymentOperationFailureCode = "INTERNAL_ERROR"
	// DeploymentOperationFailureCodeEnvironmentCPUPoolExhausted is a capacity
	// refusal, not a fault: the environment's pool has no room for another app.
	DeploymentOperationFailureCodeEnvironmentCPUPoolExhausted DeploymentOperationFailureCode = "ENVIRONMENT_CPU_POOL_EXHAUSTED"
	// DeploymentOperationFailureCodeAppRunnerEnvCPULimitExceeded is the level
	// above: the environment pools together no longer fit the license, so no
	// new occupancy is admitted anywhere until the ledger is put right.
	DeploymentOperationFailureCodeAppRunnerEnvCPULimitExceeded DeploymentOperationFailureCode = "APP_RUNNER_ENV_CPU_LIMIT_EXCEEDED"
)

var deploymentOperationFailureCodes = []DeploymentOperationFailureCode{
	DeploymentOperationFailureCodeDeploymentInProgress,
	DeploymentOperationFailureCodeNothingToUndeploy,
	DeploymentOperationFailureCodeDeploymentStateChanged,
	DeploymentOperationFailureCodeApplicationUnavailable,
	DeploymentOperationFailureCodeTargetEnvironmentUnavailable,
	DeploymentOperationFailureCodeTargetEnvironmentRemoved,
	DeploymentOperationFailureCodeTargetEnvironmentInvalid,
	DeploymentOperationFailureCodeTargetEnvironmentAccessDenied,
	DeploymentOperationFailureCodeVersionUnavailable,
	DeploymentOperationFailureCodeVersionNotDeployable,
	DeploymentOperationFailureCodeRequiredConfigurationMissing,
	DeploymentOperationFailureCodeDeploymentConfigurationInvalid,
	DeploymentOperationFailureCodeCredentialUnavailable,
	DeploymentOperationFailureCodeRuntimeUnavailable,
	DeploymentOperationFailureCodeDeploymentTimeout,
	DeploymentOperationFailureCodeDeploymentInterrupted,
	DeploymentOperationFailureCodeInternalError,
	DeploymentOperationFailureCodeEnvironmentCPUPoolExhausted,
	DeploymentOperationFailureCodeAppRunnerEnvCPULimitExceeded,
}

func (c DeploymentOperationFailureCode) Valid() bool {
	return slices.Contains(deploymentOperationFailureCodes, c)
}

type DeploymentOperation struct {
	ID                  uuid.UUID
	TenantID            uuid.UUID
	TenantName          string
	OperatorType        DeploymentOperatorType
	OperatorID          *uuid.UUID
	OperatorName        *string
	AppID               uuid.UUID
	AppName             string
	EnvironmentID       uuid.UUID
	EnvironmentName     *string
	SourceVersionID     uuid.UUID
	SourceVersion       *string
	SourceVersionName   *string
	SourceVersionNumber *int32
	SourceDSLHash       *string
	Type                DeploymentOperationType
	Status              DeploymentOperationStatus
	FailureCode         *DeploymentOperationFailureCode
	FailureMessage      *string
	RequestedAt         time.Time
	StartedAt           *time.Time
	FinalizedAt         *time.Time
}

// FailureText is what an operator reads. Operations finalized before the
// message column existed carry a code alone, and the dashboard keeps no wording
// of its own to fall back on.
func (operation *DeploymentOperation) FailureText() string {
	if operation.FailureMessage != nil && *operation.FailureMessage != "" {
		return *operation.FailureMessage
	}
	if operation.FailureCode == nil {
		return ""
	}
	return defaultFailureMessage(*operation.FailureCode)
}

func (operation *DeploymentOperation) FailedDeploy() bool {
	return operation != nil &&
		operation.Type == DeploymentOperationTypeDeploy &&
		operation.Status == DeploymentOperationStatusFailed
}

// DeploymentOperationSnapshot is what an operation records about the version it
// acted on, so the record survives version metadata changing or becoming unavailable.
type DeploymentOperationSnapshot struct {
	EnvironmentName     *string
	SourceVersion       *string
	SourceVersionName   *string
	SourceVersionNumber *int32
	SourceDSLHash       *string
}

// describeVersionFrom copies an operation's account of the version it acted on.
func (s *DeploymentOperationSnapshot) describeVersionFrom(operation *DeploymentOperation) {
	s.SourceVersion = operation.SourceVersion
	s.SourceVersionName = operation.SourceVersionName
	s.SourceVersionNumber = operation.SourceVersionNumber
	s.SourceDSLHash = operation.SourceDSLHash
}

type MarkDeploymentOperationDeployingCmd struct {
	ID        uuid.UUID
	Snapshot  DeploymentOperationSnapshot
	StartedAt time.Time
}

type FinalizeDeploymentOperationCmd struct {
	ID          uuid.UUID
	Snapshot    DeploymentOperationSnapshot
	Failure     *DeploymentOperationFailure
	FinalizedAt time.Time
}

func (cmd FinalizeDeploymentOperationCmd) ValidateFailure() error {
	if cmd.ID == uuid.Nil ||
		cmd.FinalizedAt.IsZero() ||
		cmd.Failure == nil ||
		!cmd.Failure.Code.Valid() {
		return ErrInvalidArgument
	}
	return nil
}

func (cmd FinalizeDeploymentOperationCmd) ValidateSuccess() error {
	if cmd.ID == uuid.Nil || cmd.FinalizedAt.IsZero() || cmd.Failure != nil {
		return ErrInvalidArgument
	}
	return nil
}

type FailDeploymentOperationsByEnvironmentCmd struct {
	EnvironmentID uuid.UUID
	FinalizedAt   time.Time
}

type DeploymentOperationSelector struct {
	TenantIDs      []uuid.UUID
	AppIDs         []uuid.UUID
	EnvironmentIDs []uuid.UUID
	OperatorIDs    []uuid.UUID
	Types          []DeploymentOperationType
	Statuses       []DeploymentOperationStatus
	FailureCodes   []DeploymentOperationFailureCode
	Since          *time.Time
	Until          *time.Time
}

type DeploymentOperationAppQuery struct {
	EnvironmentID uuid.UUID
	TenantID      uuid.UUID
	Search        string
	Page          pagination.PageOption
}

// DeploymentOperationApp is an app the ledger has an operation for, named as the
// most recent one recorded it. The ledger is the only source here: an app Dify
// has since deleted still belongs in the filter of a history it appears in.
type DeploymentOperationApp struct {
	AppID    uuid.UUID
	TenantID uuid.UUID
	AppName  string
}

type DeploymentOperationRepo interface {
	data.AttachableTransactionalRepository[DeploymentOperationTxRepo]
	CreateProcessing(ctx context.Context, operation *DeploymentOperation) error
	MarkDeploying(ctx context.Context, cmd MarkDeploymentOperationDeployingCmd) error
	FailProcessing(ctx context.Context, cmd FinalizeDeploymentOperationCmd) error
	Fail(ctx context.Context, cmd FinalizeDeploymentOperationCmd) error
	Get(ctx context.Context, id uuid.UUID) (*DeploymentOperation, error)
	ListByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*DeploymentOperation, error)
	ListLatestByRefs(ctx context.Context, refs []DeploymentRef) (map[DeploymentRef]*DeploymentOperation, error)
	ListPage(ctx context.Context, selector DeploymentOperationSelector, page pagination.PageOption) ([]*DeploymentOperation, int, error)
	CountByEnvironment(ctx context.Context, selector DeploymentOperationSelector) (map[uuid.UUID]int64, error)
	ListApps(ctx context.Context, query DeploymentOperationAppQuery) ([]*DeploymentOperationApp, int, error)
}

// DeploymentOperationTxRepo is available only inside a DeploymentOperationRepo transaction.
type DeploymentOperationTxRepo interface {
	CreateProcessing(ctx context.Context, operation *DeploymentOperation) error
	MarkDeploying(ctx context.Context, cmd MarkDeploymentOperationDeployingCmd) error
	FailProcessing(ctx context.Context, cmd FinalizeDeploymentOperationCmd) error
	Fail(ctx context.Context, cmd FinalizeDeploymentOperationCmd) error
	Succeed(ctx context.Context, cmd FinalizeDeploymentOperationCmd) error
	GetForUpdate(ctx context.Context, id uuid.UUID) (*DeploymentOperation, error)
	LatestForUpdate(ctx context.Context, ref DeploymentRef) (*DeploymentOperation, error)
}

type DeploymentOperationUsecase struct {
	operations DeploymentOperationRepo
}

func NewDeploymentOperationUsecase(operations DeploymentOperationRepo) *DeploymentOperationUsecase {
	return &DeploymentOperationUsecase{operations: operations}
}

func (uc *DeploymentOperationUsecase) ListPage(
	ctx context.Context,
	selector DeploymentOperationSelector,
	page pagination.PageOption,
) ([]*DeploymentOperation, int, error) {
	return uc.operations.ListPage(ctx, selector, page)
}

func (uc *DeploymentOperationUsecase) ListApps(
	ctx context.Context,
	query DeploymentOperationAppQuery,
) ([]*DeploymentOperationApp, int, error) {
	return uc.operations.ListApps(ctx, query)
}
