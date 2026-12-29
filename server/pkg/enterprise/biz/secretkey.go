package biz

import (
	"log/slog"

	"context"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/util/secretkey"

)

type SecretKey struct {
	ID              string
	Name            string
	SecretKey       string
	HashedSecretKey string
	MaskedSecretKey string
	CreatedAt       time.Time
	LastActiveAt    time.Time
}

type SecretKeyList struct {
	Items []*SecretKey
}

type SecretKeyRepo interface {
	Create(ctx context.Context, secretKey *SecretKey) (*SecretKey, error)
	Delete(ctx context.Context, id string) (bool, error)
	ListAll(ctx context.Context, op ListOption) ([]*SecretKey, *Pagination, error)
	Exist(ctx context.Context, name string) (bool, error)
	FindByID(ctx context.Context, id string) (*SecretKey, error)
	FindByHashedSecretKey(ctx context.Context, hashedKey string) (*SecretKey, error)
	UpdateLastActiveTime(ctx context.Context, hashedKey string) error
}

type SecretKeyUsecase struct {
	repo SecretKeyRepo
	skm  *secretkey.SecretKeyManager
	logger *slog.Logger
}

func NewSecretKeyUsecase(repo SecretKeyRepo, skm *secretkey.SecretKeyManager, logger *slog.Logger) *SecretKeyUsecase {
	return &SecretKeyUsecase{
		repo: repo,
		skm:  skm,
		logger: logger,
	}
}

func (uc *SecretKeyUsecase) Create(ctx context.Context, name string) (*SecretKey, error) {
	exist, err := uc.repo.Exist(ctx, name)
	if err != nil {
		uc.logger.Error("failed to check secret key existence", "error", err)
		return nil, errors.ErrorInternal
	}
	if exist {
		return nil, errors.ErrorSecretKeyAlreadyExists
	}

	secretKey, hashedSecretKey, maskedSecretKey, err := uc.skm.GenerateSecretKeyWithHash()
	if err != nil {
		uc.logger.Error("failed to generate secret key", "error", err)
		return nil, errors.ErrorSecretKeyGenerationFailed
	}

	newSecretKey, err := uc.repo.Create(ctx, &SecretKey{
		Name:            name,
		HashedSecretKey: hashedSecretKey,
		MaskedSecretKey: maskedSecretKey,
	})
	if err != nil {
		return nil, errors.ErrorSecretKeyCreationFailed
	}
	return &SecretKey{
		ID:           newSecretKey.ID,
		Name:         newSecretKey.Name,
		SecretKey:    secretKey,
		CreatedAt:    newSecretKey.CreatedAt,
		LastActiveAt: newSecretKey.LastActiveAt,
	}, nil
}

func (uc *SecretKeyUsecase) Delete(ctx context.Context, id string) (bool, error) {
	_, err := uc.repo.FindByID(ctx, id)
	if err != nil {
		return false, errors.ErrorSecretKeyNotFound
	}

	deleted, err := uc.repo.Delete(ctx, id)
	if err != nil {
		uc.logger.Error("failed to delete secret key", "error", err)
		return false, errors.ErrorSecretKeyDeleteFailed
	}

	return deleted, nil
}

func (uc *SecretKeyUsecase) ListAll(ctx context.Context, op ListOption) (*SecretKeyList, *Pagination, error) {
	secretKeys, pagination, err := uc.repo.ListAll(ctx, op)
	if err != nil {
		return nil, nil, errors.ErrorInternal
	}

	return &SecretKeyList{
		Items: secretKeys,
	}, pagination, nil
}

func (uc *SecretKeyUsecase) IsSecretKeyExist(ctx context.Context, sk string) (bool, error) {
	hashedKey := uc.skm.HashSecretKey(sk)
	secretKey, err := uc.repo.FindByHashedSecretKey(ctx, hashedKey)
	if err != nil {
		return false, errors.ErrorInternal
	}
	return secretKey != nil, nil
}

func (uc *SecretKeyUsecase) UpdateLastActiveAt(ctx context.Context, sk string) error {
	hashedKey := uc.skm.HashSecretKey(sk)
	secretKey, err := uc.repo.FindByHashedSecretKey(ctx, hashedKey)
	if err != nil {
		return errors.ErrorInternal
	}
	if secretKey == nil {
		return errors.ErrorSecretKeyNotFound
	}

	err = uc.repo.UpdateLastActiveTime(ctx, hashedKey)
	if err != nil {
		return errors.ErrorInternal
	}

	return nil
}
