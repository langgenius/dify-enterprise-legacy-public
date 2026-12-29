package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/ssousertoken"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

type ssoUserTokenRepo struct {
	data   *Data
	logger *slog.Logger
}

// NewSSOUserTokenRepo is the constructor registered in data.ProviderSet.
func NewSSOUserTokenRepo(data *Data, logger *slog.Logger) biz.SSOUserTokenRepo {
	return &ssoUserTokenRepo{data: data, logger: logger}
}

func convertEntSSOUserTokenToBiz(e *ent.SSOUserToken) *biz.SSOUserToken {
	if e == nil {
		return nil
	}
	return &biz.SSOUserToken{
		ID:                    e.ID.String(),
		UserID:                e.UserID.String(),
		EncryptedRefreshToken: e.EncryptedRefreshToken,
		CreatedAt:             e.CreatedAt,
		UpdatedAt:             e.UpdatedAt,
	}
}

func (r *ssoUserTokenRepo) Upsert(ctx context.Context, t *biz.SSOUserToken) error {
	userUUID, err := uuid.Parse(t.UserID)
	if err != nil {
		return errors2.ErrorInvalidID
	}

	var id uuid.UUID
	if t.ID != "" {
		id, err = uuid.Parse(t.ID)
		if err != nil {
			return errors2.ErrorInvalidID
		}
	} else {
		id = uuid.New()
	}

	create := r.data.enterpriseClient.SSOUserToken.Create().
		SetID(id).
		SetUserID(userUUID).
		SetEncryptedRefreshToken(t.EncryptedRefreshToken)

	// On conflict, update only the secret fields; preserve `id` and `created_at`
	// so manager-held row IDs (captured pre-refresh) stay valid against the
	// post-rotate UpdateRefreshToken.
	if err := create.
		OnConflictColumns(ssousertoken.FieldUserID).
		Update(func(u *ent.SSOUserTokenUpsert) {
			u.UpdateEncryptedRefreshToken()
			u.UpdateUpdatedAt()
		}).
		Exec(ctx); err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return nil
}

func (r *ssoUserTokenRepo) GetByUser(ctx context.Context, userID string) (*biz.SSOUserToken, error) {
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return nil, errors2.ErrorInvalidID
	}

	rec, err := r.data.enterpriseClient.SSOUserToken.Query().
		Where(ssousertoken.UserIDEQ(userUUID)).
		Only(ctx)
	if basedata.IsNotFound(err) {
		return nil, errors2.ErrorSSOUserTokenNotFound
	}
	if err != nil {
		return nil, errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return convertEntSSOUserTokenToBiz(rec), nil
}

func (r *ssoUserTokenRepo) UpdateRefreshToken(ctx context.Context, id, encryptedRefreshToken string) error {
	idUUID, err := uuid.Parse(id)
	if err != nil {
		return errors2.ErrorInvalidID
	}

	if err := r.data.enterpriseClient.SSOUserToken.UpdateOneID(idUUID).
		SetEncryptedRefreshToken(encryptedRefreshToken).
		Exec(ctx); err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return nil
}

func (r *ssoUserTokenRepo) DeleteByUser(ctx context.Context, userID string) error {
	userUUID, err := uuid.Parse(userID)
	if err != nil {
		return errors2.ErrorInvalidID
	}

	if _, err := r.data.enterpriseClient.SSOUserToken.Delete().
		Where(ssousertoken.UserIDEQ(userUUID)).
		Exec(ctx); err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return nil
}
