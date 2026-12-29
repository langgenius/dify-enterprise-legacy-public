package data

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difyapp"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenant"
)

func (r *deploymentRepo) Names(
	ctx context.Context,
	workspaceIDs, appIDs []uuid.UUID,
) (biz.EnvironmentDeploymentNames, error) {
	names := biz.EnvironmentDeploymentNames{
		WorkspaceByID: make(map[uuid.UUID]string),
		AppByID:       make(map[uuid.UUID]string),
	}
	if uniqueWorkspaceIDs := uniqueUUIDs(workspaceIDs); len(uniqueWorkspaceIDs) > 0 {
		rows, err := r.difyClient.Tenant.Query().
			Where(tenant.IDIn(uniqueWorkspaceIDs...)).
			Select(tenant.FieldID, tenant.FieldName).
			All(ctx)
		if err != nil {
			return biz.EnvironmentDeploymentNames{}, fmt.Errorf("read deployment workspace names: %w", err)
		}
		for _, row := range rows {
			names.WorkspaceByID[row.ID] = row.Name
		}
	}
	if uniqueAppIDs := uniqueUUIDs(appIDs); len(uniqueAppIDs) > 0 {
		rows, err := r.difyClient.DifyApp.Query().
			Where(difyapp.IDIn(uniqueAppIDs...)).
			Select(difyapp.FieldID, difyapp.FieldName).
			All(ctx)
		if err != nil {
			return biz.EnvironmentDeploymentNames{}, fmt.Errorf("read deployment app names: %w", err)
		}
		for _, row := range rows {
			names.AppByID[row.ID] = row.Name
		}
	}
	return names, nil
}
