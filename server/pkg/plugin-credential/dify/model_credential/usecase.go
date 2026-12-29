package modelcredential

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
)

// CommonUsecase provides common model credential operations.
type CommonUsecase interface {
	Get(ctx context.Context, selector *dify.ProviderCredentialSelector) (*dify.ProviderCredential, error)
	List(ctx context.Context, selector *dify.ProviderCredentialSelector) ([]*dify.ProviderCredential, error)
	ListPaginated(ctx context.Context, selector *dify.ProviderCredentialSelector, offset int, limit int) ([]*dify.ProviderCredential, error)
	Create(ctx context.Context, fields *dify.ProviderCredentialFields) (*dify.ProviderCredential, error)
	Update(ctx context.Context, selector *dify.ProviderCredentialSelector, fields *dify.ProviderCredentialFields) error
	Delete(ctx context.Context, selector *dify.ProviderCredentialSelector) error
	Count(ctx context.Context, selector *dify.ProviderCredentialSelector) (int, error)
	Exists(ctx context.Context, selector *dify.ProviderCredentialSelector) (bool, error)
}

type commonUsecase struct {
	repo   Repo
	logger *slog.Logger
}

func NewCommonUsecase(repo Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{repo: repo, logger: logger}
}

func (uc *commonUsecase) Get(ctx context.Context, selector *dify.ProviderCredentialSelector) (*dify.ProviderCredential, error) {
	return uc.repo.Get(ctx, selector)
}

func (uc *commonUsecase) List(ctx context.Context, selector *dify.ProviderCredentialSelector) ([]*dify.ProviderCredential, error) {
	return uc.repo.ListWithoutPagination(ctx, selector)
}

func (uc *commonUsecase) ListPaginated(ctx context.Context, selector *dify.ProviderCredentialSelector, offset int, limit int) ([]*dify.ProviderCredential, error) {
	return uc.repo.List(ctx, selector, offset, limit)
}

func (uc *commonUsecase) Create(ctx context.Context, fields *dify.ProviderCredentialFields) (*dify.ProviderCredential, error) {
	return uc.repo.Create(ctx, fields)
}

func (uc *commonUsecase) Update(ctx context.Context, selector *dify.ProviderCredentialSelector, fields *dify.ProviderCredentialFields) error {
	return uc.repo.Update(ctx, selector, fields)
}

func (uc *commonUsecase) Delete(ctx context.Context, selector *dify.ProviderCredentialSelector) error {
	return uc.repo.Delete(ctx, selector)
}

func (uc *commonUsecase) Count(ctx context.Context, selector *dify.ProviderCredentialSelector) (int, error) {
	return uc.repo.Count(ctx, selector)
}

func (uc *commonUsecase) Exists(ctx context.Context, selector *dify.ProviderCredentialSelector) (bool, error) {
	return uc.repo.Exists(ctx, selector)
}
