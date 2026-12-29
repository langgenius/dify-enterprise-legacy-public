package app

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/resource-group/membership"
)

// CommonUsecase provides app search with exclusion orchestration.
type CommonUsecase interface {
	Search(ctx context.Context, q SearchQuery) ([]*App, int32, error)
}

type commonUsecase struct {
	searchRepo     SearchRepo
	membershipRepo membership.Repo
	logger         *slog.Logger
}

func NewCommonUsecase(searchRepo SearchRepo, membershipRepo membership.Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{
		searchRepo:     searchRepo,
		membershipRepo: membershipRepo,
		logger:         logger,
	}
}

func (uc *commonUsecase) Search(ctx context.Context, q SearchQuery) ([]*App, int32, error) {
	var excludeIDs []string

	if q.ExcludeGroupID != "" {
		members, err := uc.membershipRepo.ListAllByGroupIDRaw(ctx, q.ExcludeGroupID, nil)
		if err != nil {
			if uc.logger != nil {
				uc.logger.Warn("failed to fetch excluded app IDs", "group_id", q.ExcludeGroupID, "error", err)
			}
			// non-fatal: proceed without exclusion
		} else {
			excludeIDs = make([]string, len(members))
			for i, m := range members {
				excludeIDs[i] = m.AppID
			}
		}
	}

	return uc.searchRepo.Search(ctx, q, excludeIDs)
}
