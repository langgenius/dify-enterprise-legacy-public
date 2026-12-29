package data

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/secretkey"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

type secretKeyRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewSecretKeyRepo(data *Data, logger *slog.Logger) biz.SecretKeyRepo {
	return &secretKeyRepo{
		data:   data,
		logger: logger,
	}
}

func convertEntSecretKeyToBiz(v *enterprise_ent.SecretKey) *biz.SecretKey {
	return &biz.SecretKey{
		ID:              v.ID.String(),
		Name:            v.Name,
		HashedSecretKey: v.HashedSecretKey,
		MaskedSecretKey: v.MaskedSecretKey,
		CreatedAt:       v.CreatedAt,
		LastActiveAt:    v.LastActiveAt,
	}
}

func (a *secretKeyRepo) Create(ctx context.Context, SecretKey *biz.SecretKey) (*biz.SecretKey, error) {
	newSecretKey, err := a.data.enterpriseClient.SecretKey.Create().
		SetName(SecretKey.Name).
		SetHashedSecretKey(SecretKey.HashedSecretKey).
		SetMaskedSecretKey(SecretKey.MaskedSecretKey).
		SetCreatedAt(time.Now().UTC()).
		SetLastActiveAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return nil, errors.ErrorSecretKeyCreationFailed
	}
	return convertEntSecretKeyToBiz(newSecretKey), nil
}

func (a *secretKeyRepo) FindByID(ctx context.Context, id string) (*biz.SecretKey, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, errors.ErrorInvalidID
	}

	sk, err := a.data.enterpriseClient.SecretKey.Query().Where(secretkey.ID(uid)).Only(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, errors.ErrorSecretKeyNotFound
		}
		return nil, err
	}

	return convertEntSecretKeyToBiz(sk), nil
}

func (a *secretKeyRepo) FindByHashedSecretKey(ctx context.Context, hashedKey string) (*biz.SecretKey, error) {
	sk, err := a.data.enterpriseClient.SecretKey.Query().
		Where(secretkey.HashedSecretKey(hashedKey)).
		Only(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return nil, nil
		}
		return nil, errors.ErrorDatabase
	}
	return convertEntSecretKeyToBiz(sk), nil
}

func (a *secretKeyRepo) Exist(ctx context.Context, name string) (bool, error) {
	_, err := a.data.enterpriseClient.SecretKey.Query().Where(secretkey.Name(name)).Only(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return false, nil
		}
		return false, errors.ErrorInternal
	}
	return true, nil
}

func (a *secretKeyRepo) Delete(ctx context.Context, id string) (bool, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return false, errors.ErrorInvalidID
	}

	err = a.data.enterpriseClient.SecretKey.DeleteOneID(uid).Exec(ctx)
	if err != nil {
		if data.IsNotFound(err) {
			return false, errors.ErrorSecretKeyNotFound
		}
		return false, errors.ErrorSecretKeyDeleteFailed
	}

	return true, nil
}

func (a *secretKeyRepo) ListAll(ctx context.Context, op biz.ListOption) ([]*biz.SecretKey, *biz.Pagination, error) {
	limit := op.ResultPerPage
	offset := pagination.CalcOffset(op.PageNumber, limit)
	order := enterprise_ent.Asc(secretkey.FieldCreatedAt)
	if op.Reverse {
		order = enterprise_ent.Desc(secretkey.FieldCreatedAt)
	}

	total, err := a.data.enterpriseClient.SecretKey.Query().Count(ctx)
	if err != nil {
		return nil, nil, errors.ErrorDatabase
	}

	secretKeys, err := a.data.enterpriseClient.SecretKey.Query().
		Order(order).
		Limit(int(limit)).
		Offset(offset).
		All(ctx)

	if err != nil {
		return nil, nil, errors.ErrorDatabase
	}
	var res []*biz.SecretKey

	for _, v := range secretKeys {
		res = append(res, convertEntSecretKeyToBiz(v))
	}

	return res, &biz.Pagination{
		TotalCount:  int32(total),
		PerPage:     limit,
		CurrentPage: op.PageNumber,
		TotalPages:  pagination.CalcTotalPages(int32(total), limit),
	}, nil

}

func (a *secretKeyRepo) UpdateLastActiveTime(ctx context.Context, hashedKey string) error {
	err := a.data.enterpriseClient.SecretKey.
		Update().
		Where(secretkey.HashedSecretKey(hashedKey)).
		SetLastActiveAt(time.Now().UTC()).
		Exec(ctx)

	if err != nil {
		if data.IsNotFound(err) {
			return errors.ErrorSecretKeyNotFound
		}
		return err
	}
	return nil
}
