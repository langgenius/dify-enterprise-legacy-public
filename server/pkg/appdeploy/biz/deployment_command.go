package biz

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type DeployWorkflowCmd struct {
	TenantID        uuid.UUID
	TenantName      string
	OperatorID      uuid.UUID
	OperatorType    DeploymentOperatorType
	OperatorName    string
	AppID           uuid.UUID
	AppName         string
	EnvironmentID   uuid.UUID
	SourceVersionID uuid.UUID
	EnvVarGroups    []WorkflowEnvVarInputGroup
	Credentials     []CredentialSelection
}

type WorkflowEnvVarInputGroup struct {
	WorkflowID uuid.UUID
	EnvVars    []EnvVarInput
}

type UndeployCmd struct {
	TenantID                uuid.UUID
	TenantName              string
	OperatorID              uuid.UUID
	OperatorType            DeploymentOperatorType
	OperatorName            string
	AppID                   uuid.UUID
	AppName                 string
	EnvironmentID           uuid.UUID
	ExpectedSourceVersionID uuid.UUID
}

type DeploymentCommandUsecase struct {
	deployments  DeploymentRepo
	revisions    DeploymentRevisionRepo
	operations   DeploymentOperationRepo
	lifecycle    *DeploymentLifecycle
	environments EnvironmentRepo
	builder      *WorkflowBuilder
	drafts       *DeploymentDraftBuilder
	converge     EnvironmentConvergeRequester
	cpuLimiter   AppRunnerEnvCPULimiter
	logger       *slog.Logger
	now          func() time.Time
}

type DeploymentCommandUsecaseParams struct {
	Deployments  DeploymentRepo
	Revisions    DeploymentRevisionRepo
	Operations   DeploymentOperationRepo
	Lifecycle    *DeploymentLifecycle
	Environments EnvironmentRepo
	Builder      *WorkflowBuilder
	Drafts       *DeploymentDraftBuilder
	Converge     EnvironmentConvergeRequester
	CPULimiter   AppRunnerEnvCPULimiter
	Logger       *slog.Logger
}

func NewDeploymentCommandUsecase(params DeploymentCommandUsecaseParams) *DeploymentCommandUsecase {
	return &DeploymentCommandUsecase{
		deployments:  params.Deployments,
		revisions:    params.Revisions,
		operations:   params.Operations,
		lifecycle:    params.Lifecycle,
		environments: params.Environments,
		builder:      params.Builder,
		drafts:       params.Drafts,
		converge:     params.Converge,
		cpuLimiter:   params.CPULimiter,
		logger:       params.Logger,
		now:          timeNow,
	}
}

func (uc *DeploymentCommandUsecase) DeployWorkflow(ctx context.Context, cmd DeployWorkflowCmd) (*DeploymentRevision, error) {
	op, env, err := uc.beginOperation(ctx, cmd.newOperation(uc.now()))
	if err != nil {
		return nil, err
	}

	deployment, err := uc.deployments.GetByRef(ctx, DeploymentRef{TenantID: cmd.TenantID, AppID: cmd.AppID, EnvironmentID: cmd.EnvironmentID})
	createDeployment := false
	if err != nil {
		if !errors.Is(err, ErrDeploymentNotFound) {
			return nil, uc.fail(ctx, op, err)
		}
		deployment = NewDeployment(DeploymentRef{
			TenantID:      cmd.TenantID,
			AppID:         cmd.AppID,
			EnvironmentID: cmd.EnvironmentID,
		}, uc.now())
		createDeployment = true
	}
	if deployment.CandidateRevisionID != nil {
		return nil, uc.refuse(ctx, op, DeploymentOperationFailureCodeDeploymentInProgress, ErrRevisionInProgress)
	}

	source, err := uc.builder.ResolveSource(ctx, cmd.TenantID, cmd.AppID, cmd.SourceVersionID)
	if err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	op.describeVersion(source.Workflow)
	build, err := uc.builder.BuildSource(ctx, source)
	if err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	op.describeArtifact(build.Artifact)
	draft, err := uc.drafts.Build(ctx, DeploymentDraftInput{
		TenantID:     cmd.TenantID,
		AppID:        cmd.AppID,
		DeploymentID: deployment.ID,
		OperationID:  op.id,
		Build:        build,
		EnvVarGroups: cmd.EnvVarGroups,
		Credentials:  cmd.Credentials,
	})
	if err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	if err := uc.requireIntactServing(ctx, deployment); err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	cpuLimit, err := licenseCPULimit(ctx, uc.cpuLimiter)
	if err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	revision, err := uc.lifecycle.StageDeploy(ctx, StageDeployCmd{
		Environment:      env,
		Deployment:       deployment,
		CreateDeployment: createDeployment,
		Draft:            draft,
		Snapshot:         op.snapshot,
		LicenseCPULimit:  cpuLimit,
	})
	if err != nil {
		return nil, uc.handleStagingError(ctx, op, err)
	}
	uc.requestIsolatedConverge(ctx, env.Mode, cmd.EnvironmentID)
	return revision, nil
}

