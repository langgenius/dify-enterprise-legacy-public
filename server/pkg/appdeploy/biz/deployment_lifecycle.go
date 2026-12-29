package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/data"
)

// LifecycleResult describes receipt, cutover, and recovery outcomes. With a
// non-nil error Disposition is still meaningful and is Rejected (consume, do
// not resend) or RetryLater (transient, resend): runner receipts branch on it
// before the error.
type LifecycleResult struct {
	Disposition        LifecycleDisposition
	EnvironmentID      uuid.UUID
	AssignmentsChanged bool
}

func retryLater(snap LifecycleSnapshot) LifecycleResult {
	return LifecycleResult{Disposition: LifecycleDispositionRetryLater, EnvironmentID: snap.Ref.EnvironmentID}
}

type RecoveryResult struct {
	LifecycleResult
	// Action is what the classifier decided, so a scan can account for the
	// candidates it failed on timeout apart from the cutovers it resumed.
	Action RecoveryAction
}

// DeploymentDraft is the fully built payload a staging transaction persists.
type DeploymentDraft struct {
	Artifact       *appdeploy.Artifact
	Revision       DeploymentRevision
	EnvValues      []*RevisionEnvValue
	CredentialRefs []*RevisionCredential
}

type StageDeployCmd struct {
	Environment      *Environment
	Deployment       *Deployment
	CreateDeployment bool
	Draft            DeploymentDraft
	Snapshot         DeploymentOperationSnapshot
	LicenseCPULimit  appdeploy.MilliCPU
}

type StageUndeployCmd struct {
	Environment     *Environment
	Deployment      *Deployment
	Revision        *DeploymentRevision
	Snapshot        DeploymentOperationSnapshot
	LicenseCPULimit appdeploy.MilliCPU
}

type PreparationReceipt struct {
	DeploymentID         uuid.UUID
	RevisionID           uuid.UUID
	AssignmentGeneration int64
	Failure              *appdeploy.PreparationFailureKind
	FailureMessage       string
}

// CandidateFailure is a failure verdict for the candidate revision, fenced on
// the deployment generation the reporter observed.
type CandidateFailure struct {
	DeploymentID         uuid.UUID
	RevisionID           uuid.UUID
	AssignmentGeneration int64
	Failure              DeploymentOperationFailure
}

type DeploymentLifecycleParams struct {
	Deployments DeploymentRepo
	Revisions   DeploymentRevisionRepo
	Operations  DeploymentOperationRepo
	Artifacts   ArtifactRepo
	Runners     RunnerRepo
	Routes      *APITokenRouteUsecase
	Logger      *slog.Logger
}

// DeploymentLifecycle is the only writer of deployment control state. It owns
// transaction order and the strict pre-commit route fence; callers own
// convergence requests.
//
//	StageDeploy / StageUndeploy   tx A  admit the candidate (undeploy then cuts over inline)
//	ApplyPreparationReport        tx B  candidate PREPARING -> READY, then cut over
//	AdvanceCutover                tx C  close admission; strict fence; tx D swap roles
//	FailCandidate                 one tx: clear or abort the candidate, revision and operation FAILED
//	Recover                       resume whichever step the snapshot says is missing
//
// A CAS miss is never retried here: the entry rereads, reclassifies and answers
// from the current state; the runner reconcile and the recovery scan are the retry.
type DeploymentLifecycle struct {
	deployments DeploymentRepo
	revisions   DeploymentRevisionRepo
	operations  DeploymentOperationRepo
	artifacts   ArtifactRepo
	runners     RunnerRepo
	routes      *APITokenRouteUsecase
	logger      *slog.Logger
	now         func() time.Time
}

func NewDeploymentLifecycle(params DeploymentLifecycleParams) *DeploymentLifecycle {
	return &DeploymentLifecycle{
		deployments: params.Deployments,
		revisions:   params.Revisions,
		operations:  params.Operations,
		artifacts:   params.Artifacts,
		runners:     params.Runners,
		routes:      params.Routes,
		logger:      params.Logger,
		now:         timeNow,
	}
}

