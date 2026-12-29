package providermodel

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
)

// CommonUsecase provides common provider model operations.
type CommonUsecase interface {
	Get(ctx context.Context, selector *dify.ProviderModelSelector) (*dify.ProviderModel, error)
	List(ctx context.Context, selector *dify.ProviderModelSelector) ([]*dify.ProviderModel, error)
	ListPaginated(ctx context.Context, selector *dify.ProviderModelSelector, offset int, limit int) ([]*dify.ProviderModel, error)
	Create(ctx context.Context, fields *dify.ProviderModelFields) (*dify.ProviderModel, error)
	Update(ctx context.Context, selector *dify.ProviderModelSelector, fields *dify.ProviderModelFields) error
	Delete(ctx context.Context, selector *dify.ProviderModelSelector) error
	Count(ctx context.Context, selector *dify.ProviderModelSelector) (int, error)
	Exists(ctx context.Context, selector *dify.ProviderModelSelector) (bool, error)
}

type commonUsecase struct {
	repo   Repo
	logger *slog.Logger
}

func NewCommonUsecase(repo Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, logger: logger}
}

func (uc *commonUsecase) Get(ctx context.Context, selector *dify.ProviderModelSelector) (*dify.ProviderModel, error) {
	return uc.repo.Get(ctx, selector)
}

func (uc *commonUsecase) List(ctx context.Context, selector *dify.ProviderModelSelector) ([]*dify.ProviderModel, error) {
	return uc.repo.ListWithoutPagination(ctx, selector)
}

func (uc *commonUsecase) ListPaginated(ctx context.Context, selector *dify.ProviderModelSelector, offset int, limit int) ([]*dify.ProviderModel, error) {
	return uc.repo.List(ctx, selector, offset, limit)
}

func (uc *commonUsecase) Create(ctx context.Context, fields *dify.ProviderModelFields) (*dify.ProviderModel, error) {
	return uc.repo.Create(ctx, fields)
}

func (uc *commonUsecase) Update(ctx context.Context, selector *dify.ProviderModelSelector, fields *dify.ProviderModelFields) error {
	return uc.repo.Update(ctx, selector, fields)
}

func (uc *commonUsecase) Delete(ctx context.Context, selector *dify.ProviderModelSelector) error {
	return uc.repo.Delete(ctx, selector)
}

func (uc *commonUsecase) Count(ctx context.Context, selector *dify.ProviderModelSelector) (int, error) {
	return uc.repo.Count(ctx, selector)
}

func (uc *commonUsecase) Exists(ctx context.Context, selector *dify.ProviderModelSelector) (bool, error) {
	return uc.repo.Exists(ctx, selector)
}
