package quota

import (
	"context"
	"log/slog"

	rg "github.com/langgenius/dify-enterprise/pkg/resource-group"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/invalidation"
)

// CommonUsecase provides business logic for token quota tracking.
type CommonUsecase interface {
	GetUsageByGroupID(ctx context.Context, groupID string) ([]*rg.TokenUsage, error)
	IncrementUsage(ctx context.Context, groupID string, appID string, delta int64) error
	ResetUsage(ctx context.Context, groupID string) error
}

type commonUsecase struct {
	repo        Repo
	invalidator invalidation.Invalidator
	logger      *slog.Logger
}

func NewCommonUsecase(repo Repo, invalidator invalidation.Invalidator, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, invalidator: invalidator, logger: logger}
}

func (uc *commonUsecase) GetUsageByGroupID(ctx context.Context, groupID string) ([]*rg.TokenUsage, error) {
	return uc.repo.GetByGroupID(ctx, groupID)
}

func (uc *commonUsecase) IncrementUsage(ctx context.Context, groupID string, appID string, delta int64) error {
	return uc.repo.UpsertDelta(ctx, groupID, appID, delta)
}

func (uc *commonUsecase) ResetUsage(ctx context.Context, groupID string) error {
	if err := uc.repo.ResetByGroupID(ctx, groupID); err != nil {
		return err
	}
	uc.invalidator.InvalidateGroups(ctx, []string{groupID})
	return nil
}
