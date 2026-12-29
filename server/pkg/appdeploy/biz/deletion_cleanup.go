package biz

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
)

type DeletionCleanupRepo interface {
	data.TransactionalRepository[DeletionCleanupTxRepo]
}

// DeletionCleanupTxRepo is available only inside a DeletionCleanupRepo transaction.
type DeletionCleanupTxRepo interface {
	DeleteByApp(ctx context.Context, tenantID, appID uuid.UUID) error
	DeleteByTenant(ctx context.Context, tenantID uuid.UUID) error
}

type DeletionCleanupUsecase struct {
	guard   *DeletionGuardUsecase
	repo    DeletionCleanupRepo
	apiKeys *APIKeyUsecase
}

func NewDeletionCleanupUsecase(guard *DeletionGuardUsecase, repo DeletionCleanupRepo, apiKeys *APIKeyUsecase) *DeletionCleanupUsecase {
	return &DeletionCleanupUsecase{guard: guard, repo: repo, apiKeys: apiKeys}
}

func (uc *DeletionCleanupUsecase) PrepareAppDeletion(ctx context.Context, tenantID, appID uuid.UUID) (bool, error) {
	canonical, err := uc.guard.CheckAppDeletable(ctx, appID)
	if err != nil {
		if errors.Is(err, ErrAppHasActiveDeployments) {
			return false, nil
		}
		return false, fmt.Errorf("prepare app deletion guard: %w", err)
	}
	// The guard derives the tenant from the app row while the cleanup below is
	// scoped by the caller's tenant id; without this check a mismatched pair
	// deletes nothing and still reports success.
	if canonical != uuid.Nil && canonical != tenantID {
		return false, fmt.Errorf("tenant %s does not own app %s: %w", tenantID, appID, ErrInvalidArgument)
	}
	if err := uc.apiKeys.InvalidateRoutesByApp(ctx, tenantID, appID); err != nil {
		return false, fmt.Errorf("prepare app deletion invalidate routes: %w", err)
	}
	if err := data.WithTx(ctx, uc.repo, func(ctx context.Context, txCleanup DeletionCleanupTxRepo) error {
		return txCleanup.DeleteByApp(ctx, tenantID, appID)
	}); err != nil {
		return false, fmt.Errorf("prepare app deletion delete owned data: %w", err)
	}
	return true, nil
}

func (uc *DeletionCleanupUsecase) PrepareWorkspaceDeletion(ctx context.Context, tenantID uuid.UUID) (bool, error) {
	if err := uc.guard.CheckWorkspaceDeletable(ctx, tenantID); err != nil {
		if errors.Is(err, ErrWorkspaceHasActiveDeployments) {
			return false, nil
		}
		return false, fmt.Errorf("prepare workspace deletion guard: %w", err)
	}
	if err := uc.apiKeys.InvalidateRoutesByTenant(ctx, tenantID); err != nil {
		return false, fmt.Errorf("prepare workspace deletion invalidate routes: %w", err)
	}
	if err := data.WithTx(ctx, uc.repo, func(ctx context.Context, txCleanup DeletionCleanupTxRepo) error {
		return txCleanup.DeleteByTenant(ctx, tenantID)
	}); err != nil {
		return false, fmt.Errorf("prepare workspace deletion delete owned data: %w", err)
	}
	return true, nil
}