// StageDeploy admits a deploy revision. A nil error means the revision was
// accepted, not that it is ready to serve.
func (lc *DeploymentLifecycle) StageDeploy(ctx context.Context, cmd StageDeployCmd) (*DeploymentRevision, error) {
	revision := cmd.Draft.Revision
	if cmd.Draft.Revision.Target != nil {
		target := *cmd.Draft.Revision.Target
		revision.Target = &target
	}
	transition, err := cmd.Deployment.ControlState().AdmitCandidate(revision.ID)
	if err != nil {
		return nil, err
	}
	err = data.WithTx5(ctx, lc.artifacts, lc.revisions, lc.deployments, lc.runners, lc.operations,
		func(
			ctx context.Context,
			txArtifacts ArtifactTxRepo,
			txRevisions DeploymentRevisionTxRepo,
			txDeployments DeploymentTxRepo,
			txRunners RunnerTxRepo,
			txOperations DeploymentOperationTxRepo,
		) error {
			if cmd.CreateDeployment {
				if err := txDeployments.Create(ctx, cmd.Deployment); err != nil {
					return err
				}
			}
			artifactID, err := txArtifacts.Create(ctx, cmd.Deployment.TenantID, cmd.Deployment.AppID, cmd.Draft.Artifact)
			if err != nil {
				return err
			}
			revision.Target.ArtifactID = artifactID
			if err := txRevisions.Create(ctx, &revision, cmd.Draft.EnvValues, cmd.Draft.CredentialRefs); err != nil {
				return err
			}
			if cmd.Environment.Mode == appdeploy.EnvironmentModeIsolated {
				if _, err := txRunners.GetOrCreate(ctx, CreateRunnerCmd{
					OwnerType:     RunnerOwnerTypeDeployment,
					OwnerID:       cmd.Deployment.ID,
					EnvironmentID: cmd.Deployment.EnvironmentID,
				}); err != nil {
					return err
				}
			}
			if err := txDeployments.AdmitCandidate(ctx, AdmitCandidateCmd{
				DeploymentID:               cmd.Deployment.ID,
				ExpectedEnvironmentVersion: cmd.Environment.Version,
				Transition:                 transition,
			}, cmd.LicenseCPULimit); err != nil {
				return err
			}
			return txOperations.MarkDeploying(ctx, MarkDeploymentOperationDeployingCmd{
				ID:        revision.OperationID,
				Snapshot:  cmd.Snapshot,
				StartedAt: revision.CreatedAt,
			})
		})
	if err != nil {
		return lc.resolveStagingOutcome(ctx, cmd.Deployment.Ref(), &revision, err)
	}
	lc.routes.InvalidateDeployment(ctx, cmd.Deployment.Ref())
	return &revision, nil
}

// StageUndeploy admits an undeploy revision and attempts cutover inline. The
// accepted revision remains READY when recovery must finish the cutover.
func (lc *DeploymentLifecycle) StageUndeploy(ctx context.Context, cmd StageUndeployCmd) (*DeploymentRevision, error) {
	transition, err := cmd.Deployment.ControlState().AdmitCandidate(cmd.Revision.ID)
	if err != nil {
		return nil, err
	}
	err = data.WithTx3(ctx, lc.revisions, lc.deployments, lc.operations,
		func(
			ctx context.Context,
			txRevisions DeploymentRevisionTxRepo,
			txDeployments DeploymentTxRepo,
			txOperations DeploymentOperationTxRepo,
		) error {
			if err := txRevisions.Create(ctx, cmd.Revision, nil, nil); err != nil {
				return err
			}
			if err := txDeployments.AdmitCandidate(ctx, AdmitCandidateCmd{
				DeploymentID:               cmd.Deployment.ID,
				ExpectedEnvironmentVersion: cmd.Environment.Version,
				Transition:                 transition,
			}, cmd.LicenseCPULimit); err != nil {
				return err
			}
			return txOperations.MarkDeploying(ctx, MarkDeploymentOperationDeployingCmd{
				ID:        cmd.Revision.OperationID,
				Snapshot:  cmd.Snapshot,
				StartedAt: cmd.Revision.CreatedAt,
			})
		})
	var staged *DeploymentRevision
	if err != nil {
		staged, err = lc.resolveStagingOutcome(ctx, cmd.Deployment.Ref(), cmd.Revision, err)
		if err != nil {
			return nil, err
		}
	} else {
		lc.routes.InvalidateDeployment(ctx, cmd.Deployment.Ref())
		staged = cmd.Revision
	}
	if lc.tryAdvanceCutoverInline(ctx, cmd.Deployment.ID, "revision_id", staged.ID) {
		if applied, err := lc.revisions.Get(ctx, staged.ID); err != nil {
			lc.logger.WarnContext(ctx, "inline undeploy cutover committed but the revision could not be re-read",
				"revision_id", staged.ID, "error", err)
		} else {
			staged.Status = applied.Status
			staged.FinalizedAt = applied.FinalizedAt
		}
	}
	return staged, nil
}

