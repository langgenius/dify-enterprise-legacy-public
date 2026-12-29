package biz

import (
	"context"
	"log/slog"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type SSORepo interface {
	Update(ctx context.Context, appConfig *AppSSOConfig, userID string) error
	FindByAppID(ctx context.Context, appID string) (*AppSSOConfig, error)
	FindSiteByAppCode(ctx context.Context, appCode string) (*DifySite, error)
}

type DifySite struct {
	AppCode string
	AppID   string
	Title   string
}

type SSOUsecase struct {
	repo    SSORepo
	sysRepo sysconf.SysConfigRepo
	wRepo   workspace.WorkspaceRepo
	logger  *slog.Logger
}

func NewSSOUsecase(repo SSORepo, sysRepo sysconf.SysConfigRepo, wRepo workspace.WorkspaceRepo, logger *slog.Logger) *SSOUsecase {
	return &SSOUsecase{
		repo:    repo,
		sysRepo: sysRepo,
		logger:  logger,
		wRepo:   wRepo,
	}
}

type AuthenticationConfig struct {
	UserSSOSettings *sysconf.SSOSettings `json:"user_sso_settings"`
	WebSSOSettings  *sysconf.SSOSettings `json:"web_sso_settings"`
}

type AppSSOConfig struct {
	ID         string
	AppID      string
	SSOEnabled bool
}

type AppSSOState struct {
	Enabled bool
}
type UserRole string

const (
	UserRoleAdmin           UserRole = "admin"
	UserRoleNormal          UserRole = "normal"
	UserRoleOwner           UserRole = "owner"
	UserRoleEditor          UserRole = "editor"
	UserRoleDatasetOperator UserRole = "dataset_operator"
)

func (r UserRole) IsAccess() bool {
	return r == UserRoleAdmin || r == UserRoleOwner || r == UserRoleEditor
}

func (r UserRole) CanUpdate() bool {
	return r == UserRoleAdmin || r == UserRoleOwner || r == UserRoleEditor
}

func (s *SSOUsecase) Get(ctx context.Context, appID string) (*AppSSOConfig, error) {
	userID, err := getDifyUserIDFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	role, err := s.UserRoleInApp(ctx, userID, "", appID)
	if err != nil {
		return nil, err
	}
	if !role.IsAccess() {
		return nil, errors.ErrorSSOAccessDenied
	}

	return s.AppSSOStatus(ctx, appID)
}

func (s *SSOUsecase) UpdateSSOSetting(ctx context.Context, config *AppSSOConfig) error {
	userID, err := getDifyUserIDFromCtx(ctx)
	if err != nil {
		return err
	}

	role, err := s.UserRoleInApp(ctx, userID, "", config.AppID)
	if err != nil {
		return err
	}
	if !role.CanUpdate() {
		return errors.ErrorSSOUpdateForbidden
	}
	err = s.repo.Update(ctx, config, userID)
	if err != nil {
		return err
	}

	return nil
}

func (s *SSOUsecase) UserRoleInApp(ctx context.Context, userID string, tenantID string, appID string) (UserRole, error) {
	aiw, err := s.wRepo.FindByAccountID(ctx, userID)
	if err != nil {
		return "", err
	}

	for _, v := range aiw {
		if v.Current {
			return UserRole(v.Role), nil
		}
	}
	return UserRoleNormal, nil
}

func (s *SSOUsecase) InnerInfo(ctx context.Context) (*sysconf.InfoConfig, error) {
	return nil, nil
}

func (s *SSOUsecase) GetAppSSOLastUpdateAt(ctx context.Context) (time.Time, error) {
	ret, err := sysconf.LastUpdateAt(ctx, s.sysRepo, sysconf.WEB_SSO_SETTINGS)
	if err != nil {
		return time.Time{}, err
	}
	return ret, nil
}

func (s *SSOUsecase) GetWorkspaceSSOLastUpdateAt(ctx context.Context) (time.Time, error) {
	ret, err := sysconf.LastUpdateAt(ctx, s.sysRepo, sysconf.USER_SSO_SETTINGS)
	if err != nil {
		return time.Time{}, err
	}
	return ret, nil
}

func (s *SSOUsecase) AppSSOStatus(ctx context.Context, appID string) (*AppSSOConfig, error) {
	webConfig, err := sysconf.Get(ctx, s.sysRepo, sysconf.WEB_SSO_SETTINGS)
	if err != nil {
		return nil, err
	}

	if !webConfig.SSOEnforced {
		return &AppSSOConfig{SSOEnabled: false}, nil
	}

	appConfig, err := s.repo.FindByAppID(ctx, appID)
	if err != nil {
		if data.IsNotFound(err) {
			return &AppSSOConfig{
				AppID:      appID,
				SSOEnabled: webConfig.SSOEnforced,
			}, nil
		}
		return nil, err
	}

	return &AppSSOConfig{
		SSOEnabled: appConfig.SSOEnabled,
		ID:         appConfig.ID,
		AppID:      appConfig.AppID,
	}, nil
}

func (s *SSOUsecase) GetAppIDByAppCode(ctx context.Context, appCode string) (string, error) {
	si, err := s.repo.FindSiteByAppCode(ctx, appCode)
	if err != nil {
		return "", err
	}
	return si.AppID, nil
}