// handleStagingError finalizes the operation only when admission never happened. A
// resolved business failure is already terminal, and an unknown outcome must
// not be overwritten with a guess.
func (uc *DeploymentCommandUsecase) handleStagingError(ctx context.Context, op *processingOperation, stagingErr error) error {
	if _, ok := AsDeploymentFailure(stagingErr); ok {
		return stagingErr
	}
	if errors.Is(stagingErr, ErrStagingOutcomeUnknown) {
		uc.logger.ErrorContext(ctx, "deployment staging outcome unknown",
			"operation_id", op.id, "cause", stagingErr)
		return stagingErr
	}
	return uc.fail(ctx, op, stagingErr)
}

func (uc *DeploymentCommandUsecase) Undeploy(ctx context.Context, cmd UndeployCmd) (*DeploymentRevision, error) {
	op, env, err := uc.beginOperation(ctx, cmd.newOperation(uc.now()))
	if err != nil {
		return nil, err
	}
	deployment, err := uc.deployments.GetByRef(ctx, DeploymentRef{TenantID: cmd.TenantID, AppID: cmd.AppID, EnvironmentID: cmd.EnvironmentID})
	if err != nil {
		if errors.Is(err, ErrDeploymentNotFound) {
			return nil, uc.refuse(ctx, op, DeploymentOperationFailureCodeNothingToUndeploy, ErrAlreadyUndeployed)
		}
		return nil, uc.fail(ctx, op, err)
	}
	if deployment.CandidateRevisionID != nil {
		return nil, uc.refuse(ctx, op, DeploymentOperationFailureCodeDeploymentInProgress, ErrRevisionInProgress)
	}
	if deployment.ServingRevisionID == nil {
		return nil, uc.refuse(ctx, op, DeploymentOperationFailureCodeNothingToUndeploy, ErrAlreadyUndeployed)
	}
	serving, err := uc.revisions.Get(ctx, *deployment.ServingRevisionID)
	if err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	if serving.IsUndeploy() || !serving.Target.Kind.Valid() || serving.Target.SourceVersionID != cmd.ExpectedSourceVersionID {
		return nil, uc.refuse(ctx, op, DeploymentOperationFailureCodeDeploymentStateChanged, ErrDeploymentConflict)
	}
	uc.tryCaptureRetiredVersion(ctx, op, serving)
	if !serving.CanServe() {
		return nil, uc.fail(ctx, op, ErrDeploymentConflict)
	}
	cpuLimit, err := licenseCPULimit(ctx, uc.cpuLimiter)
	if err != nil {
		return nil, uc.fail(ctx, op, err)
	}
	revision := &DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deployment.ID,
		OperationID:  op.id,
		Status:       appdeploy.RevisionStatusReady,
		CreatedAt:    uc.now(),
	}
	staged, err := uc.lifecycle.StageUndeploy(ctx, StageUndeployCmd{
		Environment:     env,
		Deployment:      deployment,
		Revision:        revision,
		Snapshot:        op.snapshot,
		LicenseCPULimit: cpuLimit,
	})
	if err != nil {
		return nil, uc.handleStagingError(ctx, op, err)
	}
	uc.requestIsolatedConverge(ctx, env.Mode, cmd.EnvironmentID)
	return staged, nil
}

// processingOperation is a command's ledger row while it is still processing.
// Its snapshot is written only through describe*, and every exit either
// finalizes the row (refuse, fail) or hands the snapshot to StageDeploy or
// StageUndeploy.
type processingOperation struct {
	id       uuid.UUID
	snapshot DeploymentOperationSnapshot
}

// describeVersion captures version metadata for the operation, including failed builds.
func (op *processingOperation) describeVersion(wf *PublishedWorkflow) {
	op.snapshot.SourceVersion = new(wf.Version)
	op.snapshot.SourceVersionName = new(wf.MarkedName)
	op.snapshot.SourceVersionNumber = wf.VersionNumber
}

func (op *processingOperation) describeArtifact(artifact *appdeploy.Artifact) {
	op.snapshot.SourceDSLHash = new(artifact.DSLHash)
}

func (op *processingOperation) describeVersionFrom(operation *DeploymentOperation) {
	op.snapshot.describeVersionFrom(operation)
}

