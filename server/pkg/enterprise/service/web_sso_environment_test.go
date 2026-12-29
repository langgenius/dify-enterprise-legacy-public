package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/app"
	appdeploybiz "github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type stubEnvironmentWebAppRepo struct {
	appdeploybiz.EnvironmentWebAppSettingRepo
	settings map[string]*appdeploybiz.EnvironmentWebAppSetting
	err      error
}

func (s *stubEnvironmentWebAppRepo) GetByAppCode(_ context.Context, code string) (*appdeploybiz.EnvironmentWebAppSetting, error) {
	if s.err != nil {
		return nil, s.err
	}
	if setting, ok := s.settings[code]; ok {
		return setting, nil
	}
	return nil, appdeploybiz.ErrEnvironmentWebAppSettingNotFound
}

type stubOrdinaryAppRepo struct {
	app.AppRepo
	readyCodes map[string]bool
}

func (s *stubOrdinaryAppRepo) IsWebAppReadyForVisit(_ context.Context, code string) (bool, error) {
	if s.readyCodes[code] {
		return true, nil
	}
	return false, errors.New("app with code " + code + " is not ready for visit")
}

type stubOrdinaryWebAppSettingRepo struct {
	biz.WebAppSettingRepo
	accessModes map[string]string
}

func (s *stubOrdinaryWebAppSettingRepo) Get(_ context.Context, selector *biz.WebAppSettingSelector) (*biz.WebAppSetting, error) {
	mode, ok := s.accessModes[*selector.AppCode]
	if !ok {
		return nil, &enterpriseent.NotFoundError{}
	}
	return &biz.WebAppSetting{AccessMode: mode}, nil
}

func newWebSSOServiceForEnvironmentTest(env *stubEnvironmentWebAppRepo, ordinaryReady map[string]bool, ordinaryModes map[string]string) *WebSSOService {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	wuc := biz.NewWebAppUsecase(
		logger,
		nil,
		nil,
		nil,
		&stubOrdinaryAppRepo{readyCodes: ordinaryReady},
		&stubOrdinaryWebAppSettingRepo{accessModes: ordinaryModes},
		nil,
		nil,
		nil,
		nil,
		nil,
	)
	return NewWebSSOService(
		nil, nil, wuc, nil, nil, nil, logger, nil, nil, nil,
		appdeploybiz.NewEnvironmentWebAppSettingUsecase(env, nil, nil),
	)
}

func environmentSetting(mode access.Mode, enabled bool) *appdeploybiz.EnvironmentWebAppSetting {
	return &appdeploybiz.EnvironmentWebAppSetting{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
		AppCode:       "env-code",
		Enabled:       enabled,
		Mode:          mode,
	}
}

func TestIsExternalWebAppReadyForVisit(t *testing.T) {
	tests := []struct {
		name      string
		appCode   string
		setting   *appdeploybiz.EnvironmentWebAppSetting
		wantReady bool
	}{
		{
			name:      "ordinary code still resolves through the dify site",
			appCode:   "ordinary-code",
			wantReady: true,
		},
		{
			name:    "unknown code is rejected",
			appCode: "unknown-code",
		},
		{
			name:      "enabled environment code is ready",
			appCode:   "env-code",
			setting:   environmentSetting(access.ModeSSOVerified, true),
			wantReady: true,
		},
		{
			name:    "disabled environment code is rejected",
			appCode: "env-code",
			setting: environmentSetting(access.ModeSSOVerified, false),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &stubEnvironmentWebAppRepo{settings: map[string]*appdeploybiz.EnvironmentWebAppSetting{}}
			if tt.setting != nil {
				env.settings["env-code"] = tt.setting
			}
			svc := newWebSSOServiceForEnvironmentTest(env, map[string]bool{"ordinary-code": true}, nil)

			ready, err := svc.isExternalWebAppReadyForVisit(context.Background(), tt.appCode)

			require.Equal(t, tt.wantReady, ready)
			if tt.wantReady {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestIsExternalWebAppReadyForVisit_PropagatesEnvironmentLookupFailure(t *testing.T) {
	env := &stubEnvironmentWebAppRepo{err: errors.New("database is down")}
	svc := newWebSSOServiceForEnvironmentTest(env, map[string]bool{"ordinary-code": true}, nil)

	ready, err := svc.isExternalWebAppReadyForVisit(context.Background(), "ordinary-code")

	require.False(t, ready)
	require.EqualError(t, err, "database is down")
}

func TestVerifyExternalUserPermission(t *testing.T) {
	tests := []struct {
		name       string
		appCode    string
		setting    *appdeploybiz.EnvironmentWebAppSetting
		wantAllows bool
	}{
		{
			name:       "ordinary sso_verified code is allowed",
			appCode:    "sso-verified-code",
			wantAllows: true,
		},
		{
			name:       "ordinary public code is allowed",
			appCode:    "public-code",
			wantAllows: true,
		},
		{
			name:    "ordinary private code is rejected",
			appCode: "private-code",
		},
		{
			name:       "environment sso_verified code is allowed",
			appCode:    "env-code",
			setting:    environmentSetting(access.ModeSSOVerified, true),
			wantAllows: true,
		},
		{
			name:       "environment public code is allowed",
			appCode:    "env-code",
			setting:    environmentSetting(access.ModePublic, true),
			wantAllows: true,
		},
		{
			name:    "environment private code is rejected",
			appCode: "env-code",
			setting: environmentSetting(access.ModePrivate, true),
		},
		{
			name:    "environment private_all code is rejected",
			appCode: "env-code",
			setting: environmentSetting(access.ModePrivateAll, true),
		},
		{
			name:    "disabled environment code is rejected",
			appCode: "env-code",
			setting: environmentSetting(access.ModeSSOVerified, false),
		},
	}

	ordinaryModes := map[string]string{
		"sso-verified-code": access.ModeSSOVerified.String(),
		"public-code":       access.ModePublic.String(),
		"private-code":      access.ModePrivate.String(),
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := &stubEnvironmentWebAppRepo{settings: map[string]*appdeploybiz.EnvironmentWebAppSetting{}}
			if tt.setting != nil {
				env.settings["env-code"] = tt.setting
			}
			svc := newWebSSOServiceForEnvironmentTest(env, nil, ordinaryModes)

			envWebApp, err := svc.resolveEnvironmentWebApp(context.Background(), tt.appCode)
			require.NoError(t, err)
			require.Equal(t, tt.setting, envWebApp)

			err = svc.verifyExternalUserPermission(context.Background(), tt.appCode, envWebApp)

			if tt.wantAllows {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

// An unknown code falls through to the ordinary channel, which treats a missing
// setting as public — unchanged behaviour, and the readiness check is what
// keeps such a code out.
func TestVerifyExternalUserPermission_UnknownCodeFallsThroughToTheOrdinaryChannel(t *testing.T) {
	env := &stubEnvironmentWebAppRepo{settings: map[string]*appdeploybiz.EnvironmentWebAppSetting{}}
	svc := newWebSSOServiceForEnvironmentTest(env, nil, nil)

	envWebApp, err := svc.resolveEnvironmentWebApp(context.Background(), "unknown-code")
	require.NoError(t, err)
	require.Nil(t, envWebApp)

	require.NoError(t, svc.verifyExternalUserPermission(context.Background(), "unknown-code", envWebApp))

	ready, err := svc.isExternalWebAppReadyForVisit(context.Background(), "unknown-code")
	require.False(t, ready)
	require.Error(t, err)
}
