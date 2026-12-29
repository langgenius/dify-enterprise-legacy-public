package apprunner

func (r *deploymentRegistry) revisionDebugState(deploymentID, revisionID string) (RevisionDebugState, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	deployment, ok := r.deployments[deploymentID]
	if !ok {
		return RevisionDebugState{}, false
	}
	revision, ok := deployment.revisions[revisionID]
	if !ok {
		return RevisionDebugState{}, false
	}
	return r.debugStateLocked(deploymentID, revisionID, deployment, revision), true
}

func (r *deploymentRegistry) debugStateLocked(
	deploymentID, revisionID string,
	deployment *deploymentEntry,
	revision *revisionEntry,
) RevisionDebugState {
	generation := int64(0)
	if deployment.serving.revisionID == revisionID {
		generation = deployment.serving.generation
	} else if deployment.preparing.revisionID == revisionID {
		generation = deployment.preparing.generation
	}
	state := RevisionDebugState{
		DeploymentID:  deploymentID,
		RevisionID:    revisionID,
		TenantID:      deployment.tenantID,
		AppID:         deployment.appID,
		EnvironmentID: deployment.environmentID,
		Generation:    generation,
		State:         revision.state,
	}
	if revision.prepared != nil {
		prepared := *revision.prepared
		state.Prepared = &prepared
	}
	if revision.failure != nil {
		failure := *revision.failure
		state.Failure = &failure
	}
	return state
}

func (r *deploymentRegistry) debugStates() []RevisionDebugState {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshots := make([]RevisionDebugState, 0, len(r.deployments))
	for _, deploymentID := range sortedKeys(r.deployments) {
		deployment := r.deployments[deploymentID]
		revisionID := selectedRevisionID(deployment)
		revision, ok := deployment.revisions[revisionID]
		if ok {
			snapshots = append(snapshots, r.debugStateLocked(deploymentID, revisionID, deployment, revision))
		}
	}
	return snapshots
}