// The operation is already accepted; a stalled inline cutover is left to
// recovery (R3/R4), never surfaced to the caller.
func (lc *DeploymentLifecycle) tryAdvanceCutoverInline(ctx context.Context, deploymentID uuid.UUID, attrs ...any) bool {
	cut, err := lc.AdvanceCutover(ctx, deploymentID)
	if err == nil && (cut.Disposition == LifecycleDispositionChanged || cut.Disposition == LifecycleDispositionAlreadyDone) {
		return true
	}
	lc.logger.WarnContext(ctx, "inline cutover did not complete; recovery will resume",
		append(attrs, "deployment_id", deploymentID, "disposition", cut.Disposition.String(), "error", err)...)
	return false
}

// resolveStagingOutcome settles an ambiguous staging transaction from the operation
// row alone, never from what the error looked like. Acceptance found here
// obliges the same post-accept effects as an unambiguous acceptance.
func (lc *DeploymentLifecycle) resolveStagingOutcome(
	ctx context.Context,
	ref DeploymentRef,
	revision *DeploymentRevision,
	stagingErr error,
) (*DeploymentRevision, error) {
	lookupCtx, cancel := detachedWriteContext(ctx, deploymentOperationTerminalTimeout)
	defer cancel()
	operation, err := lc.operations.Get(lookupCtx, revision.OperationID)
	if err != nil {
		return nil, fmt.Errorf("read deployment operation %s after staging error: %w: %w", revision.OperationID, ErrStagingOutcomeUnknown, errors.Join(stagingErr, err))
	}
	switch operation.Status {
	case DeploymentOperationStatusDeploying, DeploymentOperationStatusSucceeded:
		lc.logger.WarnContext(lookupCtx, "deployment staging returned an error after the operation was accepted",
			"operation_id", operation.ID,
			"revision_id", revision.ID,
			"cause", stagingErr)
		lc.routes.InvalidateDeployment(lookupCtx, ref)
		return revision, nil
	case DeploymentOperationStatusFailed:
		code := DeploymentOperationFailureCodeInternalError
		if operation.FailureCode != nil {
			code = *operation.FailureCode
		}
		return nil, newDeploymentFailure(code, stagingErr)
	default:
		return nil, stagingErr
	}
}

func (lc *DeploymentLifecycle) ApplyPreparationReport(
	ctx context.Context,
	snap LifecycleSnapshot,
	report PreparationReceipt,
) (LifecycleResult, error) {
	if report.Failure != nil {
		if _, err := deploymentOperationFailureCodeForPreparation(*report.Failure); err != nil {
			return LifecycleResult{Disposition: LifecycleDispositionRejected, EnvironmentID: snap.Ref.EnvironmentID}, err
		}
	}
	decision := ClassifyPreparationReport(snap, report)
	switch decision.Action {
	case PreparationActionMarkReady:
		return lc.markReadyAndCutOver(ctx, snap, report)
	case PreparationActionAdvanceCutover:
		cut, err := lc.AdvanceCutover(ctx, report.DeploymentID)
		return cut, err
	case PreparationActionFailCandidate:
		failure, err := preparationFailure(report)
		if err != nil {
			return LifecycleResult{Disposition: LifecycleDispositionRejected, EnvironmentID: snap.Ref.EnvironmentID}, err
		}
		return lc.failCandidate(ctx, snap, failure)
	default:
		return lc.verdict(ctx, "preparation report", snap, decision.Disposition), nil
	}
}