func (uc *DeploymentCommandUsecase) beginOperation(
	ctx context.Context,
	operation *DeploymentOperation,
) (*processingOperation, *Environment, error) {
	if err := uc.operations.CreateProcessing(ctx, operation); err != nil {
		return nil, nil, err
	}
	op := &processingOperation{id: operation.ID}
	env, err := uc.environments.Get(ctx, operation.EnvironmentID)
	if err != nil {
		if errors.Is(err, ErrEnvironmentNotFound) {
			return nil, nil, uc.refuse(ctx, op, DeploymentOperationFailureCodeTargetEnvironmentRemoved, err)
		}
		return nil, nil, uc.fail(ctx, op, err)
	}
	op.snapshot.EnvironmentName = new(env.Name)
	if env.Status != appdeploy.EnvironmentStatusReady {
		code := DeploymentOperationFailureCodeTargetEnvironmentUnavailable
		if env.Status == appdeploy.EnvironmentStatusDeleting {
			code = DeploymentOperationFailureCodeTargetEnvironmentRemoved
		}
		return nil, nil, uc.refuse(ctx, op, code, ErrEnvironmentNotReady)
	}
	return op, env, nil
}

func (cmd DeployWorkflowCmd) newOperation(requestedAt time.Time) *DeploymentOperation {
	return &DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        cmd.TenantID,
		TenantName:      cmd.TenantName,
		OperatorType:    cmd.OperatorType,
		OperatorID:      optionalUUID(cmd.OperatorID),
		OperatorName:    optionalString(cmd.OperatorName),
		AppID:           cmd.AppID,
		AppName:         cmd.AppName,
		EnvironmentID:   cmd.EnvironmentID,
		SourceVersionID: cmd.SourceVersionID,
		Type:            DeploymentOperationTypeDeploy,
		Status:          DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
}

func (cmd UndeployCmd) newOperation(requestedAt time.Time) *DeploymentOperation {
	return &DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        cmd.TenantID,
		TenantName:      cmd.TenantName,
		OperatorType:    cmd.OperatorType,
		OperatorID:      optionalUUID(cmd.OperatorID),
		OperatorName:    optionalString(cmd.OperatorName),
		AppID:           cmd.AppID,
		AppName:         cmd.AppName,
		EnvironmentID:   cmd.EnvironmentID,
		SourceVersionID: cmd.ExpectedSourceVersionID,
		Type:            DeploymentOperationTypeUndeploy,
		Status:          DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
}

func optionalUUID(value uuid.UUID) *uuid.UUID {
	if value == uuid.Nil {
		return nil
	}
	return &value
}

func optionalString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

// requireIntactServing asks only that what is serving is still a usable
// deployment, never that the incoming spec differs from it. Redeploying an
// unchanged spec is idempotent, and a credential whose value rotated behind an
// unchanged id only reaches the runtime that way.
func (uc *DeploymentCommandUsecase) requireIntactServing(ctx context.Context, deployment *Deployment) error {
	if deployment.ServingRevisionID == nil {
		return nil
	}
	serving, err := uc.revisions.Get(ctx, *deployment.ServingRevisionID)
	if err != nil {
		return err
	}
	if !serving.CanServe() {
		return ErrDeploymentConflict
	}
	return nil
}

func (uc *DeploymentCommandUsecase) requestIsolatedConverge(ctx context.Context, mode appdeploy.EnvironmentMode, environmentID uuid.UUID) {
	if mode != appdeploy.EnvironmentModeIsolated {
		return
	}
	uc.converge.RequestEnvironmentConverge(environmentID)
}

// Best effort: the periodic convergence sweep covers a lost request.
func requestIsolatedConvergeByID(
	ctx context.Context,
	environments EnvironmentRepo,
	converge EnvironmentConvergeRequester,
	environmentID uuid.UUID,
) {
	if environmentID == uuid.Nil {
		return
	}
	environment, err := environments.Get(ctx, environmentID)
	if err != nil || environment.Mode != appdeploy.EnvironmentModeIsolated {
		return
	}
	converge.RequestEnvironmentConverge(environmentID)
}

// tryCaptureRetiredVersion copies what the deploy recorded about the version
// this undeploy is retiring, so deploy and undeploy record the same version
// metadata. The record supplies version metadata when the source version is
// unavailable. Best effort: a read failure is logged, not returned.
func (uc *DeploymentCommandUsecase) tryCaptureRetiredVersion(
	ctx context.Context,
	op *processingOperation,
	serving *DeploymentRevision,
) {
	deployed, err := uc.operations.Get(ctx, serving.OperationID)
	if err != nil {
		uc.logger.WarnContext(ctx, "undeploy could not read the deploy it retires",
			"operation_id", serving.OperationID, "err", err)
		return
	}
	op.describeVersionFrom(deployed)
}

func (uc *DeploymentCommandUsecase) ForceUndeployFromDashboard(
	ctx context.Context,
	cmd ForceUndeployCmd,
) (uuid.UUID, error) {
	operationID, err := uc.lifecycle.ForceUndeploy(ctx, cmd)
	if err != nil {
		return uuid.Nil, err
	}
	requestIsolatedConvergeByID(ctx, uc.environments, uc.converge, cmd.EnvironmentID)
	return operationID, nil
}
