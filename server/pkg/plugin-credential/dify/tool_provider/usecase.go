package toolprovider

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
)

// CommonUsecase provides common tool provider credential operations.
type CommonUsecase interface {
	Get(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (*dify.BuiltinToolProvider, error)
	List(ctx context.Context, selector *dify.BuiltinToolProviderSelector) ([]*dify.BuiltinToolProvider, error)
	ListPaginated(ctx context.Context, selector *dify.BuiltinToolProviderSelector, offset int, limit int) ([]*dify.BuiltinToolProvider, error)
	Create(ctx context.Context, fields *dify.BuiltinToolProviderFields) (*dify.BuiltinToolProvider, error)
	Update(ctx context.Context, selector *dify.BuiltinToolProviderSelector, fields *dify.BuiltinToolProviderFields) error
	Delete(ctx context.Context, selector *dify.BuiltinToolProviderSelector) error
	Count(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (int, error)
	Exists(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (bool, error)
}

type commonUsecase struct {
	repo   Repo
	logger *slog.Logger
}

// NewCommonUsecase creates a new CommonUsecase instance.
func NewCommonUsecase(repo Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, logger: logger}
}

func (uc *commonUsecase) Get(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (*dify.BuiltinToolProvider, error) {
	return uc.repo.Get(ctx, selector)
}

func (uc *commonUsecase) List(ctx context.Context, selector *dify.BuiltinToolProviderSelector) ([]*dify.BuiltinToolProvider, error) {
	return uc.repo.ListWithoutPagination(ctx, selector)
}

func (uc *commonUsecase) ListPaginated(ctx context.Context, selector *dify.BuiltinToolProviderSelector, offset int, limit int) ([]*dify.BuiltinToolProvider, error) {
	return uc.repo.List(ctx, selector, offset, limit)
}

func (uc *commonUsecase) Create(ctx context.Context, fields *dify.BuiltinToolProviderFields) (*dify.BuiltinToolProvider, error) {
	return uc.repo.Create(ctx, fields)
}

func (uc *commonUsecase) Update(ctx context.Context, selector *dify.BuiltinToolProviderSelector, fields *dify.BuiltinToolProviderFields) error {
	return uc.repo.Update(ctx, selector, fields)
}

func (uc *commonUsecase) Delete(ctx context.Context, selector *dify.BuiltinToolProviderSelector) error {
	return uc.repo.Delete(ctx, selector)
}

func (uc *commonUsecase) Count(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (int, error) {
	return uc.repo.Count(ctx, selector)
}

func (uc *commonUsecase) Exists(ctx context.Context, selector *dify.BuiltinToolProviderSelector) (bool, error) {
	return uc.repo.Exists(ctx, selector)
}