func (lc *DeploymentLifecycle) markReadyAndCutOver(
	ctx context.Context,
	snap LifecycleSnapshot,
	report PreparationReceipt,
) (LifecycleResult, error) {
	applied, err := lc.revisions.MarkReady(ctx, MarkRevisionReadyCmd{
		RevisionID:           report.RevisionID,
		DeploymentID:         report.DeploymentID,
		AssignmentGeneration: report.AssignmentGeneration,
	})
	if err != nil {
		return retryLater(snap), err
	}
	if !applied {
		reread, err := lc.deployments.LoadLifecycleSnapshot(ctx, report.DeploymentID)
		if err != nil {
			return retryLater(snap), err
		}
		decision := ClassifyPreparationReport(reread, report)
		if decision.Action != PreparationActionAdvanceCutover {
			if decision.Action != PreparationActionNone {
				return retryLater(reread), nil
			}
			return lc.verdict(ctx, "preparation report", reread, decision.Disposition), nil
		}
	}
	cut, err := lc.AdvanceCutover(ctx, report.DeploymentID)
	if err != nil {
		return cut, err
	}
	if applied {
		// tx B landed, so the report is consumed whatever the cutover answered;
		// a stalled cutover is recovery's to finish (R3/R4), not the runner's to resend.
		cut.Disposition = LifecycleDispositionChanged
	}
	return cut, nil
}

func (lc *DeploymentLifecycle) FailCandidate(ctx context.Context, cause CandidateFailure) (LifecycleResult, error) {
	snap, err := lc.deployments.LoadLifecycleSnapshot(ctx, cause.DeploymentID)
	if err != nil {
		return retryLater(snap), err
	}
	if snap.Control.Generation != cause.AssignmentGeneration {
		return LifecycleResult{Disposition: LifecycleDispositionIgnoredStale, EnvironmentID: snap.Ref.EnvironmentID}, nil
	}
	if snap.Control.Phase() == ControlPhaseInvalid {
		return lc.verdict(ctx, "fail candidate", snap, LifecycleDispositionInconsistent), nil
	}
	candidate := snap.candidateRevision()
	if candidate == nil || candidate.ID != cause.RevisionID {
		return LifecycleResult{Disposition: LifecycleDispositionIgnoredStale, EnvironmentID: snap.Ref.EnvironmentID}, nil
	}
	return lc.failCandidate(ctx, snap, cause.Failure)
}

// failCandidate applies I11 in one transaction: the candidate role is cleared
// or aborted, the revision becomes FAILED, the operation becomes FAILED and
// the assignment revision increments.
func (lc *DeploymentLifecycle) failCandidate(
	ctx context.Context,
	snap LifecycleSnapshot,
	failure DeploymentOperationFailure,
) (LifecycleResult, error) {
	candidate := snap.candidateRevision()
	operation := snap.activeOperation()
	if candidate == nil ||
		operation == nil ||
		candidate.Status == appdeploy.RevisionStatusApplied ||
		candidate.Status == appdeploy.RevisionStatusFailed {
		return lc.verdict(ctx, "fail candidate", snap, LifecycleDispositionInconsistent), nil
	}
	var transition DeploymentTransition
	var err error
	switch snap.Control.Admission {
	case AdmissionStateOpen:
		transition, err = snap.Control.ClearCandidate()
	default:
		transition, err = snap.Control.AbortClosedCandidate()
	}
	if err != nil {
		return retryLater(snap), err
	}
	finalizedAt := lc.now()
	applied, err := lc.applyTransition(ctx, candidate.DeploymentID, transition, SubTransitions{
		FailRevision: &FailRevisionCmd{RevisionID: candidate.ID, FinalizedAt: finalizedAt},
		FinalizeOperation: &OperationFinalization{
			OperationID: operation.ID,
			Failure:     &failure,
			FinalizedAt: finalizedAt,
		},
	})
	if err != nil {
		return retryLater(snap), err
	}
	if !applied {
		reread, err := lc.revisions.Get(ctx, candidate.ID)
		if err != nil {
			return retryLater(snap), err
		}
		if reread.Status == appdeploy.RevisionStatusFailed {
			return LifecycleResult{Disposition: LifecycleDispositionAlreadyDone, EnvironmentID: snap.Ref.EnvironmentID}, nil
		}
		return retryLater(snap), nil
	}
	lc.routes.InvalidateDeployment(ctx, snap.Ref)
	return LifecycleResult{
		Disposition:        LifecycleDispositionChanged,
		EnvironmentID:      snap.Ref.EnvironmentID,
		AssignmentsChanged: true,
	}, nil
}

