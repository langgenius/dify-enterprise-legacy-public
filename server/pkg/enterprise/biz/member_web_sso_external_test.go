package biz

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/app"
)

const externalLoginSecret = "test-secret-key-for-hs256-jwt"

type stubExternalEndUserRepo struct {
	account.MemberRepo
	endUser *account.EndUser

	appCode  string
	tenantID string
	appID    string
	session  string
}

func (s *stubExternalEndUserRepo) EndUser(_ context.Context, appCode string, sessionID string) (*account.EndUser, error) {
	s.appCode, s.session = appCode, sessionID
	return s.endUser, nil
}

func (s *stubExternalEndUserRepo) EndUserByApp(_ context.Context, tenantID string, appID string, sessionID string) (*account.EndUser, error) {
	s.tenantID, s.appID, s.session = tenantID, appID, sessionID
	return s.endUser, nil
}

type stubExternalAppRepo struct {
	app.AppRepo
	site *app.Site
}

func (s *stubExternalAppRepo) GetAppByCode(context.Context, string) (*app.Site, error) {
	return s.site, nil
}

func newExternalLoginFixture(t *testing.T, endUser *account.EndUser, site *app.Site) (*MemberUsecase, *stubExternalEndUserRepo) {
	t.Helper()
	repo := &stubExternalEndUserRepo{endUser: endUser}
	return &MemberUsecase{
		repo:      repo,
		appRepo:   &stubExternalAppRepo{site: site},
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		secretKey: []byte(externalLoginSecret),
	}, repo
}

func externalTokenClaims(t *testing.T, token string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return []byte(externalLoginSecret), nil
	})
	require.NoError(t, err)
	return claims
}

// The appdeploy passport exchange keys on auth_type=="external" and
// end_user_id, so both webapp channels must mint the very same token.
func TestWebSSOExternalLoginForApp_MintsTheSameTokenAsTheOrdinaryChannel(t *testing.T) {
	tenantID, appID := uuid.New().String(), uuid.New().String()
	endUser := &account.EndUser{
		ID:        uuid.New().String(),
		TenantID:  tenantID,
		AppID:     appID,
		SessionID: "external@example.com",
	}
	uc, repo := newExternalLoginFixture(t, endUser, &app.Site{AppCode: "ordinary-code", AppID: appID})
	ctx := context.Background()

	ordinary, err := uc.WebSSOExternalLogin(ctx, "external@example.com", "ordinary-code", time.Hour)
	require.NoError(t, err)

	environment, err := uc.WebSSOExternalLoginForApp(ctx, "external@example.com", "env-code", tenantID, appID, time.Hour)
	require.NoError(t, err)

	require.Equal(t, tenantID, repo.tenantID)
	require.Equal(t, appID, repo.appID)
	require.Equal(t, "external@example.com", repo.session)

	require.Equal(t, ordinary.EndUserID, environment.EndUserID)
	require.Equal(t, ordinary.TenantID, environment.TenantID)
	require.Equal(t, ordinary.AppID, environment.AppID)
	require.Equal(t, ordinary.Email, environment.Email)
	require.Equal(t, ordinary.SessionID, environment.SessionID)
	require.Equal(t, appID, environment.App.AppID)
	require.Equal(t, "env-code", environment.App.AppCode)

	ordinaryClaims := externalTokenClaims(t, ordinary.Token)
	environmentClaims := externalTokenClaims(t, environment.Token)
	require.NotEmpty(t, ordinaryClaims["exp"])
	require.NotEmpty(t, environmentClaims["exp"])
	delete(ordinaryClaims, "exp")
	delete(environmentClaims, "exp")
	require.Equal(t, ordinaryClaims, environmentClaims)
	require.Equal(t, "external", environmentClaims["auth_type"])
	require.Equal(t, "sso_external_user", environmentClaims["user_id"])
	require.Equal(t, endUser.ID, environmentClaims["end_user_id"])
	require.Equal(t, "external@example.com", environmentClaims["session_id"])
}

func TestWebSSOExternalLoginForApp_RejectsEmptySession(t *testing.T) {
	uc, repo := newExternalLoginFixture(t, &account.EndUser{ID: uuid.New().String()}, &app.Site{})

	_, err := uc.WebSSOExternalLoginForApp(context.Background(), "", "env-code", uuid.New().String(), uuid.New().String(), time.Hour)

	require.Error(t, err)
	require.Empty(t, repo.appID, "end user must not be resolved without a session")
}
