package loadbalancing

import (
	"context"

	"github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
)

type CommonUsecase interface {
	UpdateSnapshotByCredentialID(ctx context.Context, credentialID string, sourceType dify.CredentialSourceType, encryptedConfig, name string) (int, error)
	DeleteByCredentialIDs(ctx context.Context, credentialIDs []string, sourceType dify.CredentialSourceType) (int, error)
}

type commonUsecase struct {
	repo Repo
}

func NewCommonUsecase(repo Repo) CommonUsecase {
	return &commonUsecase{repo: repo}
}

func (uc *commonUsecase) UpdateSnapshotByCredentialID(ctx context.Context, credentialID string, sourceType dify.CredentialSourceType, encryptedConfig, name string) (int, error) {
	return uc.repo.UpdateSnapshotByCredentialID(ctx, credentialID, sourceType, encryptedConfig, name)
}

func (uc *commonUsecase) DeleteByCredentialIDs(ctx context.Context, credentialIDs []string, sourceType dify.CredentialSourceType) (int, error) {
	return uc.repo.DeleteByCredentialIDs(ctx, credentialIDs, sourceType)
}
