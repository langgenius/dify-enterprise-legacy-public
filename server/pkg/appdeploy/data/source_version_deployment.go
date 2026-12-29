package data

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	entdeployment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deployment"
	entrevision "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/deploymentrevision"
	entenvironment "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environment"
)

func (r *deploymentRepo) ListServingBySourceVersions(
	ctx context.Context,
	tenantID, appID uuid.UUID,
	sourceVersionIDs []uuid.UUID,
) ([]biz.SourceVersionDeployment, error) {
	if tenantID == uuid.Nil || appID == uuid.Nil || len(sourceVersionIDs) == 0 {
		return nil, biz.ErrInvalidArgument
	}
	sourceVersionSet := make(map[uuid.UUID]struct{}, len(sourceVersionIDs))
	for _, id := range sourceVersionIDs {
		if id == uuid.Nil {
			return nil, biz.ErrInvalidArgument
		}
		sourceVersionSet[id] = struct{}{}
	}

	deployments, err := r.client.Deployment.Query().
		Where(
			entdeployment.TenantID(tenantID),
			entdeployment.AppID(appID),
			entdeployment.ServingRevisionIDNotNil(),
		).
		Select(entdeployment.FieldEnvironmentID, entdeployment.FieldServingRevisionID).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list serving deployments by app: %w", err)
	}
	if len(deployments) == 0 {
		return sourceVersionDeploymentResults(sourceVersionIDs, nil), nil
	}

	revisionIDs := make([]uuid.UUID, 0, len(deployments))
	for _, deployment := range deployments {
		revisionIDs = append(revisionIDs, *deployment.ServingRevisionID)
	}
	revisions, err := r.client.DeploymentRevision.Query().
		Where(
			entrevision.IDIn(revisionIDs...),
			entrevision.SourceVersionIDNotNil(),
			entrevision.KindIn(string(appdeploy.KindWorkflow), string(appdeploy.KindChatflow)),
		).
		Select(entrevision.FieldID, entrevision.FieldSourceVersionID).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list serving deployment revisions: %w", err)
	}
	sourceVersionByRevisionID := make(map[uuid.UUID]uuid.UUID, len(revisions))
	for _, revision := range revisions {
		if _, ok := sourceVersionSet[*revision.SourceVersionID]; ok {
			sourceVersionByRevisionID[revision.ID] = *revision.SourceVersionID
		}
	}
	if len(sourceVersionByRevisionID) == 0 {
		return sourceVersionDeploymentResults(sourceVersionIDs, nil), nil
	}

	type sourceEnvironment struct {
		sourceVersionID uuid.UUID
		environmentID   uuid.UUID
	}
	matched := make([]sourceEnvironment, 0, len(deployments))
	environmentIDs := make([]uuid.UUID, 0, len(deployments))
	seenEnvironmentIDs := make(map[uuid.UUID]struct{}, len(deployments))
	for _, deployment := range deployments {
		sourceVersionID, ok := sourceVersionByRevisionID[*deployment.ServingRevisionID]
		if !ok {
			continue
		}
		matched = append(matched, sourceEnvironment{sourceVersionID: sourceVersionID, environmentID: deployment.EnvironmentID})
		if _, ok := seenEnvironmentIDs[deployment.EnvironmentID]; !ok {
			seenEnvironmentIDs[deployment.EnvironmentID] = struct{}{}
			environmentIDs = append(environmentIDs, deployment.EnvironmentID)
		}
	}
	if len(environmentIDs) == 0 {
		return sourceVersionDeploymentResults(sourceVersionIDs, nil), nil
	}
	environments, err := r.client.Environment.Query().
		Where(entenvironment.IDIn(environmentIDs...)).
		Select(entenvironment.FieldID, entenvironment.FieldName).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list serving deployment environments: %w", err)
	}
	environmentByID := make(map[uuid.UUID]string, len(environments))
	for _, environment := range environments {
		environmentByID[environment.ID] = environment.Name
	}
	bySourceVersionID := make(map[uuid.UUID][]biz.SourceVersionDeploymentEnvironment, len(sourceVersionIDs))
	for _, item := range matched {
		name, ok := environmentByID[item.environmentID]
		if !ok {
			continue
		}
		bySourceVersionID[item.sourceVersionID] = append(bySourceVersionID[item.sourceVersionID], biz.SourceVersionDeploymentEnvironment{
			ID:   item.environmentID,
			Name: name,
		})
	}
	for _, environments := range bySourceVersionID {
		slices.SortFunc(environments, func(a, b biz.SourceVersionDeploymentEnvironment) int {
			return bytes.Compare(a.ID[:], b.ID[:])
		})
	}
	return sourceVersionDeploymentResults(sourceVersionIDs, bySourceVersionID), nil
}

func sourceVersionDeploymentResults(
	sourceVersionIDs []uuid.UUID,
	bySourceVersionID map[uuid.UUID][]biz.SourceVersionDeploymentEnvironment,
) []biz.SourceVersionDeployment {
	items := make([]biz.SourceVersionDeployment, 0, len(sourceVersionIDs))
	for _, sourceVersionID := range sourceVersionIDs {
		items = append(items, biz.SourceVersionDeployment{
			SourceVersionID: sourceVersionID,
			Environments:    bySourceVersionID[sourceVersionID],
		})
	}
	return items
}
