package biz

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

// DeploymentControlState is the whole of a deployment's lifecycle state: which
// revision answers requests, which one is being prepared to replace it, whether
// new request identities may be minted, and the counter that fences both.
type DeploymentControlState struct {
	ServingRevisionID   *uuid.UUID
	CandidateRevisionID *uuid.UUID
	Admission           AdmissionState
	Generation          int64
}

// ControlPhase names the three legal combinations of the candidate slot and
// admission. No edge produces CLOSED without a candidate and none leads out of
// it: every edge out of CLOSED needs a candidate to carry it. An undeploy is a
// revision with no target, so it rides the same slot and the same edges as a
// deploy.
//
//	                AdmitCandidate                CloseAdmission
//	┌──────┐ ──────────────────▶ ┌───────────────┐ ──────────▶ ┌─────────────────┐
//	│ Idle │ ◀────────────────── │ CandidateOpen │             │ CandidateClosed │
//	└──────┘    ClearCandidate   └───────────────┘             └─────────────────┘
//	   ▲  │                             │      ForceUndeploy        ▲     │
//	   │  └─────────────────────────────┴───────────────────────────┘     │
//	   └────── AbortClosedCandidate, CommitCandidate, CommitUndeploy ──────┘
//
// ForceUndeploy reaches CandidateClosed from any phase in one edge (admit and
// close together), replacing an existing candidate. Invalid is CLOSED with no
// candidate: no edge produces it and none leads out of it; classifiers report
// Inconsistent and write nothing.
type ControlPhase uint8

const (
	ControlPhaseInvalid ControlPhase = iota
	ControlPhaseIdle
	ControlPhaseCandidateOpen
	ControlPhaseCandidateClosed
)

func (p ControlPhase) String() string {
	switch p {
	case ControlPhaseIdle:
		return "idle"
	case ControlPhaseCandidateOpen:
		return "candidate_open"
	case ControlPhaseCandidateClosed:
		return "candidate_closed"
	default:
		return "invalid"
	}
}

func (state DeploymentControlState) Phase() ControlPhase {
	if state.invalidReason() != "" {
		return ControlPhaseInvalid
	}
	switch {
	case state.CandidateRevisionID == nil && state.Admission == AdmissionStateOpen:
		return ControlPhaseIdle
	case state.CandidateRevisionID != nil && state.Admission == AdmissionStateOpen:
		return ControlPhaseCandidateOpen
	case state.CandidateRevisionID != nil && state.Admission == AdmissionStateClosed:
		return ControlPhaseCandidateClosed
	default:
		return ControlPhaseInvalid
	}
}

type LifecycleSnapshot struct {
	// Ref carries the deployment's identity for effects outside the control
	// state, route invalidation above all. The classifiers never read it.
	Ref       DeploymentRef
	Control   DeploymentControlState
	Candidate *DeploymentRevision
	Operation *DeploymentOperation
}

func (snap LifecycleSnapshot) candidateRevision() *DeploymentRevision {
	if snap.Control.CandidateRevisionID == nil ||
		snap.Candidate == nil ||
		snap.Candidate.ID != *snap.Control.CandidateRevisionID {
		return nil
	}
	return snap.Candidate
}

func (snap LifecycleSnapshot) activeOperation() *DeploymentOperation {
	if snap.Operation == nil || snap.Operation.Status.Terminal() {
		return nil
	}
	return snap.Operation
}

// A disposition says what a caller should do with an answer, not whether the
// call succeeded. Only RetryLater and Inconsistent need a follow-up call.
//
//	Changed       the state moved
//	AlreadyDone   a replay landed on the target state
//	IgnoredStale  fenced out by generation or revision id
//	Rejected      permanently illegal here; consume it, do not resend
//	RetryLater    transient; the sender comes back with the whole batch
//	Inconsistent  structurally impossible; write nothing and raise
type LifecycleDisposition uint8

const (
	LifecycleDispositionChanged LifecycleDisposition = iota + 1
	LifecycleDispositionAlreadyDone
	LifecycleDispositionIgnoredStale
	LifecycleDispositionRejected
	LifecycleDispositionRetryLater
	LifecycleDispositionInconsistent
)

