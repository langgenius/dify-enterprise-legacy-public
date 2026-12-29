package data

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/difysite"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/appssosetting"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type ssoRepo struct {
	data   *Data
	logger *slog.Logger
}

func NewSSORepo(data *Data, logger *slog.Logger) biz.SSORepo {
	return &ssoRepo{
		data:   data,
		logger: logger,
	}
}

func (s *ssoRepo) Update(ctx context.Context, appConfig *biz.AppSSOConfig, userID string) error {
	sc, err := s.FindByAppID(ctx, appConfig.AppID)
	if err != nil {
		if data.IsNotFound(err) {
			appConfig.ID = uuid.New().String()
			_, err := s.Create(ctx, appConfig, userID)
			if err != nil {
				return err
			}
			return nil
		}
		return err
	}

	uid, err := uuid.Parse(sc.ID)
	if err != nil {
		return err
	}
	userId, err := uuid.Parse(userID)
	if err != nil {
		return err
	}
	_, err = s.data.enterpriseClient.AppSSOSetting.UpdateOneID(uid).
		SetWebSSOEnabled(appConfig.SSOEnabled).
		SetLastUpdatedBy(userId).
		Save(ctx)
	return err
}

func (s *ssoRepo) Create(ctx context.Context, appConfig *biz.AppSSOConfig, userID string) (*biz.AppSSOConfig, error) {
	uid, err := uuid.Parse(appConfig.AppID)
	if err != nil {
		return nil, err
	}
	userId, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	sc, err := s.data.enterpriseClient.AppSSOSetting.Create().
		SetAppID(uid).
		SetWebSSOEnabled(appConfig.SSOEnabled).
		SetLastUpdatedBy(userId).
		Save(ctx)
	if err != nil {
		return nil, err
	}
	return convertAppSSOSettingToBiz(sc), nil
}

func (s *ssoRepo) FindByAppID(ctx context.Context, appID string) (*biz.AppSSOConfig, error) {
	uid, err := uuid.Parse(appID)
	if err != nil {
		return nil, err
	}

	sc, err := s.data.enterpriseClient.AppSSOSetting.Query().Where(appssosetting.AppID(uid)).First(ctx)
	if err != nil {
		return nil, err
	}
	return convertAppSSOSettingToBiz(sc), nil
}

func convertAppSSOSettingToBiz(a *enterprise_ent.AppSSOSetting) *biz.AppSSOConfig {
	return &biz.AppSSOConfig{
		ID:         a.ID.String(),
		AppID:      a.AppID.String(),
		SSOEnabled: a.WebSSOEnabled,
	}
}

func (s *ssoRepo) FindSiteByAppCode(ctx context.Context, appCode string) (*biz.DifySite, error) {
	si, err := s.data.difyClient.DifySite.Query().Where(difysite.Code(appCode)).First(ctx)
	if err != nil {
		return nil, err
	}
	return &biz.DifySite{
		AppCode: si.Code,
		AppID:   si.AppID.String(),
		Title:   si.Title,
	}, nil
}