// AdvanceCutover resumes the close, fence, apply sequence from the step
// ClassifyCutover reports as missing. READY reports, inline undeploy and
// recovery all share it.
func (lc *DeploymentLifecycle) AdvanceCutover(ctx context.Context, deploymentID uuid.UUID) (LifecycleResult, error) {
	snap, err := lc.deployments.LoadLifecycleSnapshot(ctx, deploymentID)
	if err != nil {
		return retryLater(snap), err
	}
	decision := ClassifyCutover(snap)
	if decision.Action == CutoverActionCloseAdmission {
		closed, closeErr := lc.closeAdmission(ctx, deploymentID, snap)
		if closeErr != nil {
			return retryLater(snap), closeErr
		}
		snap = closed
		decision = ClassifyCutover(snap)
	}
	switch decision.Action {
	case CutoverActionFenceAndApply:
		return lc.fenceAndApply(ctx, deploymentID, snap)
	case CutoverActionCloseAdmission:
		return retryLater(snap), nil
	default:
		return lc.verdict(ctx, "cutover", snap, decision.Disposition), nil
	}
}

// closeAdmission commits tx C and returns the snapshot the cutover continues
// from: the one this call closed, or a fresh read when a concurrent actor won
// the CAS.
func (lc *DeploymentLifecycle) closeAdmission(
	ctx context.Context,
	deploymentID uuid.UUID,
	snap LifecycleSnapshot,
) (LifecycleSnapshot, error) {
	transition, err := snap.Control.CloseAdmission()
	if err != nil {
		return LifecycleSnapshot{}, err
	}
	closed, err := lc.applyTransition(ctx, deploymentID, transition, SubTransitions{})
	if err != nil {
		return LifecycleSnapshot{}, err
	}
	if closed {
		_, to, err := transition.States()
		if err != nil {
			return LifecycleSnapshot{}, err
		}
		snap.Control = to
		return snap, nil
	}
	reread, err := lc.deployments.LoadLifecycleSnapshot(ctx, deploymentID)
	if err != nil {
		return LifecycleSnapshot{}, err
	}
	return reread, nil
}

