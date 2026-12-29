package appmodelconfig

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
)

// CommonUsecase provides common app model config operations.
type CommonUsecase interface {
	Get(ctx context.Context, selector *dify.AppModelConfigSelector) (*dify.AppModelConfig, error)
	List(ctx context.Context, selector *dify.AppModelConfigSelector) ([]*dify.AppModelConfig, error)
	ListPaginated(ctx context.Context, selector *dify.AppModelConfigSelector, offset int, limit int) ([]*dify.AppModelConfig, error)
}

type commonUsecase struct {
	repo   Repo
	logger *slog.Logger
}

func NewCommonUsecase(repo Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, logger: logger}
}

func (uc *commonUsecase) Get(ctx context.Context, selector *dify.AppModelConfigSelector) (*dify.AppModelConfig, error) {
	return uc.repo.Get(ctx, selector)
}

func (uc *commonUsecase) List(ctx context.Context, selector *dify.AppModelConfigSelector) ([]*dify.AppModelConfig, error) {
	return uc.repo.ListWithoutPagination(ctx, selector)
}

func (uc *commonUsecase) ListPaginated(ctx context.Context, selector *dify.AppModelConfigSelector, offset int, limit int) ([]*dify.AppModelConfig, error) {
	return uc.repo.List(ctx, selector, offset, limit)
}
