package biz

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/controltoken"
)

func (uc *RunnerControlUsecase) buildDesiredState(ctx context.Context, scope RunnerScope) (DesiredState, error) {
	// Re-read after the receipts landed: the desired state must reflect them,
	// never the environment observed on entry.
	environment, err := uc.environments.Get(ctx, scope.EnvironmentID)
	if err != nil {
		return DesiredState{}, err
	}
	if !environmentAcceptsRuntime(environment) {
		return NewDesiredDrain(), nil
	}

	var deployments []*Deployment
	if scope.Isolated() {
		deployments, err = uc.isolatedDeployment(ctx, scope)
	} else {
		deployments, err = uc.deployments.ListByEnvironment(ctx, scope.EnvironmentID)
	}
	if err != nil {
		return DesiredState{}, err
	}

	deploymentIDs := make([]uuid.UUID, len(deployments))
	revisionIDs := make([]uuid.UUID, 0, len(deployments)*2)
	for i, deployment := range deployments {
		deploymentIDs[i] = deployment.ID
		if deployment.ServingRevisionID != nil {
			revisionIDs = append(revisionIDs, *deployment.ServingRevisionID)
		}
		if deployment.CandidateRevisionID != nil {
			revisionIDs = append(revisionIDs, *deployment.CandidateRevisionID)
		}
	}
	retirements, err := uc.retirements.ListByDeploymentIDs(ctx, scope.EnvironmentID, deploymentIDs)
	if err != nil {
		return DesiredState{}, err
	}
	retirementsByDeployment := make(map[uuid.UUID][]*RevisionRetirement, len(deployments))
	for _, retirement := range retirements {
		if retirement.NeedsAssignment() {
			retirementsByDeployment[retirement.DeploymentID] = append(
				retirementsByDeployment[retirement.DeploymentID],
				retirement,
			)
		}
	}
	revisions, err := uc.revisions.ListByIDs(ctx, revisionIDs)
	if err != nil {
		return DesiredState{}, err
	}
	revisionByID := make(map[uuid.UUID]*DeploymentRevision, len(revisions))
	for _, revision := range revisions {
		revisionByID[revision.ID] = revision
	}

	assignments := make([]DeploymentAssignment, 0, len(deployments))
	for _, deployment := range deployments {
		var serving *DeploymentRevision
		if deployment.ServingRevisionID != nil {
			serving = revisionByID[*deployment.ServingRevisionID]
			if serving == nil {
				return DesiredState{}, ErrRevisionNotFound
			}
			if serving.DeploymentID != deployment.ID || serving.ServingAssignmentGeneration <= 0 {
				return DesiredState{}, ErrDeploymentConflict
			}
		}
		var candidate *DeploymentRevision
		if deployment.CandidateRevisionID != nil {
			var ok bool
			candidate, ok = revisionByID[*deployment.CandidateRevisionID]
			if !ok {
				return DesiredState{}, ErrRevisionNotFound
			}
			if candidate.DeploymentID != deployment.ID {
				return DesiredState{}, ErrDeploymentConflict
			}
		}
		assignment, ok := deploymentAssignmentForRuntime(
			deployment,
			serving,
			candidate,
			retirementsByDeployment[deployment.ID],
		)
		if ok {
			assignments = append(assignments, assignment)
		}
	}
	return NewDesiredAssignments(DesiredAssignments{
		AssignmentRevision: environment.AssignmentRevision,
		Deployments:        assignments,
	}), nil
}

// isolatedDeployment answers with the single deployment an isolated runner
// carries. A row that is gone or has left this environment is absent, not a
// scope error: the runner drains instead of failing its reconcile.
func (uc *RunnerControlUsecase) isolatedDeployment(ctx context.Context, scope RunnerScope) ([]*Deployment, error) {
	deployment, err := uc.deployments.Get(ctx, scope.DeploymentID)
	if errors.Is(err, ErrDeploymentNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if deployment.EnvironmentID != scope.EnvironmentID {
		return nil, nil
	}
	if deployment.TenantID != scope.TenantID {
		return nil, controltoken.ErrInvalidControlTokenScope
	}
	return []*Deployment{deployment}, nil
}

func deploymentAssignmentForRuntime(
	deployment *Deployment,
	serving *DeploymentRevision,
	candidate *DeploymentRevision,
	retirements []*RevisionRetirement,
) (DeploymentAssignment, bool) {
	result := DeploymentAssignment{
		TenantID:          deployment.TenantID,
		AppID:             deployment.AppID,
		EnvironmentID:     deployment.EnvironmentID,
		DeploymentID:      deployment.ID,
		ControlGeneration: deployment.Generation,
	}
	if serving != nil {
		result.Serving = &RevisionAssignment{
			RevisionID: serving.ID,
			Generation: serving.ServingAssignmentGeneration,
		}
	}
	if candidate != nil && !candidate.IsUndeploy() && candidate.Status == appdeploy.RevisionStatusPreparing {
		result.Preparing = &RevisionAssignment{
			RevisionID: candidate.ID,
			Generation: deployment.Generation,
		}
	}
	for _, retirement := range retirements {
		result.Retirements = append(result.Retirements, RuntimeRetirement{
			RetirementID:         retirement.ID,
			RevisionID:           retirement.RevisionID,
			AssignmentGeneration: retirement.AssignmentGeneration,
		})
	}
	if result.Serving == nil &&
		result.Preparing == nil &&
		len(result.Retirements) == 0 {
		return DeploymentAssignment{}, false
	}
	return result, true
}