func (d LifecycleDisposition) String() string {
	switch d {
	case LifecycleDispositionChanged:
		return "changed"
	case LifecycleDispositionAlreadyDone:
		return "already_done"
	case LifecycleDispositionIgnoredStale:
		return "ignored_stale"
	case LifecycleDispositionRejected:
		return "rejected"
	case LifecycleDispositionRetryLater:
		return "retry_later"
	case LifecycleDispositionInconsistent:
		return "inconsistent"
	default:
		return "unknown"
	}
}

// DeploymentTransition is an immutable (from, to) pair that only the operations
// on DeploymentControlState produce. The unexported fields are the guard: an
// edge the domain does not define cannot be built, and a zero value fails
// validate because its admission is neither OPEN nor CLOSED.
//
//	ControlState ──operation──▶ Transition{from, to}
//	                                     │
//	                                     ▼
//	                        UPDATE deployment
//	                          SET   ... = to
//	                          WHERE ... = from        all four fields
//	                                     │
//	                       ┌─── 1 row ───┴─── 0 rows ───┐
//	                       ▼                            ▼
//	              the sub-writes ride              (false, nil)
//	              the same transaction        a concurrent writer changed
//	                                           the row; reread and reclassify
//
// Edges that move a role bump both Generation and AssignmentRevision.
// Generation per deployment fences a runner's report; AssignmentRevision per
// environment is the cursor the runner acknowledges. CloseAdmission bumps
// neither: admission gates request identities, not what a runner loads.
type DeploymentTransition struct {
	from DeploymentControlState
	to   DeploymentControlState
}

func (d *Deployment) ControlState() DeploymentControlState {
	if d == nil {
		return DeploymentControlState{}
	}
	return DeploymentControlState{
		ServingRevisionID:   ptr.Clone(d.ServingRevisionID),
		CandidateRevisionID: ptr.Clone(d.CandidateRevisionID),
		Admission:           d.Admission,
		Generation:          d.Generation,
	}
}

func (state DeploymentControlState) Equal(other DeploymentControlState) bool {
	return uuidPtrEqual(state.ServingRevisionID, other.ServingRevisionID) &&
		uuidPtrEqual(state.CandidateRevisionID, other.CandidateRevisionID) &&
		state.Admission == other.Admission &&
		state.Generation == other.Generation
}

func (state DeploymentControlState) AdmitCandidate(candidateRevisionID uuid.UUID) (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if candidateRevisionID == uuid.Nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision id is required")
	}
	if state.Admission != AdmissionStateOpen {
		return DeploymentTransition{}, deploymentTransitionConflict("admission is closed")
	}
	if state.CandidateRevisionID != nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision already exists")
	}
	if state.ServingRevisionID != nil && *state.ServingRevisionID == candidateRevisionID {
		return DeploymentTransition{}, deploymentTransitionConflict("serving and candidate revisions must differ")
	}

	next := state.clone()
	next.CandidateRevisionID = ptr.Clone(&candidateRevisionID)
	next.Generation++
	return newDeploymentTransition(state, next), nil
}

func (state DeploymentControlState) CloseAdmission() (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if state.Admission != AdmissionStateOpen {
		return DeploymentTransition{}, deploymentTransitionConflict("admission is not open")
	}
	if state.CandidateRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision is required")
	}

	next := state.clone()
	next.Admission = AdmissionStateClosed
	return newDeploymentTransition(state, next), nil
}

func (state DeploymentControlState) ClearCandidate() (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if state.Admission != AdmissionStateOpen {
		return DeploymentTransition{}, deploymentTransitionConflict("admission is not open")
	}
	if state.CandidateRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision is required")
	}

	next := state.clone()
	next.CandidateRevisionID = nil
	next.Generation++
	return newDeploymentTransition(state, next), nil
}

func (state DeploymentControlState) AbortClosedCandidate() (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if state.Admission != AdmissionStateClosed {
		return DeploymentTransition{}, deploymentTransitionConflict("admission is not closed")
	}
	if state.CandidateRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision is required")
	}

	next := state.clone()
	next.CandidateRevisionID = nil
	next.Admission = AdmissionStateOpen
	next.Generation++
	return newDeploymentTransition(state, next), nil
}

