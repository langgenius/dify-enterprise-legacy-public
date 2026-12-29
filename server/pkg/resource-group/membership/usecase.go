package membership

import (
	"context"
	"fmt"
	"log/slog"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
)

type CommonUsecase interface {
	AddApps(ctx context.Context, groupID string, appIDs []string) error
	RemoveApp(ctx context.Context, groupID string, appID string) error
	// RemoveAllApps removes all apps from a group. Used for cascade delete.
	RemoveAllApps(ctx context.Context, groupID string) error
	ListApps(ctx context.Context, groupID string, op ListOption) ([]*rg.ResourceGroupApp, *Pagination, error)
	GetAppGroupMapping(ctx context.Context) (map[string][]string, error)
	SearchAvailableApps(ctx context.Context, excludeGroupID, query, workspaceName string, page, limit int32) ([]*rg.ResourceGroupApp, int64, error)
}

type commonUsecase struct {
	repo        Repo
	quotaRepo   QuotaUsageRepo
	invalidator invalidation.Invalidator
	logger      *slog.Logger
}

type QuotaUsageRepo interface {
	DeleteByGroupID(ctx context.Context, groupID string) error
	DeleteByGroupAndApp(ctx context.Context, groupID string, appID string) error
}

func NewCommonUsecase(repo Repo, quotaRepo QuotaUsageRepo, invalidator invalidation.Invalidator, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, quotaRepo: quotaRepo, invalidator: invalidator, logger: logger}
}

func (uc *commonUsecase) AddApps(ctx context.Context, groupID string, appIDs []string) error {
	if err := uc.repo.Add(ctx, groupID, appIDs); err != nil {
		return err
	}
	uc.invalidator.InvalidateAppMemberships(ctx, appIDs)
	return nil
}

func (uc *commonUsecase) RemoveApp(ctx context.Context, groupID string, appID string) error {
	app, err := uc.getMembership(ctx, groupID, appID)
	if err != nil {
		return err
	}
	if err := uc.repo.Remove(ctx, groupID, appID); err != nil {
		return err
	}
	defer uc.invalidator.InvalidateAppMemberships(ctx, []string{appID})
	if uc.quotaRepo != nil {
		if err := uc.quotaRepo.DeleteByGroupAndApp(ctx, groupID, appID); err != nil {
			if app == nil {
				return err
			}
			if rollbackErr := uc.repo.Restore(ctx, []*rg.ResourceGroupApp{app}); rollbackErr != nil {
				return fmt.Errorf("delete group app token usage: %w; rollback failed: %w", err, rollbackErr)
			}
			return err
		}
	}
	return nil
}

func (uc *commonUsecase) RemoveAllApps(ctx context.Context, groupID string) error {
	apps, err := uc.repo.ListAllByGroupIDRaw(ctx, groupID, nil)
	if err != nil {
		uc.logger.Warn("failed to list group apps for cache invalidation", "group_id", groupID, "error", err)
	}
	if err := uc.repo.DeleteByGroupID(ctx, groupID); err != nil {
		return err
	}
	appIDs := make([]string, 0, len(apps))
	for _, app := range apps {
		appIDs = append(appIDs, app.AppID)
	}
	defer uc.invalidator.InvalidateAppMemberships(ctx, appIDs)
	if uc.quotaRepo != nil {
		if err := uc.quotaRepo.DeleteByGroupID(ctx, groupID); err != nil {
			if rollbackErr := uc.repo.Restore(ctx, apps); rollbackErr != nil {
				return fmt.Errorf("delete group token usage: %w; rollback failed: %w", err, rollbackErr)
			}
			return err
		}
	}
	return nil
}

func (uc *commonUsecase) ListApps(ctx context.Context, groupID string, op ListOption) ([]*rg.ResourceGroupApp, *Pagination, error) {
	return uc.repo.ListByGroupID(ctx, groupID, op)
}

func (uc *commonUsecase) GetAppGroupMapping(ctx context.Context) (map[string][]string, error) {
	return uc.repo.ListAll(ctx)
}

func (uc *commonUsecase) SearchAvailableApps(ctx context.Context, excludeGroupID, query, workspaceName string, page, limit int32) ([]*rg.ResourceGroupApp, int64, error) {
	return uc.repo.SearchAvailableApps(ctx, excludeGroupID, query, workspaceName, page, limit)
}

func (uc *commonUsecase) getMembership(ctx context.Context, groupID string, appID string) (*rg.ResourceGroupApp, error) {
	apps, err := uc.repo.ListAllByGroupIDRaw(ctx, groupID, nil)
	if err != nil {
		return nil, err
	}
	for _, app := range apps {
		if app.AppID == appID {
			return app, nil
		}
	}
	return nil, nil
}
