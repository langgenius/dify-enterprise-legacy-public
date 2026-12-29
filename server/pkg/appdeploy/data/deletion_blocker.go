package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entretirement "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/revisionretirement"
)

func (r *deploymentRepo) AppDeletionBlocked(ctx context.Context, tenantID, appID uuid.UUID) (bool, error) {
	return deletionBlocked(ctx, r.client, r.client.Deployment.Query().Where(
		entdeployment.TenantID(tenantID),
		entdeployment.AppID(appID),
	))
}

func (r *deploymentRepo) WorkspaceDeletionBlocked(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	return deletionBlocked(ctx, r.client, r.client.Deployment.Query().Where(entdeployment.TenantID(tenantID)))
}

func environmentDeletionBlocked(ctx context.Context, client *enterprise_ent.Client, environmentID uuid.UUID) (bool, error) {
	return deletionBlocked(ctx, client, client.Deployment.Query().Where(entdeployment.EnvironmentID(environmentID)))
}

func deletionBlocked(
	ctx context.Context,
	client *enterprise_ent.Client,
	deployments *enterprise_ent.DeploymentQuery,
) (bool, error) {
	active, err := deployments.Clone().Where(entdeployment.Or(
		entdeployment.ServingRevisionIDNotNil(),
		entdeployment.CandidateRevisionIDNotNil(),
	)).Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check active deployments before deletion: %w", err)
	}
	if active {
		return true, nil
	}
	deploymentIDs, err := deployments.IDs(ctx)
	if err != nil {
		return false, fmt.Errorf("list deployment ids for retirement deletion guard: %w", err)
	}
	if len(deploymentIDs) == 0 {
		return false, nil
	}
	active, err = client.RevisionRetirement.Query().Where(
		entretirement.DeploymentIDIn(deploymentIDs...),
		entretirement.StateEQ(appdeploy.RevisionRetirementStatePending),
	).Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("check active revision retirements before deletion: %w", err)
	}
	return active, nil
}
