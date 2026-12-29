package biz

import (
	"context"
	"errors"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
)

// Transient failures retry the whole batch without blocking later receipts.
// Rejected or inconsistent receipts are consumed; replay cannot repair them.
func (uc *RunnerControlUsecase) applyReceipts(ctx context.Context, scope RunnerScope, receipts RunnerReceiptBatch) error {
	var transient []error
	for _, preparation := range receipts.Preparations {
		disposition, err := uc.applyPreparationReceipt(ctx, scope, preparation)
		logger := uc.logger.With(
			"environment_id", scope.EnvironmentID,
			"deployment_id", preparation.DeploymentID,
			"revision_id", preparation.RevisionID,
		)
		switch {
		case disposition == LifecycleDispositionRejected:
			logger.WarnContext(ctx, "app runner preparation receipt rejected", "error", err)
		case disposition == LifecycleDispositionRetryLater || err != nil:
			logger.WarnContext(ctx, "app runner preparation receipt hit a transient failure", "error", err)
			transient = append(transient, err)
		case disposition == LifecycleDispositionInconsistent:
			logger.ErrorContext(ctx, "app runner preparation receipt hit inconsistent deployment state; consumed")
		}
	}
	if len(transient) > 0 {
		return errors.Join(append([]error{ErrReceiptRetryLater}, transient...)...)
	}
	return nil
}

// applyPreparationReceipt reads the deployment the receipt names once, through
// the runner's own environment. A receipt naming a deployment of another
// environment and a receipt naming a deleted one are the same answer on
// purpose: the runner learns that the receipt is stale, never that the
// deployment exists somewhere it cannot reach.
func (uc *RunnerControlUsecase) applyPreparationReceipt(
	ctx context.Context,
	scope RunnerScope,
	receipt PreparationReceipt,
) (LifecycleDisposition, error) {
	if scope.Isolated() && receipt.DeploymentID != scope.DeploymentID {
		return LifecycleDispositionRejected, controltoken.ErrInvalidControlTokenScope
	}
	snap, err := uc.deployments.LoadLifecycleSnapshotInEnvironment(ctx, scope.EnvironmentID, receipt.DeploymentID)
	if errors.Is(err, ErrDeploymentNotFound) {
		return LifecycleDispositionIgnoredStale, nil
	}
	if err != nil {
		return LifecycleDispositionRetryLater, err
	}
	applied, err := uc.lifecycle.ApplyPreparationReport(ctx, snap, receipt)
	if errors.Is(err, ErrDeploymentNotFound) || errors.Is(err, ErrRevisionNotFound) {
		return LifecycleDispositionIgnoredStale, nil
	}
	if applied.AssignmentsChanged {
		requestIsolatedConvergeByID(ctx, uc.environments, uc.converge, applied.EnvironmentID)
	}
	return applied.Disposition, err
}
