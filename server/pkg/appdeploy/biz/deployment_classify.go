package biz

import (
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type PreparationAction uint8

const (
	PreparationActionNone PreparationAction = iota
	PreparationActionMarkReady
	PreparationActionAdvanceCutover
	PreparationActionFailCandidate
)

type PreparationDecision struct {
	Action      PreparationAction
	Disposition LifecycleDisposition
}

// ClassifyPreparationReport judges what a runner reported about a candidate it
// was asked to load. It reads only the snapshot; the gate chain runs in order,
// and the first gate that answers ends the walk.
//
//	report
//	  │
//	  ├─ generation != the deployment's ─────────────▶ IgnoredStale
//	  ├─ phase is Invalid ──────────────────────────▶ Inconsistent
//	  ├─ the candidate is not the revision reported ─▶ IgnoredStale
//	  ├─ the candidate row cannot be read ──────────▶ Inconsistent
//	  │
//	  ▼ candidate.Status
//	PREPARING ─┬─ undeploy, or the operation is not deploying ▶ Inconsistent
//	           ├─ the report carries a failure ───────────────▶ FailCandidate  (Changed)
//	           └─ otherwise ─────────────────────────────────▶ MarkReady      (Changed)
//	READY ─────┬─ the operation is not deploying ─────────────▶ Inconsistent
//	           ├─ the report carries a failure ───────────────▶ FailCandidate  (Changed)
//	           └─ otherwise ─────────────────────────────────▶ AdvanceCutover (AlreadyDone)
//	APPLIED,
//	FAILED ───────────────────────────────────────────────────▶ Inconsistent
//
// The READY row is a resent report: it changed nothing, so the disposition is
// AlreadyDone, but the cutover it belongs to may still be unfinished, so the
// action pushes it along.
func ClassifyPreparationReport(snap LifecycleSnapshot, report PreparationReceipt) PreparationDecision {
	if report.AssignmentGeneration != snap.Control.Generation {
		return PreparationDecision{Disposition: LifecycleDispositionIgnoredStale}
	}
	if snap.Control.Phase() == ControlPhaseInvalid {
		return PreparationDecision{Disposition: LifecycleDispositionInconsistent}
	}
	if snap.Control.CandidateRevisionID == nil || *snap.Control.CandidateRevisionID != report.RevisionID {
		return PreparationDecision{Disposition: LifecycleDispositionIgnoredStale}
	}
	candidate := snap.candidateRevision()
	if candidate == nil {
		return PreparationDecision{Disposition: LifecycleDispositionInconsistent}
	}
	failed := report.Failure != nil
	switch candidate.Status {
	case appdeploy.RevisionStatusPreparing:
		if candidate.IsUndeploy() || !operationDeploying(snap) {
			return PreparationDecision{Disposition: LifecycleDispositionInconsistent}
		}
		if failed {
			return PreparationDecision{Action: PreparationActionFailCandidate, Disposition: LifecycleDispositionChanged}
		}
		return PreparationDecision{Action: PreparationActionMarkReady, Disposition: LifecycleDispositionChanged}
	case appdeploy.RevisionStatusReady:
		if !operationDeploying(snap) {
			return PreparationDecision{Disposition: LifecycleDispositionInconsistent}
		}
		if failed {
			return PreparationDecision{Action: PreparationActionFailCandidate, Disposition: LifecycleDispositionChanged}
		}
		return PreparationDecision{Action: PreparationActionAdvanceCutover, Disposition: LifecycleDispositionAlreadyDone}
	default:
		return PreparationDecision{Disposition: LifecycleDispositionInconsistent}
	}
}

type CutoverAction uint8

const (
	CutoverActionNone CutoverAction = iota
	CutoverActionCloseAdmission
	CutoverActionFenceAndApply
)

type CutoverDecision struct {
	Action      CutoverAction
	Disposition LifecycleDisposition
}

// ClassifyCutover names the one missing step; it is stateless across calls.
//
//	snapshot
//	  │
//	  ├─ phase is Invalid ──────────────▶ Inconsistent
//	  ├─ phase is Idle ─────────────────▶ AlreadyDone    the cutover finished
//	  ├─ the candidate row cannot be read ▶ Inconsistent
//	  │
//	  ▼ candidate.Status
//	READY ─────┬─ admission OPEN ───────▶ CloseAdmission (Changed)      R3
//	           └─ admission CLOSED ─────▶ FenceAndApply  (Changed)      R4
//	PREPARING ─┬─ admission CLOSED, undeploy, or not deploying ▶ Inconsistent  R8
//	           └─ otherwise ────────────▶ Rejected       not loaded yet
//	APPLIED ───┬─ undeploy, no serving ▶ AlreadyDone                   R7
//	           └─ otherwise ────────────▶ Inconsistent
//	FAILED ─────────────────────────────▶ Inconsistent                  R6
//
// The two Changed rows walk one step each, which is what lets a caller resume a
// cutover that stopped anywhere:
//
//	CandidateOpen ──CloseAdmission──▶ CandidateClosed ──FenceAndApply──▶ Idle
func ClassifyCutover(snap LifecycleSnapshot) CutoverDecision {
	switch snap.Control.Phase() {
	case ControlPhaseInvalid:
		return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
	case ControlPhaseIdle:
		return CutoverDecision{Disposition: LifecycleDispositionAlreadyDone}
	}
	candidate := snap.candidateRevision()
	if candidate == nil {
		return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
	}
	switch candidate.Status {
	case appdeploy.RevisionStatusApplied: // R7
		if candidate.IsUndeploy() && snap.Control.ServingRevisionID == nil {
			return CutoverDecision{Disposition: LifecycleDispositionAlreadyDone}
		}
		return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
	case appdeploy.RevisionStatusFailed: // R6
		return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
	case appdeploy.RevisionStatusPreparing:
		if candidate.IsUndeploy() ||
			snap.Control.Admission == AdmissionStateClosed || // R8
			!operationDeploying(snap) {
			return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
		}
		return CutoverDecision{Disposition: LifecycleDispositionRejected}
	case appdeploy.RevisionStatusReady:
		if candidate.IsUndeploy() && snap.Control.ServingRevisionID == nil {
			return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
		}
		if !operationDeploying(snap) {
			return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
		}
		if snap.Control.Admission == AdmissionStateOpen { // R3
			return CutoverDecision{Action: CutoverActionCloseAdmission, Disposition: LifecycleDispositionChanged}
		}
		return CutoverDecision{Action: CutoverActionFenceAndApply, Disposition: LifecycleDispositionChanged} // R4
	default:
		return CutoverDecision{Disposition: LifecycleDispositionInconsistent}
	}
}

type RecoveryAction uint8

const (
	RecoveryActionNone RecoveryAction = iota
	RecoveryActionWaitRunner
	RecoveryActionAdvanceCutover
	RecoveryActionFailTimedOut
	RecoveryActionRepairOperation
)

type RecoveryDecision struct {
	Action      RecoveryAction
	Disposition LifecycleDisposition
}

// ClassifyRecovery classifies a deployment no request is driving. It is the
// only classifier that reads a clock, and now is injected.
//
//	snapshot, now
//	  │
//	  ├─ phase is Invalid ──────────────────────────▶ Inconsistent        R5
//	  │
//	  ├─ phase is Idle ─┬─ no operation ───────────▶ AlreadyDone          R1
//	  │                 ├─ not PROCESSING ─────────▶ Inconsistent
//	  │                 ├─ younger than staleAfter ▶ RetryLater
//	  │                 └─ older ──────────────────▶ RepairOperation      R9
//	  │
//	  ├─ the candidate row cannot be read ─────────▶ Inconsistent
//	  │
//	  ▼ candidate.Status
//	READY ─────────────────────────────────────────▶ AdvanceCutover    R3, R4
//	PREPARING ─┬─ closed, undeploy, or not deploying ▶ Inconsistent        R8
//	           ├─ started within staleAfter ───────▶ WaitRunner   (RetryLater)
//	           └─ older ───────────────────────────▶ FailTimedOut (Changed) R2
//	APPLIED ───┬─ undeploy, no serving ────────────▶ AlreadyDone          R7
//	           └─ otherwise ───────────────────────▶ Inconsistent
//	FAILED ────────────────────────────────────────▶ Inconsistent         R6
//
// R9 is the one row no other classifier has: the control state is clean, but an
// operation was left PROCESSING by a crash that happened before admission, and
// only age can tell it apart from one still in flight.
func ClassifyRecovery(snap LifecycleSnapshot, now time.Time, staleAfter time.Duration) RecoveryDecision {
	switch snap.Control.Phase() {
	case ControlPhaseInvalid: // R5
		return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
	case ControlPhaseIdle: // R1, R9
		return classifyIdleRecovery(snap.activeOperation(), now, staleAfter)
	}
	candidate := snap.candidateRevision()
	if candidate == nil {
		return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
	}
	switch candidate.Status {
	case appdeploy.RevisionStatusApplied: // R7
		if candidate.IsUndeploy() && snap.Control.ServingRevisionID == nil {
			return RecoveryDecision{Disposition: LifecycleDispositionAlreadyDone}
		}
		return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
	case appdeploy.RevisionStatusFailed: // R6
		return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
	case appdeploy.RevisionStatusPreparing:
		if candidate.IsUndeploy() ||
			snap.Control.Admission == AdmissionStateClosed || // R8
			!operationDeploying(snap) {
			return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
		}
		return classifyPreparingRecovery(snap.Operation.StartedAt, now, staleAfter) // R2
	case appdeploy.RevisionStatusReady:
		if candidate.IsUndeploy() && snap.Control.ServingRevisionID == nil {
			return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
		}
		if !operationDeploying(snap) {
			return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
		}
		return RecoveryDecision{Action: RecoveryActionAdvanceCutover, Disposition: LifecycleDispositionChanged} // R3, R4
	default:
		return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
	}
}

func classifyIdleRecovery(operation *DeploymentOperation, now time.Time, staleAfter time.Duration) RecoveryDecision {
	if operation == nil { // R1
		return RecoveryDecision{Disposition: LifecycleDispositionAlreadyDone}
	}
	if operation.Status != DeploymentOperationStatusProcessing {
		return RecoveryDecision{Disposition: LifecycleDispositionInconsistent}
	}
	if operation.RequestedAt.Add(staleAfter).After(now) {
		return RecoveryDecision{Disposition: LifecycleDispositionRetryLater}
	}
	return RecoveryDecision{Action: RecoveryActionRepairOperation, Disposition: LifecycleDispositionChanged} // R9
}

func classifyPreparingRecovery(startedAt *time.Time, now time.Time, staleAfter time.Duration) RecoveryDecision {
	if startedAt == nil || startedAt.Add(staleAfter).After(now) {
		return RecoveryDecision{Action: RecoveryActionWaitRunner, Disposition: LifecycleDispositionRetryLater}
	}
	return RecoveryDecision{Action: RecoveryActionFailTimedOut, Disposition: LifecycleDispositionChanged}
}

func operationDeploying(snap LifecycleSnapshot) bool {
	operation := snap.activeOperation()
	return operation != nil && operation.Status == DeploymentOperationStatusDeploying
}
