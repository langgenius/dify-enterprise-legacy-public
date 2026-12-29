package biz

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type InstanceStateResolver struct {
	runners     RunnerRepo
	retirements RevisionRetirementRepo
	thresholds  InstanceStateThresholds
}

func NewInstanceStateResolver(
	runners RunnerRepo,
	retirements RevisionRetirementRepo,
	thresholds InstanceStateThresholds,
) *InstanceStateResolver {
	return &InstanceStateResolver{
		runners:     runners,
		retirements: retirements,
		thresholds:  thresholds,
	}
}

func (r *InstanceStateResolver) Resolve(
	ctx context.Context,
	states []DeploymentState,
	environments []*Environment,
) (map[uuid.UUID]appdeploy.InstanceState, error) {
	environmentsByID := make(map[uuid.UUID]*Environment, len(environments))
	for _, environment := range environments {
		environmentsByID[environment.ID] = environment
	}
	ownerIDs := make(map[RunnerOwnerType][]uuid.UUID, 2)
	owners := make(map[runnerOwner]struct{}, len(states))
	for _, state := range states {
		environment := environmentsByID[state.Deployment.EnvironmentID]
		if environment == nil {
			continue
		}
		owner := servingRunnerOwner(state.Deployment, environment)
		if _, ok := owners[owner]; ok {
			continue
		}
		owners[owner] = struct{}{}
		ownerIDs[owner.Type] = append(ownerIDs[owner.Type], owner.ID)
	}
	observations := make(map[runnerOwner]*runnerObservation, len(owners))
	if err := r.collectObservations(ctx, RunnerOwnerTypeEnvironment, ownerIDs[RunnerOwnerTypeEnvironment], observations); err != nil {
		return nil, err
	}
	if err := r.collectObservations(ctx, RunnerOwnerTypeDeployment, ownerIDs[RunnerOwnerTypeDeployment], observations); err != nil {
		return nil, err
	}
	deploymentIDs := make([]uuid.UUID, 0, len(states))
	for _, state := range states {
		deploymentIDs = append(deploymentIDs, state.Deployment.ID)
	}
	pendingDeploymentIDs, err := r.retirements.ListPendingDeploymentIDs(ctx, deploymentIDs)
	if err != nil {
		return nil, err
	}
	pendingRetirements := make(map[uuid.UUID]struct{}, len(pendingDeploymentIDs))
	for _, deploymentID := range pendingDeploymentIDs {
		pendingRetirements[deploymentID] = struct{}{}
	}
	now := timeNow()
	instanceStates := make(map[uuid.UUID]appdeploy.InstanceState, len(states))
	for _, state := range states {
		environment := environmentsByID[state.Deployment.EnvironmentID]
		if environment == nil {
			continue
		}
		_, retirementPending := pendingRetirements[state.Deployment.ID]
		projection := r.project(state, environment, observations, retirementPending, now)
		instanceStates[state.Deployment.ID] = projection.state()
	}
	return instanceStates, nil
}

func (r *InstanceStateResolver) collectObservations(
	ctx context.Context,
	ownerType RunnerOwnerType,
	ownerIDs []uuid.UUID,
	into map[runnerOwner]*runnerObservation,
) error {
	if len(ownerIDs) == 0 {
		return nil
	}
	runners, err := r.runners.ListByOwners(ctx, ownerType, ownerIDs)
	if err != nil {
		return err
	}
	for _, runner := range runners {
		into[runnerOwner{Type: runner.OwnerType, ID: runner.OwnerID}] = &runnerObservation{
			LastReconcileAt:           runner.LastConnectedAt,
			AppliedAssignmentRevision: runner.AppliedAssignmentRevision,
			AppliedRegressedAt:        runner.AppliedRegressedAt,
		}
	}
	return nil
}

type runnerOwner struct {
	Type RunnerOwnerType
	ID   uuid.UUID
}

func (r *InstanceStateResolver) project(
	state DeploymentState,
	environment *Environment,
	observations map[runnerOwner]*runnerObservation,
	retirementPending bool,
	now time.Time,
) instanceProjection {
	deployment := state.Deployment
	projection := instanceProjection{
		Control: DeploymentControlState{
			ServingRevisionID:   deployment.ServingRevisionID,
			CandidateRevisionID: deployment.CandidateRevisionID,
			Admission:           deployment.Admission,
			Generation:          deployment.Generation,
		},
		CandidateAction:           candidateDeploymentAction(state.Projection.Candidate),
		ActiveOperation:           state.LatestOperation,
		Runner:                    observations[servingRunnerOwner(deployment, environment)],
		RetirementPending:         retirementPending,
		ServingAssignmentRevision: deployment.ServingAssignmentRevision,
		Now:                       now,
		Thresholds:                r.thresholds,
	}
	if state.ServingRevision != nil {
		projection.ServingFinalizedAt = state.ServingRevision.FinalizedAt
	}
	if report := deployment.ServingReport; report != nil &&
		deployment.ServingRevisionID != nil &&
		report.RevisionID == *deployment.ServingRevisionID {
		projection.ServingReport = &runnerServingObservation{Residency: report.Residency}
	}
	return projection
}

func candidateDeploymentAction(candidate *RevisionProjection) deploymentAction {
	switch {
	case candidate == nil:
		return deploymentActionNone
	case candidate.HasTarget:
		return deploymentActionDeploy
	default:
		return deploymentActionUndeploy
	}
}

func servingRunnerOwner(deployment *Deployment, environment *Environment) runnerOwner {
	if environment.Mode == appdeploy.EnvironmentModeIsolated {
		return runnerOwner{Type: RunnerOwnerTypeDeployment, ID: deployment.ID}
	}
	return runnerOwner{Type: RunnerOwnerTypeEnvironment, ID: deployment.EnvironmentID}
}
