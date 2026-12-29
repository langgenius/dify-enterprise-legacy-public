package biz

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/app"
)

type DeletionGuardUsecase struct {
	apps        app.DifyAppRepo
	deployments DeploymentRepo
	revisions   DeploymentRevisionRepo
}

func NewDeletionGuardUsecase(apps app.DifyAppRepo, deployments DeploymentRepo, revisions DeploymentRevisionRepo) *DeletionGuardUsecase {
	return &DeletionGuardUsecase{apps: apps, deployments: deployments, revisions: revisions}
}

func (uc *DeletionGuardUsecase) CheckSourceVersionDeletable(ctx context.Context, appID, sourceVersionID uuid.UUID) error {
	if appID == uuid.Nil || sourceVersionID == uuid.Nil {
		return ErrInvalidArgument
	}
	tenantID, err := uc.appTenant(ctx, appID)
	if errors.Is(err, ErrAppNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	active, err := uc.revisions.SourceVersionActive(ctx, tenantID, appID, sourceVersionID)
	if err != nil {
		return err
	}
	if active {
		return ErrSourceVersionInUse
	}
	return nil
}

// CheckAppDeletable answers with the canonical tenant it had to resolve anyway,
// so a caller that must scope its own cleanup by tenant does not read the app
// row a second time. A missing app yields uuid.Nil and no error.
func (uc *DeletionGuardUsecase) CheckAppDeletable(ctx context.Context, appID uuid.UUID) (uuid.UUID, error) {
	if appID == uuid.Nil {
		return uuid.Nil, ErrInvalidArgument
	}
	tenantID, err := uc.appTenant(ctx, appID)
	if errors.Is(err, ErrAppNotFound) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, err
	}
	blocked, err := uc.deployments.AppDeletionBlocked(ctx, tenantID, appID)
	if err != nil {
		return uuid.Nil, err
	}
	if blocked {
		return uuid.Nil, ErrAppHasActiveDeployments
	}
	return tenantID, nil
}

func (uc *DeletionGuardUsecase) CheckWorkspaceDeletable(ctx context.Context, tenantID uuid.UUID) error {
	if tenantID == uuid.Nil {
		return ErrInvalidArgument
	}
	blocked, err := uc.deployments.WorkspaceDeletionBlocked(ctx, tenantID)
	if err != nil {
		return err
	}
	if blocked {
		return ErrWorkspaceHasActiveDeployments
	}
	return nil
}

// appTenant resolves the owning tenant from the canonical Dify app row instead
// of trusting a caller-supplied tenant id. An app that is already gone has no
// deployments to guard, so callers treat ErrAppNotFound as "nothing blocks
// deletion" and let Dify answer with its own 404.
func (uc *DeletionGuardUsecase) appTenant(ctx context.Context, appID uuid.UUID) (uuid.UUID, error) {
	normalApp, err := uc.apps.GetNormalByID(ctx, appID)
	if errors.Is(err, app.ErrAppNotFound) {
		return uuid.Nil, ErrAppNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return normalApp.TenantID, nil
}
