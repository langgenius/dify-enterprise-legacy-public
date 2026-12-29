package biz

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type RunnerProvisionFailure struct {
	EnvironmentID uuid.UUID
	DeploymentID  uuid.UUID
	Kind          IsolatedProvisionFailureKind
	Message       string
}

// RunnerProvisionFailureRecorder records a provisioning refusal against the
// deployment that owns the runner.
type RunnerProvisionFailureRecorder interface {
	RecordRunnerProvisionFailure(ctx context.Context, failure RunnerProvisionFailure) error
}

type DeploymentProvisionFailureRecorder struct {
	deployments DeploymentRepo
	lifecycle   *DeploymentLifecycle
	logger      *slog.Logger
}

func NewDeploymentProvisionFailureRecorder(
	deployments DeploymentRepo,
	lifecycle *DeploymentLifecycle,
	logger *slog.Logger,
) *DeploymentProvisionFailureRecorder {
	return &DeploymentProvisionFailureRecorder{
		deployments: deployments,
		lifecycle:   lifecycle,
		logger:      logger,
	}
}

func (r *DeploymentProvisionFailureRecorder) RecordRunnerProvisionFailure(
	ctx context.Context,
	failure RunnerProvisionFailure,
) error {
	if failure.EnvironmentID == uuid.Nil || failure.Kind == "" {
		return ErrInvalidArgument
	}
	if failure.DeploymentID == uuid.Nil {
		return nil
	}
	snap, err := r.deployments.LoadLifecycleSnapshot(ctx, failure.DeploymentID)
	if err != nil {
		return err
	}
	candidate := snap.candidateRevision()
	if candidate == nil || candidate.IsUndeploy() || candidate.Status != appdeploy.RevisionStatusPreparing {
		r.logger.WarnContext(ctx, "runner provision failure has no preparing candidate to fail",
			"environment_id", failure.EnvironmentID,
			"deployment_id", failure.DeploymentID,
			"kind", failure.Kind)
		return nil
	}
	failureCode, err := deploymentOperationFailureCodeForIsolatedProvision(failure.Kind)
	if err != nil {
		return err
	}
	result, err := r.lifecycle.FailCandidate(ctx, CandidateFailure{
		DeploymentID:         failure.DeploymentID,
		RevisionID:           candidate.ID,
		AssignmentGeneration: snap.Control.Generation,
		Failure:              operationFailure(failureCode, failure.Message),
	})
	if err != nil {
		return err
	}
	if result.Disposition != LifecycleDispositionChanged {
		return fmt.Errorf("record runner provision failure for deployment %s: %w", failure.DeploymentID, ErrDeploymentConflict)
	}
	return nil
}

func deploymentOperationFailureCodeForIsolatedProvision(
	kind IsolatedProvisionFailureKind,
) (DeploymentOperationFailureCode, error) {
	switch kind {
	case IsolatedProvisionFailureTargetInvalid:
		return DeploymentOperationFailureCodeTargetEnvironmentInvalid, nil
	case IsolatedProvisionFailureTargetAccessDenied:
		return DeploymentOperationFailureCodeTargetEnvironmentAccessDenied, nil
	case IsolatedProvisionFailureTargetUnavailable:
		return DeploymentOperationFailureCodeTargetEnvironmentUnavailable, nil
	case IsolatedProvisionFailureRuntimeUnavailable:
		return DeploymentOperationFailureCodeRuntimeUnavailable, nil
	case IsolatedProvisionFailureInternal:
		return DeploymentOperationFailureCodeInternalError, nil
	default:
		return "", ErrInvalidArgument
	}
}