// fenceAndApply runs the strict pre-commit fence and then tx D. The order is
// I13: the fence commits before the role swap, so the only decision flips the
// apply can produce are deny to allow and deny to deny. The bottom row is what
// a request arriving in that stretch resolves to.
//
//	            tx C              fence               tx D
//	      close admission  drop cached routes    swap the roles
//	              │                 │                   │
//	──────────────┼─────────────────┼───────────────────┼───────────▶
//	              │                 │                   │
//	          old revision              deny            new revision
//
// The deny window keeps the two allow stretches from touching, and it opens
// only once the fence has committed: closing admission stops new route fills,
// not routes already cached. Fencing after the swap would leave a cached route
// minting identities for a revision that is already retiring.
func (lc *DeploymentLifecycle) fenceAndApply(
	ctx context.Context,
	deploymentID uuid.UUID,
	snap LifecycleSnapshot,
) (LifecycleResult, error) {
	retry := retryLater(snap)
	if err := lc.routes.InvalidateDeploymentStrict(ctx, snap.Ref); err != nil {
		return retry, err
	}
	candidate := snap.candidateRevision()
	var transition DeploymentTransition
	var err error
	if candidate.IsUndeploy() {
		transition, err = snap.Control.CommitUndeploy()
	} else {
		transition, err = snap.Control.CommitCandidate()
	}
	if err != nil {
		return retry, err
	}
	_, to, err := transition.States()
	if err != nil {
		return retry, err
	}
	finalizedAt := lc.now()
	sub := SubTransitions{
		SucceedRevision:                 &SucceedRevisionCmd{RevisionID: candidate.ID, FinalizedAt: finalizedAt},
		FinalizeOperation:               &OperationFinalization{OperationID: candidate.OperationID, FinalizedAt: finalizedAt},
		RecordServingAssignmentRevision: true,
	}
	if !candidate.IsUndeploy() {
		sub.SucceedRevision.ServingAssignmentGeneration = to.Generation
	}
	if snap.Control.ServingRevisionID != nil {
		// Safe to read outside tx D: the CAS asserts the serving pointer is
		// unchanged, and an applied revision's ServingAssignmentGeneration never changes.
		retiring, err := lc.revisions.Get(ctx, *snap.Control.ServingRevisionID)
		if err != nil {
			return retry, err
		}
		if retiring.IsUndeploy() || retiring.ServingAssignmentGeneration <= 0 {
			return lc.verdict(ctx, "cutover", snap, LifecycleDispositionInconsistent), nil
		}
		sub.CreateRetirement = &RevisionRetirement{
			ID:                   uuid.New(),
			DeploymentID:         deploymentID,
			RevisionID:           retiring.ID,
			AssignmentGeneration: retiring.ServingAssignmentGeneration,
			State:                appdeploy.RevisionRetirementStatePending,
			ForcePruneAt:         finalizedAt.Add(appdeploy.RuntimeRetirementForcePruneInterval),
			CreatedAt:            finalizedAt,
			UpdatedAt:            finalizedAt,
		}
	}
	applied, err := lc.applyTransition(ctx, deploymentID, transition, sub)
	if err != nil {
		return retry, err
	}
	if !applied {
		reread, err := lc.deployments.LoadLifecycleSnapshot(ctx, deploymentID)
		if err != nil {
			return retry, err
		}
		decision := ClassifyCutover(reread)
		if decision.Action != CutoverActionNone {
			return retry, nil
		}
		return lc.verdict(ctx, "cutover", reread, decision.Disposition), nil
	}
	lc.routes.InvalidateDeployment(ctx, snap.Ref)
	return LifecycleResult{
		Disposition:        LifecycleDispositionChanged,
		EnvironmentID:      snap.Ref.EnvironmentID,
		AssignmentsChanged: true,
	}, nil
}

// Recover finishes one deployment's lifecycle from the step ClassifyRecovery
// reports as missing. The scan loop that feeds it owns paging and isolation.
func (lc *DeploymentLifecycle) Recover(
	ctx context.Context,
	deploymentID uuid.UUID,
	now time.Time,
	staleAfter time.Duration,
) (RecoveryResult, error) {
	snap, err := lc.deployments.LoadLifecycleSnapshot(ctx, deploymentID)
	if err != nil {
		return RecoveryResult{LifecycleResult: retryLater(snap)}, err
	}
	decision := ClassifyRecovery(snap, now, staleAfter)
	switch decision.Action {
	case RecoveryActionWaitRunner:
		return RecoveryResult{
			LifecycleResult: retryLater(snap),
			Action:          decision.Action,
		}, nil
	case RecoveryActionAdvanceCutover:
		cut, err := lc.AdvanceCutover(ctx, deploymentID)
		return RecoveryResult{LifecycleResult: cut, Action: decision.Action}, err
	case RecoveryActionFailTimedOut:
		failed, err := lc.failCandidate(ctx, snap, operationFailure(DeploymentOperationFailureCodeDeploymentTimeout, ""))
		return RecoveryResult{LifecycleResult: failed, Action: decision.Action}, err
	case RecoveryActionRepairOperation:
		return lc.repairOperation(ctx, snap, now)
	default:
		return RecoveryResult{LifecycleResult: lc.verdict(ctx, "recover", snap, decision.Disposition)}, nil
	}
}

