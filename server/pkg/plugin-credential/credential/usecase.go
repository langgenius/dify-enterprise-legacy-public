package credential

import (
	"context"
	"log/slog"
)

// CommonUsecase provides common credential operations.
type CommonUsecase interface {
	Get(ctx context.Context, id string) (*Credential, error)
	List(ctx context.Context, selector Selector) ([]*Credential, error)
	ListWithGroupByPlugin(ctx context.Context, op ListOption) (*ListAllWithGroupByPluginResult, error)
	CountAll(ctx context.Context) (int, error)
	GetIsAllTenantCredentials(ctx context.Context) ([]*Credential, error)
	CheckCredentialNameExists(ctx context.Context, credential *Credential) (bool, error)
	Create(ctx context.Context, credential *Credential) (*Credential, error)
	Update(ctx context.Context, credential *Credential) error
	Delete(ctx context.Context, id string) error
}

type commonUsecase struct {
	repo   Repo
	logger *slog.Logger
}

// NewCommonUsecase creates a new CommonUsecase instance.
func NewCommonUsecase(repo Repo, logger *slog.Logger) CommonUsecase {
	return &commonUsecase{
		repo:   repo,
		logger: logger,
	}
}

func (u *commonUsecase) Get(ctx context.Context, id string) (*Credential, error) {
	return u.repo.Get(ctx, id)
}

func (u *commonUsecase) List(ctx context.Context, selector Selector) ([]*Credential, error) {
	return u.repo.ListAllWithoutPagination(ctx, selector)
}

func (u *commonUsecase) ListWithGroupByPlugin(ctx context.Context, op ListOption) (*ListAllWithGroupByPluginResult, error) {
	return u.repo.ListAllWithGroupByPlugin(ctx, op)
}

func (u *commonUsecase) CountAll(ctx context.Context) (int, error) {
	return u.repo.CountAll(ctx)
}

func (u *commonUsecase) GetIsAllTenantCredentials(ctx context.Context) ([]*Credential, error) {
	return u.repo.GetIsAllTenantCredentials(ctx)
}

func (u *commonUsecase) CheckCredentialNameExists(ctx context.Context, credential *Credential) (bool, error) {
	return u.repo.CheckCredentialNameExists(ctx, credential)
}

func (u *commonUsecase) Create(ctx context.Context, credential *Credential) (*Credential, error) {
	return u.repo.Create(ctx, credential)
}

func (u *commonUsecase) Update(ctx context.Context, credential *Credential) error {
	return u.repo.Update(ctx, credential)
}

func (u *commonUsecase) Delete(ctx context.Context, id string) error {
	return u.repo.Delete(ctx, id)
}
