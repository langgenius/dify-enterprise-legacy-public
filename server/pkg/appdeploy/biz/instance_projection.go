package biz

import (
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

const (
	defaultInstanceStaleThreshold = 150 * time.Second
	defaultInstanceAckGrace       = 120 * time.Second
	defaultInstanceReloadGrace    = 120 * time.Second
)

// InstanceStateThresholds are the observation windows the instance state is
// read through. Stale is sized against the runner's reconcile interval; the two
// graces bound how long a lagging applied revision is still read as serving.
type InstanceStateThresholds struct {
	Stale       time.Duration
	AckGrace    time.Duration
	ReloadGrace time.Duration
}

func DefaultInstanceStateThresholds() InstanceStateThresholds {
	return InstanceStateThresholds{
		Stale:       defaultInstanceStaleThreshold,
		AckGrace:    defaultInstanceAckGrace,
		ReloadGrace: defaultInstanceReloadGrace,
	}
}

func (t InstanceStateThresholds) withDefaults() InstanceStateThresholds {
	defaults := DefaultInstanceStateThresholds()
	if t.Stale <= 0 {
		t.Stale = defaults.Stale
	}
	if t.AckGrace <= 0 {
		t.AckGrace = defaults.AckGrace
	}
	if t.ReloadGrace <= 0 {
		t.ReloadGrace = defaults.ReloadGrace
	}
	return t
}

type deploymentAction uint8

const (
	deploymentActionNone deploymentAction = iota
	deploymentActionDeploy
	deploymentActionUndeploy
)

// runnerObservation is what the runner serving a deployment left behind on its
// last reconcile. Absent means no runner has ever reported.
type runnerObservation struct {
	LastReconcileAt           *time.Time
	AppliedAssignmentRevision int64
	// AppliedRegressedAt is when the applied revision was last seen to move
	// backwards, which is the runner having restarted and reloading its
	// resident set from scratch.
	AppliedRegressedAt *time.Time
}

// runnerServingObservation is the residency the runner last reported for the
// serving revision, read only when the report names the revision that is
// still serving. Absent means the runner has not reported over the resident
// snapshot channel yet, and the projection falls through to the lag rows.
type runnerServingObservation struct {
	Residency RevisionResidency
}

func (r *runnerServingObservation) failed() bool {
	return r != nil && r.Residency == RevisionResidencyFailed
}

func (r *runnerServingObservation) loading() bool {
	return r != nil && r.Residency == RevisionResidencyLoading
}

// instanceProjection is the observed state one instance state is read from: the
// control-plane roles a deployment holds, and what the runner holding them last
// reported. It is the console-side twin of routeProjection — same grain, same
// shape, read from the same snapshot — and the two are held against each other
// on one shared fixture so the pair a caller can observe stays legal.
type instanceProjection struct {
	Control                   DeploymentControlState
	CandidateAction           deploymentAction
	ActiveOperation           *DeploymentOperation
	Runner                    *runnerObservation
	RetirementPending         bool
	ServingAssignmentRevision int64
	// ServingFinalizedAt is when the serving revision was cut over, the baseline
	// the acknowledgement grace is measured from.
	ServingFinalizedAt *time.Time
	ServingReport      *runnerServingObservation
	Now                time.Time
	Thresholds         InstanceStateThresholds
}

func (p instanceProjection) state() appdeploy.InstanceState {
	p.Thresholds = p.Thresholds.withDefaults()
	switch action := p.inFlight(); {
	case action == deploymentActionUndeploy: // 1
		return appdeploy.InstanceStateStopping
	case p.Control.ServingRevisionID == nil && action == deploymentActionDeploy: // 2
		return appdeploy.InstanceStateStarting
	case p.Control.ServingRevisionID == nil && p.draining(): // 3
		return appdeploy.InstanceStateStopping
	case p.Control.ServingRevisionID == nil: // 4
		return appdeploy.InstanceStateUndeployed
	case p.observationStale(): // 5
		return appdeploy.InstanceStateUnknown
	case p.ServingReport.failed(): // 6
		return appdeploy.InstanceStateError
	case p.ServingReport.loading(): // 6b: prepare-then-cutover proved residency
		// at cutover, so a serving revision reported loading is a reload.
		return appdeploy.InstanceStateStarting
	case p.reloading(): // 7
		return appdeploy.InstanceStateStarting
	case p.appliedLagsServing() && p.withinAckGrace(): // 8
		return appdeploy.InstanceStateRunning
	case p.appliedLagsServing(): // 9
		return appdeploy.InstanceStateStarting
	default: // 10
		return appdeploy.InstanceStateRunning
	}
}

// inFlight answers what the deployment is currently being moved towards. The
// candidate slot is the precise answer, but it is filled only once the
// operation has been admitted, and the console must not blank a row out for the
// stretch before that: an unsettled operation stands in for the slot it is
// about to take.
func (p instanceProjection) inFlight() deploymentAction {
	if p.CandidateAction != deploymentActionNone {
		return p.CandidateAction
	}
	if p.ActiveOperation == nil || p.ActiveOperation.Status.Terminal() {
		return deploymentActionNone
	}
	switch p.ActiveOperation.Type {
	case DeploymentOperationTypeDeploy:
		return deploymentActionDeploy
	case DeploymentOperationTypeUndeploy:
		return deploymentActionUndeploy
	default:
		return deploymentActionNone
	}
}

func (p instanceProjection) observationStale() bool {
	if p.Runner == nil || p.Runner.LastReconcileAt == nil {
		return true
	}
	return p.Now.Sub(*p.Runner.LastReconcileAt) > p.Thresholds.Stale
}

func (p instanceProjection) reloading() bool {
	if p.Runner == nil || p.Runner.AppliedRegressedAt == nil {
		return false
	}
	return p.Now.Sub(*p.Runner.AppliedRegressedAt) <= p.Thresholds.ReloadGrace
}

func (p instanceProjection) appliedLagsServing() bool {
	return p.Runner != nil && p.Runner.AppliedAssignmentRevision < p.ServingAssignmentRevision
}

// draining holds while a revision that has left the serving slot is still being
// served by the runner. The retirement record alone does not answer that: it is
// pruned on a worst-case drain deadline sized for the runner that has not yet
// reconciled, so reading the console state off the record holds a finished
// undeploy at STOPPING for the whole window. A runner that has caught up to the
// serving assignment revision has applied an assignment the revision is no
// longer in, which is the fact the retirement receipt used to carry.
func (p instanceProjection) draining() bool {
	return p.RetirementPending && p.appliedLagsServing()
}

// withinAckGrace holds while a runner that was proven loaded at cutover has not
// yet acknowledged the assignment revision that carried it. Prepare-then-cutover
// is what makes the lag a reporting delay rather than an outage, so an upgrade
// never blinks through STARTING.
func (p instanceProjection) withinAckGrace() bool {
	if p.ServingFinalizedAt == nil {
		return false
	}
	return p.Now.Sub(*p.ServingFinalizedAt) <= p.Thresholds.AckGrace
}
