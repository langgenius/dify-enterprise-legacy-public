package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/usermfasetting"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type UserMFASettingRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewUserMFASettingRepo(data *Data, logger *slog.Logger) biz.UserMFASettingRepo {
	return &UserMFASettingRepo{
		data:   data,
		logger: logger,
	}
}

func (u *UserMFASettingRepo) convertToBizUserMFASetting(userMFASetting *enterprise_ent.UserMFASetting) *biz.UserMFASetting {
	return &biz.UserMFASetting{
		Enabled: userMFASetting.Enabled,
	}
}

func (u *UserMFASettingRepo) Get(ctx context.Context, userId string) (*biz.UserMFASetting, error) {
	userMFASetting, err := u.get(ctx, userId)
	if err != nil {
		if data.IsNotFound(err) {
			defaultSetting := &biz.UserMFASetting{
				Enabled: false,
			}
			return defaultSetting, nil
		}
		u.logger.Error("failed to get user MFA setting", "error", err)
		return nil, err
	}
	return u.convertToBizUserMFASetting(userMFASetting), nil
}

func (u *UserMFASettingRepo) Update(ctx context.Context, userId string, enabled bool) error {
	userSetting, err := u.get(ctx, userId)
	if err != nil {
		if data.IsNotFound(err) {
			id, err := uuid.Parse(userId)
			if err != nil {
				return err
			}
			_, err = u.data.enterpriseClient.UserMFASetting.Create().
				SetEnabled(enabled).
				SetUserID(id).
				Save(ctx)
			if err != nil {
				return err
			}
			return nil
		}
		return err
	}

	_, err = u.data.enterpriseClient.UserMFASetting.UpdateOne(userSetting).
		SetEnabled(enabled).
		Save(ctx)
	if err != nil {
		return nil
	}
	return nil
}

func (u *UserMFASettingRepo) get(ctx context.Context, userId string) (*enterprise_ent.UserMFASetting, error) {
	id, err := uuid.Parse(userId)
	if err != nil {
		return nil, err
	}
	userMFASetting, err := u.data.enterpriseClient.UserMFASetting.Query().
		Where(usermfasetting.UserID(id)).
		Only(ctx)
	if err != nil {
		return nil, err
	}
	return userMFASetting, nil
}
