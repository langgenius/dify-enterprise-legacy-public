package apprunner

type retirementState struct {
	retirementID         string
	revisionID           string
	assignmentGeneration int64
}

func (r *deploymentRegistry) applyRetirementsLocked(
	deployment *deploymentEntry,
	state deploymentState,
) []revisionUnload {
	unloads := make([]revisionUnload, 0, len(state.retirements))
	for _, retirement := range state.retirements {
		revision := deployment.revisions[retirement.revisionID]
		if revision == nil {
			continue
		}
		if unload, ok := unloadRevisionLocked(state.deploymentID, retirement.revisionID, revision); ok {
			unload.retirementID = retirement.retirementID
			unloads = append(unloads, unload)
		}
	}
	return unloads
}

func (r *deploymentRegistry) hasInflightRuns(deploymentID string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	deployment := r.deployments[deploymentID]
	if deployment == nil {
		return false
	}
	for _, revision := range deployment.revisions {
		if len(revision.runs) > 0 {
			return true
		}
	}
	return false
}
