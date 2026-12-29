package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/pkg/errors"

	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/webappssousertoken"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
)

type webAppSSOUserTokenRepo struct {
	data   *Data
	logger *slog.Logger
}

// NewWebAppSSOUserTokenRepo is the constructor registered in data.ProviderSet.
func NewWebAppSSOUserTokenRepo(data *Data, logger *slog.Logger) biz.WebAppSSOUserTokenRepo {
	return &webAppSSOUserTokenRepo{data: data, logger: logger}
}

func convertEntWebAppSSOUserTokenToBiz(e *ent.WebAppSSOUserToken) *biz.WebAppSSOUserToken {
	if e == nil {
		return nil
	}
	out := &biz.WebAppSSOUserToken{
		ID:                    e.ID.String(),
		TenantID:              e.TenantID.String(),
		AppID:                 e.AppID.String(),
		EndUserID:             e.EndUserID.String(),
		IdPRef:                e.IdpRef,
		Subject:               e.Subject,
		EncryptedRefreshToken: e.EncryptedRefreshToken,
		CreatedAt:             e.CreatedAt,
		UpdatedAt:             e.UpdatedAt,
	}
	if e.AccountID != nil {
		out.AccountID = e.AccountID.String()
	}
	return out
}

func (r *webAppSSOUserTokenRepo) Upsert(ctx context.Context, t *biz.WebAppSSOUserToken) error {
	tenantUUID, err := uuid.Parse(t.TenantID)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	appUUID, err := uuid.Parse(t.AppID)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	endUserUUID, err := uuid.Parse(t.EndUserID)
	if err != nil {
		return errors2.ErrorInvalidID
	}

	id := uuid.New()
	if t.ID != "" {
		if id, err = uuid.Parse(t.ID); err != nil {
			return errors2.ErrorInvalidID
		}
	}

	create := r.data.enterpriseClient.WebAppSSOUserToken.Create().
		SetID(id).
		SetTenantID(tenantUUID).
		SetAppID(appUUID).
		SetEndUserID(endUserUUID).
		SetIdpRef(t.IdPRef).
		SetSubject(t.Subject).
		SetEncryptedRefreshToken(t.EncryptedRefreshToken)
	if t.AccountID != "" {
		accUUID, perr := uuid.Parse(t.AccountID)
		if perr != nil {
			return errors2.ErrorInvalidID
		}
		create = create.SetAccountID(accUUID)
	}

	if err := create.
		OnConflictColumns(
			webappssousertoken.FieldTenantID,
			webappssousertoken.FieldAppID,
			webappssousertoken.FieldEndUserID,
		).
		Update(func(u *ent.WebAppSSOUserTokenUpsert) {
			u.UpdateIdpRef()
			u.UpdateSubject()
			u.UpdateAccountID()
			u.UpdateEncryptedRefreshToken()
			u.UpdateUpdatedAt()
		}).
		Exec(ctx); err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return nil
}

func (r *webAppSSOUserTokenRepo) GetByEndUser(ctx context.Context, tenantID, appID, endUserID string) (*biz.WebAppSSOUserToken, error) {
	tenantUUID, err := uuid.Parse(tenantID)
	if err != nil {
		return nil, errors2.ErrorInvalidID
	}
	appUUID, err := uuid.Parse(appID)
	if err != nil {
		return nil, errors2.ErrorInvalidID
	}
	endUserUUID, err := uuid.Parse(endUserID)
	if err != nil {
		return nil, errors2.ErrorInvalidID
	}

	rec, err := r.data.enterpriseClient.WebAppSSOUserToken.Query().
		Where(
			webappssousertoken.TenantIDEQ(tenantUUID),
			webappssousertoken.AppIDEQ(appUUID),
			webappssousertoken.EndUserIDEQ(endUserUUID),
		).
		Only(ctx)
	if basedata.IsNotFound(err) {
		return nil, errors2.ErrorWebAppSSOUserTokenNotFound
	}
	if err != nil {
		return nil, errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return convertEntWebAppSSOUserTokenToBiz(rec), nil
}

func (r *webAppSSOUserTokenRepo) UpdateRefreshToken(ctx context.Context, id, encryptedRefreshToken string) error {
	idUUID, err := uuid.Parse(id)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	if err := r.data.enterpriseClient.WebAppSSOUserToken.UpdateOneID(idUUID).
		SetEncryptedRefreshToken(encryptedRefreshToken).
		Exec(ctx); err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return nil
}

func (r *webAppSSOUserTokenRepo) DeleteByEndUser(ctx context.Context, tenantID, appID, endUserID string) error {
	tenantUUID, err := uuid.Parse(tenantID)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	appUUID, err := uuid.Parse(appID)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	endUserUUID, err := uuid.Parse(endUserID)
	if err != nil {
		return errors2.ErrorInvalidID
	}
	if _, err := r.data.enterpriseClient.WebAppSSOUserToken.Delete().
		Where(
			webappssousertoken.TenantIDEQ(tenantUUID),
			webappssousertoken.AppIDEQ(appUUID),
			webappssousertoken.EndUserIDEQ(endUserUUID),
		).
		Exec(ctx); err != nil {
		return errors.Wrap(errors2.ErrorDatabase, err.Error())
	}
	return nil
}
