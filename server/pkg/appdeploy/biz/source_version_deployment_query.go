package biz

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/app"
)

// MaxSourceVersionDeploymentBatchSize matches the Dify workflow list page limit.
const MaxSourceVersionDeploymentBatchSize = 100

type SourceVersionDeploymentEnvironment struct {
	ID   uuid.UUID
	Name string
}

type SourceVersionDeployment struct {
	SourceVersionID uuid.UUID
	Environments    []SourceVersionDeploymentEnvironment
}

type SourceVersionDeploymentQueryUsecase struct {
	apps        app.DifyAppRepo
	deployments DeploymentRepo
}

func NewSourceVersionDeploymentQueryUsecase(apps app.DifyAppRepo, deployments DeploymentRepo) *SourceVersionDeploymentQueryUsecase {
	return &SourceVersionDeploymentQueryUsecase{apps: apps, deployments: deployments}
}

func (uc *SourceVersionDeploymentQueryUsecase) ListServingBySourceVersions(
	ctx context.Context,
	appID uuid.UUID,
	sourceVersionIDs []uuid.UUID,
) ([]SourceVersionDeployment, error) {
	if appID == uuid.Nil {
		return nil, ErrInvalidArgument
	}
	if err := validateSourceVersionIDs(sourceVersionIDs); err != nil {
		return nil, err
	}
	normalApp, err := uc.apps.GetNormalByID(ctx, appID)
	if errors.Is(err, app.ErrAppNotFound) {
		return nil, ErrAppNotFound
	}
	if err != nil {
		return nil, err
	}
	if _, err := deployableAppKind(normalApp.Mode); err != nil {
		return nil, err
	}
	return uc.deployments.ListServingBySourceVersions(ctx, normalApp.TenantID, appID, sourceVersionIDs)
}

func validateSourceVersionIDs(ids []uuid.UUID) error {
	for _, id := range ids {
		if id == uuid.Nil {
			return ErrInvalidArgument
		}
	}
	return nil
}
