package apprunner

import (
	"context"
	"sort"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

// assignmentChanges is the I/O an applied assignment set hands back out, so no
// worker call ever runs under the registry lock.
type assignmentChanges struct {
	Loads   []revisionLoad
	Unloads []revisionUnload
}

// revisionUnload keeps its entry in the registry as RevisionUnloading until
// CompleteUnload takes the token back, so nothing re-adopts a live revision.
type revisionUnload struct {
	deploymentID string
	revisionID   string
	retirementID string
	cancels      []context.CancelCauseFunc
	quiesced     <-chan struct{}
}

// A conflict anywhere rejects everything: applying half of a contradictory set
// would unload revisions the control plane never asked to lose.
func (r *deploymentRegistry) ApplyAssignments(states []deploymentState) (assignmentChanges, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.validateAssignmentSetLocked(states); err != nil {
		return assignmentChanges{}, err
	}

	ordered := append([]deploymentState(nil), states...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].deploymentID < ordered[j].deploymentID })
	desired := make(map[string]struct{}, len(ordered))
	for _, state := range ordered {
		desired[state.deploymentID] = struct{}{}
	}

	var changes assignmentChanges
	for _, deploymentID := range sortedKeys(r.deployments) {
		if _, ok := desired[deploymentID]; ok {
			continue
		}
		changes.Unloads = append(changes.Unloads, r.unassignDeploymentLocked(deploymentID)...)
	}
	for _, state := range ordered {
		deployment := r.deployments[state.deploymentID]
		if deployment == nil {
			deployment = &deploymentEntry{revisions: make(map[string]*revisionEntry)}
			r.deployments[state.deploymentID] = deployment
		}
		changes.Unloads = append(changes.Unloads,
			unloadUndesiredLocked(state.deploymentID, deployment, desiredRevisionIDs(state))...)
		r.adoptActiveLocked(deployment, state)
		changes.Unloads = append(changes.Unloads,
			r.applyRetirementsLocked(deployment, state)...)
		commitDeploymentLocked(deployment, state)
		changes.Loads = append(changes.Loads, assignmentLoadsLocked(deployment, state, r.now())...)
	}
	return changes, nil
}

func (r *deploymentRegistry) validateAssignmentSetLocked(states []deploymentState) error {
	owners := make(map[string]string, len(states)*2)
	seen := make(map[string]struct{}, len(states))
	for _, state := range states {
		if state.deploymentID == "" {
			return errInvalidDeploymentState
		}
		if _, duplicate := seen[state.deploymentID]; duplicate {
			return errInvalidDeploymentState
		}
		seen[state.deploymentID] = struct{}{}
		if err := validateDeploymentState(state); err != nil {
			return err
		}
		for _, revisionID := range sortedKeys(desiredRevisionIDs(state)) {
			if owner, ok := owners[revisionID]; ok && owner != state.deploymentID {
				return errRevisionOwnedByAnotherDeployment
			}
			owners[revisionID] = state.deploymentID
			if err := r.checkRevisionOwnerLocked(state.deploymentID, revisionID); err != nil {
				return err
			}
		}
		if err := r.fenceLocked(state); err != nil {
			return err
		}
	}
	return nil
}

func validateDeploymentState(state deploymentState) error {
	if state.controlGeneration <= 0 {
		return errInvalidDeploymentState
	}
	seenRevisionIDs := make(map[string]struct{}, 2)
	for _, assignment := range []revisionAssignment{state.serving, state.preparing} {
		if assignment.revisionID == "" && assignment.generation == 0 {
			continue
		}
		if assignment.revisionID == "" || assignment.generation <= 0 || assignment.generation > state.controlGeneration {
			return errInvalidDeploymentState
		}
		if _, ok := seenRevisionIDs[assignment.revisionID]; ok {
			return errInvalidDeploymentState
		}
		seenRevisionIDs[assignment.revisionID] = struct{}{}
	}
	if state.preparing.revisionID != "" && state.preparing.generation != state.controlGeneration {
		return errInvalidDeploymentState
	}
	seenRetirementIDs := make(map[string]struct{}, len(state.retirements))
	for _, retirement := range state.retirements {
		if retirement.retirementID == "" ||
			retirement.revisionID == "" ||
			retirement.assignmentGeneration < 1 {
			return errInvalidDeploymentState
		}
		if _, ok := seenRevisionIDs[retirement.revisionID]; ok {
			return errInvalidDeploymentState
		}
		if _, ok := seenRetirementIDs[retirement.retirementID]; ok {
			return errInvalidDeploymentState
		}
		seenRevisionIDs[retirement.revisionID] = struct{}{}
		seenRetirementIDs[retirement.retirementID] = struct{}{}
	}
	return nil
}

func (r *deploymentRegistry) fenceLocked(state deploymentState) error {
	deployment := r.deployments[state.deploymentID]
	if deployment == nil {
		return nil
	}
	if deployment.controlGeneration != 0 && deployment.coordinates() != state.coordinates {
		return errDeploymentCoordinatesMismatch
	}
	if state.controlGeneration < deployment.controlGeneration {
		return errStaleDeploymentState
	}
	if state.controlGeneration == deployment.controlGeneration && deployment.controlGeneration != 0 &&
		(deployment.serving != state.serving || deployment.preparing != state.preparing) {
		return errStaleDeploymentState
	}
	return nil
}

