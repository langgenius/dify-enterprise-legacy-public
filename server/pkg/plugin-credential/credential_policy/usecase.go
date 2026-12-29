package credentialpolicy

import (
	"context"
	"log/slog"
)

// CommonUsecase provides common credential policy operations.
type CommonUsecase interface {
	Get(ctx context.Context, id string) (*Policy, error)
	Create(ctx context.Context, policy *Policy) error
	Update(ctx context.Context, policy *Policy) error
	Delete(ctx context.Context, id string) error
}

type commonUsecase struct {
	repo   Repo
	logger *slog.Logger
}

// NewCommonUsecase creates a new CommonUsecase instance.
func NewCommonUsecase(repo Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, logger: logger}
}

func (uc *commonUsecase) Get(ctx context.Context, id string) (*Policy, error) {
	return uc.repo.Get(ctx, id)
}

func (uc *commonUsecase) Create(ctx context.Context, policy *Policy) error {
	return uc.repo.Create(ctx, policy)
}

func (uc *commonUsecase) Update(ctx context.Context, policy *Policy) error {
	return uc.repo.Update(ctx, policy)
}

func (uc *commonUsecase) Delete(ctx context.Context, id string) error {
	return uc.repo.Delete(ctx, id)
}
