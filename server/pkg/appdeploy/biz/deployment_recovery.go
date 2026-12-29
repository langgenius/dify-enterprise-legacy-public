package biz

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

/*
DeploymentReaperWorker tick
          │
          ▼
   DeploymentRecovery.Run(now, staleAfter, limit)
          │
          ├── page = ListRecoveryTargets(cursor)   keyset (processing_at, id)
          │      │
          │      └── per target, isolated:
          │            Lifecycle.Recover ── Changed  ──> poke isolated reconcile
          │                              ├─ Inconsistent
          │                              └─ error    ──> log, cursor still advances
          │
          └── until a short page or the round limit
*/

// recoveryPageSize bounds one keyset page. The round limit, not the page, is
// what caps a tick: a page that recovers nothing is still left behind, so a
// permanently failing row cannot block the scan.
const recoveryPageSize = 100

// DeploymentRecoveryCursor is where a scan page stopped, the operation whose
// successors the next page starts from.
type DeploymentRecoveryCursor struct {
	ProcessingAt time.Time
	OperationID  uuid.UUID
}

type DeploymentRecoveryScan struct {
	ProcessingBefore time.Time
	After            *DeploymentRecoveryCursor
	Limit            int
}

// DeploymentRecoveryTarget is one unfinished operation and the deployment it
// belongs to. DeploymentID is nil when the operation was interrupted before
// its deployment row was created, which is the only shape recovery settles
// without a lifecycle snapshot.
type DeploymentRecoveryTarget struct {
	OperationID  uuid.UUID
	ProcessingAt time.Time
	DeploymentID *uuid.UUID
}

func (target DeploymentRecoveryTarget) cursor() *DeploymentRecoveryCursor {
	return &DeploymentRecoveryCursor{ProcessingAt: target.ProcessingAt, OperationID: target.OperationID}
}

type DeploymentRecoveryResult struct {
	Scanned      int
	Recovered    int
	TimedOut     int
	Inconsistent int
	Failed       int
}

func (r *DeploymentRecoveryResult) count(recovered RecoveryResult, err error) {
	switch {
	case err != nil:
		r.Failed++
	case recovered.Disposition == LifecycleDispositionChanged:
		r.Recovered++
		if recovered.Action == RecoveryActionFailTimedOut {
			r.TimedOut++
		}
	case recovered.Disposition == LifecycleDispositionInconsistent:
		r.Inconsistent++
	}
}

// DeploymentRecovery sweeps the deployments an interrupted request left
// unfinished. It owns paging and per-row isolation only; every decision and
// every write belongs to the lifecycle.
type DeploymentRecovery struct {
	deployments  DeploymentRepo
	operations   DeploymentOperationRepo
	environments EnvironmentRepo
	lifecycle    *DeploymentLifecycle
	converge     EnvironmentConvergeRequester
	logger       *slog.Logger
}

func NewDeploymentRecovery(
	deployments DeploymentRepo,
	operations DeploymentOperationRepo,
	environments EnvironmentRepo,
	lifecycle *DeploymentLifecycle,
	converge EnvironmentConvergeRequester,
	logger *slog.Logger,
) *DeploymentRecovery {
	return &DeploymentRecovery{
		deployments:  deployments,
		operations:   operations,
		environments: environments,
		lifecycle:    lifecycle,
		converge:     converge,
		logger:       logger,
	}
}

func (rc *DeploymentRecovery) Run(
	ctx context.Context,
	now time.Time,
	staleAfter time.Duration,
	limit int,
) (DeploymentRecoveryResult, error) {
	result := DeploymentRecoveryResult{}
	scan := DeploymentRecoveryScan{ProcessingBefore: now.Add(-staleAfter)}
	for result.Scanned < limit {
		scan.Limit = min(recoveryPageSize, limit-result.Scanned)
		page, err := rc.deployments.ListRecoveryTargets(ctx, scan)
		if err != nil {
			return result, err
		}
		for _, target := range page {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			result.Scanned++
			scan.After = target.cursor()
			recovered, err := rc.recoverTarget(ctx, target, now, staleAfter)
			if err != nil {
				rc.logger.WarnContext(ctx, "appdeploy recovery: target not recovered",
					"operation_id", target.OperationID,
					"deployment_id", target.DeploymentID,
					"error", err)
			}
			result.count(recovered, err)
			if err == nil && recovered.AssignmentsChanged {
				requestIsolatedConvergeByID(ctx, rc.environments, rc.converge, recovered.EnvironmentID)
			}
		}
		if len(page) < scan.Limit {
			return result, nil
		}
	}
	return result, nil
}

func (rc *DeploymentRecovery) recoverTarget(
	ctx context.Context,
	target DeploymentRecoveryTarget,
	now time.Time,
	staleAfter time.Duration,
) (RecoveryResult, error) {
	if target.DeploymentID == nil {
		return rc.repairOrphanedOperation(ctx, target, now)
	}
	return rc.lifecycle.Recover(ctx, *target.DeploymentID, now, staleAfter)
}

// repairOrphanedOperation finalizes an operation whose deployment row never
// came into existence: the crash landed between recording the operation and
// the staging transaction that creates the deployment, so there is no
// lifecycle state to classify and nothing else will ever finish it.
func (rc *DeploymentRecovery) repairOrphanedOperation(
	ctx context.Context,
	target DeploymentRecoveryTarget,
	now time.Time,
) (RecoveryResult, error) {
	failure := operationFailure(DeploymentOperationFailureCodeDeploymentInterrupted, "")
	err := rc.operations.FailProcessing(ctx, FinalizeDeploymentOperationCmd{
		ID:          target.OperationID,
		Failure:     &failure,
		FinalizedAt: now,
	})
	if err != nil {
		return RecoveryResult{}, err
	}
	return RecoveryResult{
		LifecycleResult: LifecycleResult{Disposition: LifecycleDispositionChanged},
		Action:          RecoveryActionRepairOperation,
	}, nil
}