func (r *deploymentRegistry) checkRevisionOwnerLocked(deploymentID, revisionID string) error {
	owner, ok := r.revisionOwners[revisionID]
	if !ok {
		return nil
	}
	if owner != deploymentID {
		return errRevisionOwnedByAnotherDeployment
	}
	if r.deployments[owner].revisions[revisionID].state == RevisionUnloading {
		return errRevisionUnloadInProgress
	}
	return nil
}

func desiredRevisionIDs(state deploymentState) map[string]struct{} {
	desired := make(map[string]struct{}, 2+len(state.retirements))
	for _, assignment := range []revisionAssignment{state.serving, state.preparing} {
		if assignment.revisionID != "" {
			desired[assignment.revisionID] = struct{}{}
		}
	}
	for _, retirement := range state.retirements {
		desired[retirement.revisionID] = struct{}{}
	}
	return desired
}

func (r *deploymentRegistry) adoptActiveLocked(deployment *deploymentEntry, state deploymentState) {
	for _, assignment := range []revisionAssignment{state.serving, state.preparing} {
		if assignment.revisionID == "" {
			continue
		}
		if deployment.revisions[assignment.revisionID] != nil {
			continue
		}
		deployment.revisions[assignment.revisionID] = &revisionEntry{state: RevisionPending}
		r.revisionOwners[assignment.revisionID] = state.deploymentID
	}
}

func commitDeploymentLocked(deployment *deploymentEntry, state deploymentState) {
	deployment.tenantID = state.coordinates.tenantID
	deployment.appID = state.coordinates.appID
	deployment.environmentID = state.coordinates.environmentID
	deployment.controlGeneration = state.controlGeneration
	deployment.serving = state.serving
	deployment.preparing = state.preparing
}

// A revision already held ready is listed too, marked prepared: its secrets have
// to be rebound to the new generation and its receipt re-reported.
func assignmentLoadsLocked(deployment *deploymentEntry, state deploymentState, now time.Time) []revisionLoad {
	loads := make([]revisionLoad, 0, 2)
	appendLoad := func(revisionID string, generation int64, preparing bool) {
		if revisionID == "" {
			return
		}
		revision := deployment.revisions[revisionID]
		if revision.awaitingLoadRetry(now) {
			return
		}
		loads = append(loads, revisionLoad{
			revision: enterpriseclient.AssignedRevisionRef{
				TenantID:      state.coordinates.tenantID,
				AppID:         state.coordinates.appID,
				EnvironmentID: state.coordinates.environmentID,
				DeploymentID:  state.deploymentID,
				RevisionID:    revisionID,
				Generation:    generation,
			},
			preparing: preparing,
			prepared:  revision.state == RevisionReady,
		})
	}
	appendLoad(state.serving.revisionID, state.serving.generation, false)
	appendLoad(state.preparing.revisionID, state.preparing.generation, true)
	return loads
}

func (r *deploymentRegistry) unassignDeploymentLocked(deploymentID string) []revisionUnload {
	deployment := r.deployments[deploymentID]
	deployment.serving = revisionAssignment{}
	deployment.preparing = revisionAssignment{}
	unloads := unloadUndesiredLocked(deploymentID, deployment, nil)
	if len(deployment.revisions) == 0 {
		delete(r.deployments, deploymentID)
	}
	return unloads
}

func unloadUndesiredLocked(
	deploymentID string,
	deployment *deploymentEntry,
	desired map[string]struct{},
) []revisionUnload {
	revisionIDs := make([]string, 0, len(deployment.revisions))
	for revisionID := range deployment.revisions {
		if _, ok := desired[revisionID]; !ok {
			revisionIDs = append(revisionIDs, revisionID)
		}
	}
	sort.Strings(revisionIDs)
	unloads := make([]revisionUnload, 0, len(revisionIDs))
	for _, revisionID := range revisionIDs {
		if unload, ok := unloadRevisionLocked(deploymentID, revisionID, deployment.revisions[revisionID]); ok {
			unloads = append(unloads, unload)
		}
	}
	return unloads
}

func unloadRevisionLocked(deploymentID, revisionID string, revision *revisionEntry) (revisionUnload, bool) {
	if revision.state == RevisionUnloading {
		return revisionUnload{}, false
	}
	revision.state = RevisionUnloading
	cancels := make([]context.CancelCauseFunc, 0, len(revision.runs))
	for _, run := range revision.runs {
		cancels = append(cancels, run.cancel)
	}
	quiesced := make(chan struct{})
	revision.quiesced = quiesced
	if len(revision.runs) == 0 {
		close(quiesced)
		revision.quiesced = nil
	}
	return revisionUnload{
		deploymentID: deploymentID,
		revisionID:   revisionID,
		cancels:      cancels,
		quiesced:     quiesced,
	}, true
}

func (r *deploymentRegistry) CompleteUnload(unload revisionUnload) {
	r.mu.Lock()
	defer r.mu.Unlock()
	deployment := r.deployments[unload.deploymentID]
	if deployment == nil {
		return
	}
	revision := deployment.revisions[unload.revisionID]
	if revision == nil || revision.state != RevisionUnloading {
		return
	}
	delete(deployment.revisions, unload.revisionID)
	delete(r.revisionOwners, unload.revisionID)
	if len(deployment.revisions) == 0 &&
		deployment.serving.revisionID == "" &&
		deployment.preparing.revisionID == "" {
		delete(r.deployments, unload.deploymentID)
	}
}