// repairOperation finalizes an abandoned PROCESSING operation, row R9: the
// crash happened before admission, so there is no candidate to clean up.
func (lc *DeploymentLifecycle) repairOperation(
	ctx context.Context,
	snap LifecycleSnapshot,
	now time.Time,
) (RecoveryResult, error) {
	operation := snap.activeOperation()
	failure := operationFailure(DeploymentOperationFailureCodeDeploymentInterrupted, "")
	err := lc.operations.FailProcessing(ctx, FinalizeDeploymentOperationCmd{
		ID:          operation.ID,
		Snapshot:    deploymentOperationSnapshot(operation),
		Failure:     &failure,
		FinalizedAt: now,
	})
	if errors.Is(err, ErrDeploymentOperationConflict) {
		return RecoveryResult{
			LifecycleResult: LifecycleResult{Disposition: LifecycleDispositionAlreadyDone, EnvironmentID: snap.Ref.EnvironmentID},
			Action:          RecoveryActionRepairOperation,
		}, nil
	}
	if err != nil {
		return RecoveryResult{
			LifecycleResult: retryLater(snap),
			Action:          RecoveryActionRepairOperation,
		}, err
	}
	return RecoveryResult{
		LifecycleResult: LifecycleResult{Disposition: LifecycleDispositionChanged, EnvironmentID: snap.Ref.EnvironmentID},
		Action:          RecoveryActionRepairOperation,
	}, nil
}

func (lc *DeploymentLifecycle) applyTransition(
	ctx context.Context,
	deploymentID uuid.UUID,
	transition DeploymentTransition,
	sub SubTransitions,
) (bool, error) {
	var applied bool
	err := data.WithTx(ctx, lc.deployments, func(ctx context.Context, txDeployments DeploymentTxRepo) error {
		var err error
		applied, err = txDeployments.ApplyTransition(ctx, deploymentID, transition, sub)
		return err
	})
	return applied, err
}

func (lc *DeploymentLifecycle) verdict(
	ctx context.Context,
	entry string,
	snap LifecycleSnapshot,
	disposition LifecycleDisposition,
) LifecycleResult {
	if disposition == LifecycleDispositionInconsistent {
		var candidateStatus appdeploy.RevisionStatus
		if snap.Candidate != nil {
			candidateStatus = snap.Candidate.Status
		}
		lc.logger.ErrorContext(ctx, "appdeploy lifecycle: persisted state violates an invariant",
			"entry", entry,
			"tenant_id", snap.Ref.TenantID,
			"app_id", snap.Ref.AppID,
			"environment_id", snap.Ref.EnvironmentID,
			"phase", snap.Control.Phase().String(),
			"admission", snap.Control.Admission,
			"candidate_status", candidateStatus)
	}
	return LifecycleResult{Disposition: disposition, EnvironmentID: snap.Ref.EnvironmentID}
}

func deploymentOperationSnapshot(operation *DeploymentOperation) DeploymentOperationSnapshot {
	snapshot := DeploymentOperationSnapshot{EnvironmentName: operation.EnvironmentName}
	snapshot.describeVersionFrom(operation)
	return snapshot
}

func preparationFailure(report PreparationReceipt) (DeploymentOperationFailure, error) {
	if report.Failure == nil {
		return DeploymentOperationFailure{}, fmt.Errorf("preparation report carries no failure: %w", ErrInvalidArgument)
	}
	code, err := deploymentOperationFailureCodeForPreparation(*report.Failure)
	if err != nil {
		return DeploymentOperationFailure{}, err
	}
	return operationFailure(code, report.FailureMessage), nil
}

func deploymentOperationFailureCodeForPreparation(
	kind appdeploy.PreparationFailureKind,
) (DeploymentOperationFailureCode, error) {
	switch kind {
	case appdeploy.PreparationFailureRevisionInvalid:
		return DeploymentOperationFailureCodeVersionNotDeployable, nil
	case appdeploy.PreparationFailureInputInvalid:
		return DeploymentOperationFailureCodeDeploymentConfigurationInvalid, nil
	case appdeploy.PreparationFailureCredentialUnavailable:
		return DeploymentOperationFailureCodeCredentialUnavailable, nil
	case appdeploy.PreparationFailureRuntimeUnavailable:
		return DeploymentOperationFailureCodeRuntimeUnavailable, nil
	case appdeploy.PreparationFailureInternal:
		return DeploymentOperationFailureCodeInternalError, nil
	default:
		return "", ErrInvalidArgument
	}
}
