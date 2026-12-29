package allocation

import (
	"context"
	"log/slog"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
)

// CommonUsecase provides common credential-tenant join operations.
type CommonUsecase interface {
	Get(ctx context.Context, id string) (*TenantJoin, error)
	GetByCredentialId(ctx context.Context, credentialId string) ([]*TenantJoin, error)
	List(ctx context.Context, selector *Selector) ([]*TenantJoin, error)
	ListPaginated(ctx context.Context, op ListOption) ([]*TenantJoin, error)
	ListWithoutPagination(ctx context.Context, selector Selector) ([]*TenantJoin, error)
	ListByIDs(ctx context.Context, ids []string) ([]*TenantJoin, error)
	ListByCredentialIDsAndTenantIDs(ctx context.Context, credentialIDs []string, tenantIDs []string) ([]*TenantJoin, error)
	ListByCredentialTypeAndTenantId(ctx context.Context, credentialType v1.CredentialType, tenantId string) ([]*TenantJoin, error)
	CountAll(ctx context.Context) (int, error)
	Create(ctx context.Context, join *TenantJoin) (*TenantJoin, error)
	Update(ctx context.Context, join *TenantJoin) error
	Delete(ctx context.Context, id string) error
	BatchCreate(ctx context.Context, joins []*TenantJoin) ([]*TenantJoin, error)
	BatchDelete(ctx context.Context, ids []string) error
	BatchUpdateDifyCredentialIds(ctx context.Context, idMap map[string]string) error
	UpdateDifyCredentialId(ctx context.Context, id string, difyCredentialId string) error
	CheckExists(ctx context.Context, join *TenantJoin) (bool, error)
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

func (u *commonUsecase) Get(ctx context.Context, id string) (*TenantJoin, error) {
	return u.repo.Get(ctx, id)
}

func (u *commonUsecase) GetByCredentialId(ctx context.Context, credentialId string) ([]*TenantJoin, error) {
	return u.repo.GetByCredentialId(ctx, credentialId)
}

func (u *commonUsecase) List(ctx context.Context, selector *Selector) ([]*TenantJoin, error) {
	return u.repo.ListAll(ctx, selector)
}

func (u *commonUsecase) ListPaginated(ctx context.Context, op ListOption) ([]*TenantJoin, error) {
	return u.repo.ListPaginated(ctx, op)
}

func (u *commonUsecase) ListWithoutPagination(ctx context.Context, selector Selector) ([]*TenantJoin, error) {
	return u.repo.ListWithoutPagination(ctx, selector)
}

func (u *commonUsecase) ListByIDs(ctx context.Context, ids []string) ([]*TenantJoin, error) {
	return u.repo.ListByIDs(ctx, ids)
}

func (u *commonUsecase) ListByCredentialIDsAndTenantIDs(ctx context.Context, credentialIDs []string, tenantIDs []string) ([]*TenantJoin, error) {
	return u.repo.ListByCredentialIDsAndTenantIDs(ctx, credentialIDs, tenantIDs)
}

func (u *commonUsecase) ListByCredentialTypeAndTenantId(ctx context.Context, credentialType v1.CredentialType, tenantId string) ([]*TenantJoin, error) {
	return u.repo.ListAllByCredentialTypeAndTenantId(ctx, credentialType, tenantId)
}

func (u *commonUsecase) CountAll(ctx context.Context) (int, error) {
	return u.repo.CountAll(ctx)
}

func (u *commonUsecase) Create(ctx context.Context, join *TenantJoin) (*TenantJoin, error) {
	return u.repo.Create(ctx, join)
}

func (u *commonUsecase) Update(ctx context.Context, join *TenantJoin) error {
	return u.repo.Update(ctx, join)
}

func (u *commonUsecase) Delete(ctx context.Context, id string) error {
	return u.repo.Delete(ctx, id)
}

func (u *commonUsecase) BatchCreate(ctx context.Context, joins []*TenantJoin) ([]*TenantJoin, error) {
	return u.repo.BatchCreate(ctx, joins)
}

func (u *commonUsecase) BatchDelete(ctx context.Context, ids []string) error {
	return u.repo.BatchDelete(ctx, ids)
}

func (u *commonUsecase) BatchUpdateDifyCredentialIds(ctx context.Context, idMap map[string]string) error {
	return u.repo.BatchUpdateDifyCredentialIds(ctx, idMap)
}

func (u *commonUsecase) UpdateDifyCredentialId(ctx context.Context, id string, difyCredentialId string) error {
	return u.repo.UpdateDifyCredentialId(ctx, id, difyCredentialId)
}

func (u *commonUsecase) CheckExists(ctx context.Context, join *TenantJoin) (bool, error) {
	return u.repo.CheckExists(ctx, join)
}