func (state DeploymentControlState) ForceUndeploy(candidateRevisionID uuid.UUID) (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if state.ServingRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("serving revision is required")
	}
	if candidateRevisionID == uuid.Nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision id is required")
	}
	if *state.ServingRevisionID == candidateRevisionID {
		return DeploymentTransition{}, deploymentTransitionConflict("serving and candidate revisions must differ")
	}

	next := state.clone()
	next.CandidateRevisionID = ptr.Clone(&candidateRevisionID)
	next.Admission = AdmissionStateClosed
	next.Generation++
	return newDeploymentTransition(state, next), nil
}

func (state DeploymentControlState) CommitCandidate() (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if state.Admission != AdmissionStateClosed {
		return DeploymentTransition{}, deploymentTransitionConflict("admission is not closed")
	}
	if state.CandidateRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision is required")
	}

	next := state.clone()
	next.ServingRevisionID = ptr.Clone(state.CandidateRevisionID)
	next.CandidateRevisionID = nil
	next.Admission = AdmissionStateOpen
	next.Generation++
	return newDeploymentTransition(state, next), nil
}

func (state DeploymentControlState) CommitUndeploy() (DeploymentTransition, error) {
	if err := state.validate(); err != nil {
		return DeploymentTransition{}, err
	}
	if state.Admission != AdmissionStateClosed {
		return DeploymentTransition{}, deploymentTransitionConflict("admission is not closed")
	}
	if state.ServingRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("serving revision is required")
	}
	if state.CandidateRevisionID == nil {
		return DeploymentTransition{}, deploymentTransitionConflict("candidate revision is required")
	}

	next := state.clone()
	next.ServingRevisionID = nil
	next.CandidateRevisionID = nil
	next.Admission = AdmissionStateOpen
	next.Generation++
	return newDeploymentTransition(state, next), nil
}

func (transition DeploymentTransition) States() (DeploymentControlState, DeploymentControlState, error) {
	if err := transition.validate(); err != nil {
		return DeploymentControlState{}, DeploymentControlState{}, err
	}
	return transition.from.clone(), transition.to.clone(), nil
}

// validate rejects a transition no domain operation produced. Both endpoints of
// a built one are legal control states, so a zero value never reads as one.
func (transition DeploymentTransition) validate() error {
	if transition.from.invalidReason() != "" || transition.to.invalidReason() != "" {
		return fmt.Errorf("deployment transition is invalid: %w", ErrInvalidArgument)
	}
	return nil
}

func (state DeploymentControlState) invalidReason() string {
	if state.Generation < 0 {
		return "generation cannot be negative"
	}
	if !roleIDValid(state.ServingRevisionID) {
		return "serving revision id is invalid"
	}
	if !roleIDValid(state.CandidateRevisionID) {
		return "candidate revision id is invalid"
	}
	if sameRevision(state.ServingRevisionID, state.CandidateRevisionID) {
		return "serving and candidate revisions must differ"
	}
	if state.Admission != AdmissionStateOpen && state.Admission != AdmissionStateClosed {
		return "admission state is invalid"
	}
	if state.CandidateRevisionID == nil && state.Admission == AdmissionStateClosed {
		return "admission is closed without a candidate"
	}
	return ""
}

func (state DeploymentControlState) validate() error {
	if reason := state.invalidReason(); reason != "" {
		return deploymentTransitionConflict(reason)
	}
	return nil
}

func (state DeploymentControlState) clone() DeploymentControlState {
	state.ServingRevisionID = ptr.Clone(state.ServingRevisionID)
	state.CandidateRevisionID = ptr.Clone(state.CandidateRevisionID)
	return state
}

func newDeploymentTransition(from, to DeploymentControlState) DeploymentTransition {
	return DeploymentTransition{from: from.clone(), to: to.clone()}
}

func deploymentTransitionConflict(reason string) error {
	return fmt.Errorf("%s: %w", reason, ErrDeploymentConflict)
}
