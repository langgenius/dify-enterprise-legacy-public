package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
	entrunner "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/runner"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
)

func (r *deploymentRepo) ActiveIsolatedTargets(ctx context.Context, environmentID uuid.UUID) ([]biz.IsolatedDeploymentTarget, error) {
	rows, err := r.client.Deployment.Query().
		Where(entdeployment.EnvironmentID(environmentID)).
		Order(enterprise_ent.Asc(entdeployment.FieldCreatedAt), enterprise_ent.Asc(entdeployment.FieldID)).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list isolated deployments: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	retiring, err := r.retiringDeploymentIDs(ctx, rows)
	if err != nil {
		return nil, err
	}
	active := make([]*biz.Deployment, 0, len(rows))
	deploymentIDs := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		deployment := toDeployment(row)
		if _, pending := retiring[deployment.ID]; !pending && !deployment.OccupiesPool() {
			continue
		}
		active = append(active, deployment)
		deploymentIDs = append(deploymentIDs, deployment.ID)
	}
	if len(active) == 0 {
		return nil, nil
	}

	runners, err := r.client.Runner.Query().
		Where(
			entrunner.OwnerTypeEQ(entrunner.OwnerTypeDeployment),
			entrunner.OwnerIDIn(deploymentIDs...),
			entrunner.EnvironmentID(environmentID),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active isolated app-runners: %w", err)
	}
	runnerByDeployment := make(map[uuid.UUID]uuid.UUID, len(runners))
	for _, runner := range runners {
		runnerByDeployment[runner.OwnerID] = runner.ID
	}

	targets := make([]biz.IsolatedDeploymentTarget, 0, len(active))
	for _, deployment := range active {
		targets = append(targets, biz.IsolatedDeploymentTarget{
			RunnerID:     runnerByDeployment[deployment.ID],
			TenantID:     deployment.TenantID,
			DeploymentID: deployment.ID,
			AppID:        deployment.AppID,
			IsolatedCPU:  deployment.IsolatedCPU,
			MaxMemoryMiB: ptr.Clone(deployment.MaxMemoryMiB),
		})
	}
	return targets, nil
}

func (r *deploymentRepo) retiringDeploymentIDs(
	ctx context.Context,
	deployments []*enterprise_ent.Deployment,
) (map[uuid.UUID]struct{}, error) {
	deploymentIDs := make([]uuid.UUID, 0, len(deployments))
	for _, deployment := range deployments {
		deploymentIDs = append(deploymentIDs, deployment.ID)
	}
	rows, err := r.client.RevisionRetirement.Query().
		Where(
			entretirement.DeploymentIDIn(deploymentIDs...),
			entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
		).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list isolated revision retirements: %w", err)
	}
	retiring := make(map[uuid.UUID]struct{}, len(rows))
	for _, row := range rows {
		retiring[row.DeploymentID] = struct{}{}
	}
	return retiring, nil
}
