package biz

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

type ForceUndeployCmd struct {
	EnvironmentID uuid.UUID
	DeploymentID  uuid.UUID
	OperatorID    uuid.UUID
	OperatorName  string
}

type forceUndeployStage struct {
	operationID uuid.UUID
	ref         DeploymentRef
	cutover     bool
}

type forceUndeployTransaction struct {
	revisions   DeploymentRevisionTxRepo
	deployments DeploymentTxRepo
	operations  DeploymentOperationTxRepo
	now         time.Time
}

func (lc *DeploymentLifecycle) ForceUndeploy(ctx context.Context, cmd ForceUndeployCmd) (uuid.UUID, error) {
	staged, err := lc.stageForceUndeploy(ctx, cmd)
	if err != nil {
		return uuid.Nil, err
	}
	lc.routes.InvalidateDeployment(ctx, staged.ref)
	if staged.cutover {
		lc.tryAdvanceCutoverInline(ctx, cmd.DeploymentID, "operation_id", staged.operationID)
	}
	return staged.operationID, nil
}

func (lc *DeploymentLifecycle) stageForceUndeploy(
	ctx context.Context,
	cmd ForceUndeployCmd,
) (forceUndeployStage, error) {
	var staged forceUndeployStage
	err := data.WithTx3(ctx, lc.revisions, lc.deployments, lc.operations,
		func(
			ctx context.Context,
			revisions DeploymentRevisionTxRepo,
			deployments DeploymentTxRepo,
			operations DeploymentOperationTxRepo,
		) error {
			transaction := forceUndeployTransaction{
				revisions:   revisions,
				deployments: deployments,
				operations:  operations,
				now:         lc.now(),
			}
			var err error
			staged, err = transaction.execute(ctx, cmd)
			return err
		})
	return staged, err
}

func (tx forceUndeployTransaction) execute(
	ctx context.Context,
	cmd ForceUndeployCmd,
) (forceUndeployStage, error) {
	deployment, err := tx.deployments.GetForUpdateInEnvironment(ctx, cmd.EnvironmentID, cmd.DeploymentID)
	if err != nil {
		return forceUndeployStage{}, err
	}
	candidate, candidateOperation, err := tx.loadCandidate(ctx, deployment)
	if err != nil {
		return forceUndeployStage{}, err
	}
	if deployment.ServingRevisionID != nil && candidate.IsUndeploy() {
		return forceUndeployStage{
			operationID: candidateOperation.ID,
			ref:         deployment.Ref(),
			cutover:     true,
		}, nil
	}
	source, err := tx.loadSource(ctx, deployment, candidateOperation)
	if err != nil {
		return forceUndeployStage{}, err
	}
	if err := validateForceUndeploySource(deployment, source); err != nil {
		return forceUndeployStage{}, err
	}
	operation := newForceUndeployOperation(deployment, source, cmd.OperatorID, cmd.OperatorName, tx.now)
	if err := tx.operations.CreateProcessing(ctx, operation); err != nil {
		return forceUndeployStage{}, err
	}
	if deployment.ServingRevisionID == nil {
		err = tx.completeWithoutServing(ctx, deployment, candidate, candidateOperation, source, operation)
		return forceUndeployStage{operationID: operation.ID, ref: deployment.Ref()}, err
	}
	err = tx.stageCandidate(ctx, deployment, candidate, candidateOperation, source, operation)
	return forceUndeployStage{operationID: operation.ID, ref: deployment.Ref(), cutover: true}, err
}

func (tx forceUndeployTransaction) loadCandidate(
	ctx context.Context,
	deployment *Deployment,
) (*DeploymentRevision, *DeploymentOperation, error) {
	if deployment.CandidateRevisionID == nil {
		return nil, nil, nil
	}
	candidate, err := tx.revisions.GetForUpdate(ctx, *deployment.CandidateRevisionID)
	if err != nil {
		return nil, nil, err
	}
	if candidate.DeploymentID != deployment.ID {
		return nil, nil, fmt.Errorf("force undeploy candidate belongs to another deployment: %w", ErrDeploymentConflict)
	}
	operation, err := tx.operations.GetForUpdate(ctx, candidate.OperationID)
	if err != nil {
		return nil, nil, err
	}
	if err := validateForceUndeploySource(deployment, operation); err != nil {
		return nil, nil, err
	}
	expectedType := DeploymentOperationTypeDeploy
	validStatus := candidate.Status == appdeploy.RevisionStatusPreparing ||
		candidate.Status == appdeploy.RevisionStatusReady
	if candidate.IsUndeploy() {
		expectedType = DeploymentOperationTypeUndeploy
		validStatus = candidate.Status == appdeploy.RevisionStatusReady
	}
	if operation.Type != expectedType ||
		operation.Status != DeploymentOperationStatusDeploying ||
		!validStatus {
		return nil, nil, fmt.Errorf("force undeploy candidate is invalid: %w", ErrDeploymentOperationConflict)
	}
	return candidate, operation, nil
}

func (tx forceUndeployTransaction) loadSource(
	ctx context.Context,
	deployment *Deployment,
	candidateOperation *DeploymentOperation,
) (*DeploymentOperation, error) {
	if deployment.ServingRevisionID == nil {
		if candidateOperation != nil {
			return candidateOperation, nil
		}
		return tx.operations.LatestForUpdate(ctx, deployment.Ref())
	}
	serving, err := tx.revisions.GetForUpdate(ctx, *deployment.ServingRevisionID)
	if err != nil {
		return nil, err
	}
	if serving.DeploymentID != deployment.ID || !serving.CanServe() {
		return nil, fmt.Errorf("force undeploy serving revision is invalid: %w", ErrDeploymentConflict)
	}
	operation, err := tx.operations.GetForUpdate(ctx, serving.OperationID)
	if err != nil {
		return nil, err
	}
	if operation.Type != DeploymentOperationTypeDeploy || operation.Status != DeploymentOperationStatusSucceeded {
		return nil, fmt.Errorf("force undeploy serving operation is invalid: %w", ErrDeploymentOperationConflict)
	}
	return operation, nil
}

