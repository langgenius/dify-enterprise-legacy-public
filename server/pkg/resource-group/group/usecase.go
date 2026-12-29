package group

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
)

type CommonUsecase interface {
	Get(ctx context.Context, id string) (*rg.ResourceGroup, error)
	Create(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error)
	Update(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error)
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, op ListOption) ([]*rg.ResourceGroup, *Pagination, error)
}

type commonUsecase struct {
	repo           Repo
	membershipRepo membership.Repo
	invalidator    invalidation.Invalidator
	logger         *slog.Logger
}

func NewCommonUsecase(repo Repo, membershipRepo membership.Repo, invalidator invalidation.Invalidator, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, membershipRepo: membershipRepo, invalidator: invalidator, logger: logger}
}

func (uc *commonUsecase) Get(ctx context.Context, id string) (*rg.ResourceGroup, error) {
	return uc.repo.Get(ctx, id)
}

func (uc *commonUsecase) Create(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	existing, err := uc.repo.FindByName(ctx, g.Name)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, rg.ErrDuplicateName
	}
	return uc.repo.Create(ctx, g)
}

func (uc *commonUsecase) Update(ctx context.Context, g *rg.ResourceGroup) (*rg.ResourceGroup, error) {
	existing, err := uc.repo.FindByName(ctx, g.Name)
	if err != nil {
		return nil, err
	}
	if existing != nil && existing.ID != g.ID {
		return nil, rg.ErrDuplicateName
	}
	previous, err := uc.repo.Get(ctx, g.ID)
	if err != nil {
		return nil, err
	}
	updated, err := uc.repo.Update(ctx, g)
	if err != nil {
		return nil, err
	}
	if err := uc.repo.ReconcileTokenLimitReachedAt(ctx, updated.ID); err != nil {
		if rollbackErr := uc.restorePreviousGroup(ctx, previous); rollbackErr != nil {
			uc.invalidateGroup(g.ID)
			return nil, fmt.Errorf("reconcile token limit reached at: %w; rollback failed: %w", err, rollbackErr)
		}
		uc.invalidateGroup(g.ID)
		return nil, err
	}
	updated, err = uc.repo.Get(ctx, updated.ID)
	if err != nil {
		uc.invalidateGroup(g.ID)
		return nil, err
	}
	uc.invalidateGroup(g.ID)
	return updated, nil
}

func (uc *commonUsecase) invalidateGroup(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	uc.invalidator.InvalidateGroups(ctx, []string{id})
}

func (uc *commonUsecase) restorePreviousGroup(ctx context.Context, previous *rg.ResourceGroup) error {
	if previous == nil {
		return nil
	}
	if _, err := uc.repo.Update(ctx, previous); err != nil {
		return err
	}
	return uc.repo.ReconcileTokenLimitReachedAt(ctx, previous.ID)
}

func (uc *commonUsecase) Delete(ctx context.Context, id string) error {
	appIDs := uc.listGroupAppIDs(ctx, id)
	if err := uc.repo.Delete(ctx, id); err != nil {
		return err
	}
	uc.invalidator.InvalidateAppMemberships(ctx, appIDs)
	uc.invalidator.InvalidateGroups(ctx, []string{id})
	return nil
}

func (uc *commonUsecase) List(ctx context.Context, op ListOption) ([]*rg.ResourceGroup, *Pagination, error) {
	return uc.repo.List(ctx, op)
}

func (uc *commonUsecase) listGroupAppIDs(ctx context.Context, groupID string) []string {
	if uc.membershipRepo == nil {
		return nil
	}
	apps, err := uc.membershipRepo.ListAllByGroupIDRaw(ctx, groupID, nil)
	if err != nil {
		uc.logger.Warn("failed to list group apps for cache invalidation", "group_id", groupID, "error", err)
		return nil
	}
	appIDs := make([]string, 0, len(apps))
	for _, app := range apps {
		appIDs = append(appIDs, app.AppID)
	}
	return appIDs
}
