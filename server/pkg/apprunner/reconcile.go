package apprunner

import (
	"time"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const dslSweepGrace = 10 * time.Minute

// prepared marks the revisions the registry already holds ready: they only rebind
// their secrets and re-report their receipt.
type revisionLoad struct {
	revision  enterpriseclient.AssignedRevisionRef
	preparing bool
	prepared  bool
}

func (r *Runner) sweepStaleDSL() {
	keep := make(map[string]struct{})
	for _, revisionID := range r.registry.allRevisionIDs() {
		keep[revisionID] = struct{}{}
	}
	if err := r.dslStore.Sweep(keep, dslSweepGrace); err != nil {
		r.logger.Warn("DSL sweep failed", "err", err)
	}
}

func revisionIdentity(ref enterpriseclient.AssignedRevisionRef) enterpriseclient.AssignedRevisionRef {
	ref.Generation = 0
	return ref
}

func deploymentCoordinatesFromControlPlane(
	deployment enterpriseclient.DeploymentAssignment,
) deploymentCoordinates {
	return deploymentCoordinates{
		tenantID:      deployment.TenantID,
		appID:         deployment.AppID,
		environmentID: deployment.EnvironmentID,
	}
}

func deploymentStateFromControlPlane(
	deployment enterpriseclient.DeploymentAssignment,
) deploymentState {
	state := deploymentState{
		deploymentID:      deployment.DeploymentID,
		coordinates:       deploymentCoordinatesFromControlPlane(deployment),
		controlGeneration: deployment.ControlGeneration,
		serving:           revisionAssignmentFromControlPlane(deployment.Serving),
		preparing:         revisionAssignmentFromControlPlane(deployment.Preparing),
	}
	for _, retirement := range deployment.Retirements {
		state.retirements = append(state.retirements, retirementState{
			retirementID:         retirement.RetirementID,
			revisionID:           retirement.RevisionID,
			assignmentGeneration: retirement.AssignmentGeneration,
		})
	}
	return state
}

func revisionAssignmentFromControlPlane(assignment *enterpriseclient.RevisionAssignment) revisionAssignment {
	if assignment == nil {
		return revisionAssignment{}
	}
	return revisionAssignment{revisionID: assignment.RevisionID, generation: assignment.Generation}
}