func (tx forceUndeployTransaction) stageCandidate(
	ctx context.Context,
	deployment *Deployment,
	candidate *DeploymentRevision,
	candidateOperation, source, operation *DeploymentOperation,
) error {
	revision := &DeploymentRevision{
		ID:           uuid.New(),
		DeploymentID: deployment.ID,
		OperationID:  operation.ID,
		Status:       appdeploy.RevisionStatusReady,
		CreatedAt:    tx.now,
	}
	transition, err := deployment.ControlState().ForceUndeploy(revision.ID)
	if err != nil {
		return err
	}
	if err := tx.revisions.Create(ctx, revision, nil, nil); err != nil {
		return err
	}
	sub := interruptedCandidateWrites(candidate, candidateOperation, tx.now)
	applied, err := tx.deployments.ApplyTransition(ctx, deployment.ID, transition, sub)
	if err != nil {
		return err
	}
	if !applied {
		return ErrDeploymentConflict
	}
	return tx.operations.MarkDeploying(ctx, MarkDeploymentOperationDeployingCmd{
		ID: operation.ID, Snapshot: deploymentOperationSnapshot(source), StartedAt: tx.now,
	})
}

func (tx forceUndeployTransaction) completeWithoutServing(
	ctx context.Context,
	deployment *Deployment,
	candidate *DeploymentRevision,
	candidateOperation, source, operation *DeploymentOperation,
) error {
	if candidate != nil {
		transition, err := clearForceUndeployCandidate(deployment.ControlState())
		if err != nil {
			return err
		}
		sub := interruptedCandidateWrites(candidate, candidateOperation, tx.now)
		applied, err := tx.deployments.ApplyTransition(ctx, deployment.ID, transition, sub)
		if err != nil {
			return err
		}
		if !applied {
			return ErrDeploymentConflict
		}
	} else if err := failActiveForceUndeploySource(ctx, tx.operations, source, tx.now); err != nil {
		return err
	}
	snapshot := deploymentOperationSnapshot(source)
	if err := tx.operations.MarkDeploying(ctx, MarkDeploymentOperationDeployingCmd{
		ID: operation.ID, Snapshot: snapshot, StartedAt: tx.now,
	}); err != nil {
		return err
	}
	return tx.operations.Succeed(ctx, FinalizeDeploymentOperationCmd{
		ID: operation.ID, FinalizedAt: tx.now,
	})
}

func validateForceUndeploySource(deployment *Deployment, operation *DeploymentOperation) error {
	if operation == nil ||
		operation.TenantID != deployment.TenantID ||
		operation.AppID != deployment.AppID ||
		operation.EnvironmentID != deployment.EnvironmentID ||
		operation.SourceVersionID == uuid.Nil ||
		operation.TenantName == "" ||
		operation.AppName == "" {
		return fmt.Errorf("force undeploy source operation does not match deployment: %w", ErrDeploymentOperationConflict)
	}
	return nil
}

func newForceUndeployOperation(
	deployment *Deployment,
	source *DeploymentOperation,
	operatorID uuid.UUID,
	operatorName string,
	requestedAt time.Time,
) *DeploymentOperation {
	return &DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        deployment.TenantID,
		TenantName:      source.TenantName,
		OperatorType:    DeploymentOperatorTypeDashboardAccount,
		OperatorID:      optionalUUID(operatorID),
		OperatorName:    optionalString(operatorName),
		AppID:           deployment.AppID,
		AppName:         source.AppName,
		EnvironmentID:   deployment.EnvironmentID,
		SourceVersionID: source.SourceVersionID,
		Type:            DeploymentOperationTypeUndeploy,
		Status:          DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
}

func clearForceUndeployCandidate(state DeploymentControlState) (DeploymentTransition, error) {
	if state.Admission == AdmissionStateClosed {
		return state.AbortClosedCandidate()
	}
	return state.ClearCandidate()
}

func interruptedCandidateWrites(
	candidate *DeploymentRevision,
	operation *DeploymentOperation,
	finalizedAt time.Time,
) SubTransitions {
	if candidate == nil {
		return SubTransitions{}
	}
	failure := operationFailure(DeploymentOperationFailureCodeDeploymentInterrupted, "")
	return SubTransitions{
		FailRevision: &FailRevisionCmd{RevisionID: candidate.ID, FinalizedAt: finalizedAt},
		FinalizeOperation: &OperationFinalization{
			OperationID: operation.ID,
			Failure:     &failure,
			FinalizedAt: finalizedAt,
		},
	}
}

func failActiveForceUndeploySource(
	ctx context.Context,
	operations DeploymentOperationTxRepo,
	source *DeploymentOperation,
	finalizedAt time.Time,
) error {
	failure := operationFailure(DeploymentOperationFailureCodeDeploymentInterrupted, "")
	cmd := FinalizeDeploymentOperationCmd{
		ID:          source.ID,
		Snapshot:    deploymentOperationSnapshot(source),
		Failure:     &failure,
		FinalizedAt: finalizedAt,
	}
	switch source.Status {
	case DeploymentOperationStatusProcessing:
		return operations.FailProcessing(ctx, cmd)
	case DeploymentOperationStatusDeploying:
		return operations.Fail(ctx, cmd)
	case DeploymentOperationStatusSucceeded, DeploymentOperationStatusFailed:
		return nil
	default:
		return fmt.Errorf("force undeploy source operation has invalid status: %w", ErrDeploymentOperationConflict)
	}
}
