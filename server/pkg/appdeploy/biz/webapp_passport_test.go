package biz

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

type testWebAppEndUserRepo struct {
	usersByID  map[uuid.UUID]*WebAppEndUser
	usersByKey map[string]*WebAppEndUser
}

func newTestWebAppEndUserRepo() *testWebAppEndUserRepo {
	return &testWebAppEndUserRepo{
		usersByID:  make(map[uuid.UUID]*WebAppEndUser),
		usersByKey: make(map[string]*WebAppEndUser),
	}
}

func (r *testWebAppEndUserRepo) GetEndUserByID(
	_ context.Context,
	tenantID, appID, endUserID uuid.UUID,
) (*WebAppEndUser, error) {
	if endUser, ok := r.usersByID[endUserID]; ok {
		return endUser, nil
	}
	endUser := &WebAppEndUser{
		ID: endUserID, TenantID: tenantID, AppID: appID, Type: EndUserTypeBrowser,
	}
	r.usersByID[endUserID] = endUser
	return endUser, nil
}

func (r *testWebAppEndUserRepo) GetOrCreateEndUserByType(
	_ context.Context,
	params GetOrCreateEndUserByTypeParams,
) (*WebAppEndUser, error) {
	key := params.TenantID.String() + params.AppID.String() + string(params.Type) + params.UserID
	if endUser, ok := r.usersByKey[key]; ok {
		return endUser, nil
	}
	endUser := &WebAppEndUser{
		ID: uuid.New(), TenantID: params.TenantID, AppID: params.AppID,
		Type: params.Type, SessionID: params.UserID, IsAnonymous: params.IsAnonymous,
	}
	r.usersByID[endUser.ID] = endUser
	r.usersByKey[key] = endUser
	return endUser, nil
}

const (
	webAppPassportTestSigningKey     = "webapp-passport-test-signing-key"
	webAppPassportTestDifySigningKey = "dify-webapp-test-signing-key"
)

func newTestWebAppPassportUsecase(t *testing.T) *WebAppPassportUsecase {
	t.Helper()
	uc, err := NewWebAppPassportUsecase(
		WebAppPassportSigningKey(webAppPassportTestSigningKey),
		DifyWebAppLoginSigningKey(webAppPassportTestDifySigningKey),
		WebAppPassportTTL(time.Hour),
		newTestWebAppEndUserRepo(),
	)
	require.NoError(t, err)
	return uc
}

func newTestWebAppPassportSetting() *EnvironmentWebAppSetting {
	return &EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
	}
}

func signTestDifyLoginToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).
		SignedString([]byte(webAppPassportTestDifySigningKey))
	require.NoError(t, err)
	return signed
}

func signTestDifyInternalLoginToken(t *testing.T, userID string, tokenSource string, expiresAt time.Time) string {
	t.Helper()
	return signTestDifyLoginToken(t, jwt.MapClaims{
		"sub":          "Web API Passport",
		"user_id":      userID,
		"session_id":   "user@example.com",
		"token_source": tokenSource,
		"auth_type":    "internal",
		"exp":          expiresAt.Unix(),
	})
}

func signTestDifyExternalLoginToken(t *testing.T, endUserID string, expiresAt time.Time) string {
	t.Helper()
	return signTestDifyLoginToken(t, jwt.MapClaims{
		"sub":          "Web API Passport",
		"user_id":      "sso_external_user",
		"session_id":   "external@example.com",
		"end_user_id":  endUserID,
		"token_source": "webapp_login_token",
		"auth_type":    "external",
		"exp":          expiresAt.Unix(),
	})
}

func signTestWebAppPassport(t *testing.T, uc *WebAppPassportUsecase, grant webAppPassportGrant) string {
	t.Helper()
	token, err := uc.sign(grant)
	require.NoError(t, err)
	return token
}

func grantTestPublic(
	t *testing.T,
	uc *WebAppPassportUsecase,
	setting *EnvironmentWebAppSetting,
	userID, passport string,
) webAppPassportGrant {
	t.Helper()
	grant, err := uc.grantPublic(t.Context(), setting, userID, passport)
	require.NoError(t, err)
	return grant
}

func TestWebAppPassportUsecase_GrantPublicRoundTrip(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()

	token := signTestWebAppPassport(t, uc, grantTestPublic(t, uc, setting, "", ""))

	claims, err := uc.Verify(token, setting.ID)
	require.NoError(t, err)
	require.Equal(t, setting.TenantID, claims.TenantID)
	require.Equal(t, setting.AppID, claims.AppID)
	require.Equal(t, setting.EnvironmentID, claims.EnvironmentID)
	require.Equal(t, webAppPassportSubject, claims.Sub)
	require.NotEqual(t, uuid.Nil, claims.EndUserID)
	require.Equal(t, runtimeidentity.UserAuthTypePublic, claims.AuthType)
}

func TestWebAppPassportUsecase_GrantPublicPreservesUser(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	issued := signTestWebAppPassport(t, uc, grantTestPublic(t, uc, setting, "", ""))

	refreshed := signTestWebAppPassport(t, uc, grantTestPublic(t, uc, setting, "", issued))

	issuedClaims, err := uc.Verify(issued, setting.ID)
	require.NoError(t, err)
	refreshedClaims, err := uc.Verify(refreshed, setting.ID)
	require.NoError(t, err)
	require.Equal(t, issuedClaims.EndUserID, refreshedClaims.EndUserID)
}

func TestWebAppPassportUsecase_GrantPublicReusesUserIDWithoutPassport(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	userID := "custom-user-123"

	first := grantTestPublic(t, uc, setting, userID, "")
	second := grantTestPublic(t, uc, setting, userID, "")

	require.Equal(t, first.claims.EndUserID, second.claims.EndUserID)
}

func TestWebAppPassportUsecase_GrantPublicPrefersUserIDToCurrentPassport(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	current := grantTestPublic(t, uc, setting, "user-a", "")
	currentPassport := signTestWebAppPassport(t, uc, current)

	switched := grantTestPublic(t, uc, setting, "user-b", currentPassport)

	require.NotEqual(t, current.claims.EndUserID, switched.claims.EndUserID)
}

func TestWebAppPassportUsecase_GrantPublicReplacesInvalidPassport(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()

	token := signTestWebAppPassport(t, uc, grantTestPublic(t, uc, setting, "", "invalid"))

	claims, err := uc.Verify(token, setting.ID)
	require.NoError(t, err)
	require.Equal(t, runtimeidentity.UserAuthTypePublic, claims.AuthType)
	require.NotEqual(t, uuid.Nil, claims.EndUserID)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenRoundTrip(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	userID := uuid.NewString()
	loginToken := signTestDifyInternalLoginToken(t, userID, "webapp_login_token", time.Now().Add(time.Hour))

	grant, err := uc.grantFromDifyLoginToken(t.Context(), setting, loginToken)
	require.NoError(t, err)

	claims, err := uc.Verify(signTestWebAppPassport(t, uc, grant), setting.ID)
	require.NoError(t, err)
	require.Equal(t, setting.TenantID, claims.TenantID)
	require.Equal(t, setting.AppID, claims.AppID)
	require.Equal(t, setting.EnvironmentID, claims.EnvironmentID)
	require.Equal(t, webAppPassportSubject, claims.Sub)
	require.Equal(t, userID, claims.AccountID)
	require.NotEqual(t, uuid.Nil, claims.EndUserID)
	require.Equal(t, runtimeidentity.UserAuthTypeInternal, claims.AuthType)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenReusesInternalEndUser(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	accountID := uuid.NewString()

	first, err := uc.grantFromDifyLoginToken(
		t.Context(),
		setting,
		signTestDifyInternalLoginToken(t, accountID, "webapp_login_token", time.Now().Add(time.Hour)),
	)
	require.NoError(t, err)
	second, err := uc.grantFromDifyLoginToken(
		t.Context(),
		setting,
		signTestDifyInternalLoginToken(t, accountID, "webapp_login_token", time.Now().Add(time.Hour)),
	)
	require.NoError(t, err)

	require.Equal(t, first.claims.EndUserID, second.claims.EndUserID)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenCreatesAuthenticatedEndUser(t *testing.T) {
	repo := newTestWebAppEndUserRepo()
	uc, err := NewWebAppPassportUsecase(
		WebAppPassportSigningKey(webAppPassportTestSigningKey),
		DifyWebAppLoginSigningKey(webAppPassportTestDifySigningKey),
		WebAppPassportTTL(time.Hour),
		repo,
	)
	require.NoError(t, err)
	setting := newTestWebAppPassportSetting()

	grant, err := uc.grantFromDifyLoginToken(
		t.Context(),
		setting,
		signTestDifyInternalLoginToken(t, uuid.NewString(), "webapp_login_token", time.Now().Add(time.Hour)),
	)
	require.NoError(t, err)

	require.False(t, repo.usersByID[grant.claims.EndUserID].IsAnonymous)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenRejectsInternalTokenWithoutSession(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	loginToken := signTestDifyLoginToken(t, jwt.MapClaims{
		"user_id":      uuid.NewString(),
		"token_source": "webapp_login_token",
		"auth_type":    "internal",
		"exp":          time.Now().Add(time.Hour).Unix(),
	})

	_, err := uc.grantFromDifyLoginToken(t.Context(), newTestWebAppPassportSetting(), loginToken)

	require.Error(t, err)
}

func TestWebAppPassportUsecase_GrantFromExternalDifyLoginTokenSubjectIsEndUser(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	endUserID := uuid.NewString()
	loginToken := signTestDifyExternalLoginToken(t, endUserID, time.Now().Add(time.Hour))

	grant, err := uc.grantFromDifyLoginToken(t.Context(), setting, loginToken)
	require.NoError(t, err)

	claims, err := uc.Verify(signTestWebAppPassport(t, uc, grant), setting.ID)
	require.NoError(t, err)
	require.Equal(t, endUserID, claims.EndUserID.String())
	require.Equal(t, runtimeidentity.UserAuthTypeExternal, claims.AuthType)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenRejectsExternalTokenWithoutEndUser(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	loginToken := signTestDifyExternalLoginToken(t, "", time.Now().Add(time.Hour))

	_, err := uc.grantFromDifyLoginToken(t.Context(), newTestWebAppPassportSetting(), loginToken)

	require.Error(t, err)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenRejectsWrongTokenSource(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	loginToken := signTestDifyInternalLoginToken(t, uuid.NewString(), "access_token", time.Now().Add(time.Hour))

	_, err := uc.grantFromDifyLoginToken(t.Context(), newTestWebAppPassportSetting(), loginToken)

	require.Error(t, err)
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenDoesNotOutliveIt(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	expiresAt := time.Now().Add(2 * time.Minute).Truncate(time.Second)
	loginToken := signTestDifyInternalLoginToken(t, uuid.NewString(), "webapp_login_token", expiresAt)

	grant, err := uc.grantFromDifyLoginToken(t.Context(), setting, loginToken)
	require.NoError(t, err)

	require.LessOrEqual(t, passportExpiry(t, signTestWebAppPassport(t, uc, grant)), expiresAt.Unix())
}

func TestWebAppPassportUsecase_GrantFromDifyLoginTokenUsesConfiguredTTLWhenItExpiresFirst(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	issuedAt := time.Now()
	loginToken := signTestDifyInternalLoginToken(t, uuid.NewString(), "webapp_login_token", issuedAt.Add(2*time.Hour))

	grant, err := uc.grantFromDifyLoginToken(t.Context(), setting, loginToken)
	require.NoError(t, err)

	require.LessOrEqual(t, passportExpiry(t, signTestWebAppPassport(t, uc, grant)), issuedAt.Add(time.Hour).Unix())
}

func TestWebAppPassportUsecase_VerifyRejectsDifferentSetting(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	token := signTestWebAppPassport(t, uc, grantTestPublic(t, uc, setting, "", ""))

	_, err := uc.Verify(token, uuid.New())

	require.Error(t, err)
}

func TestWebAppPassportUsecase_VerifyRejectsTamperedToken(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	token := signTestWebAppPassport(t, uc, grantTestPublic(t, uc, setting, "", ""))
	parts := strings.Split(token, ".")
	require.Len(t, parts, 3)
	if parts[2][0] == 'A' {
		parts[2] = "B" + parts[2][1:]
	} else {
		parts[2] = "A" + parts[2][1:]
	}

	_, err := uc.Verify(strings.Join(parts, "."), setting.ID)

	require.Error(t, err)
}

func TestWebAppPassportUsecase_VerifyRejectsExpiredToken(t *testing.T) {
	uc := newTestWebAppPassportUsecase(t)
	setting := newTestWebAppPassportSetting()
	keys, err := jws.NewKeySetFromSharedSecret(webAppPassportTestSigningKey)
	require.NoError(t, err)
	token, err := jws.Sign(keys, jws.NewClaims(
		jws.AudWebAppPassportPrefix+setting.ID.String(),
		-time.Second,
		WebAppPassportClaims{
			TenantID:      setting.TenantID,
			AppID:         setting.AppID,
			EnvironmentID: setting.EnvironmentID,
			Sub:           webAppPassportSubject,
			EndUserID:     uuid.New(),
			AuthType:      "public",
		},
	))
	require.NoError(t, err)

	_, err = uc.Verify(token, setting.ID)

	require.Error(t, err)
}

func passportExpiry(t *testing.T, passport string) int64 {
	t.Helper()
	claims := jwt.MapClaims{}
	_, _, err := jwt.NewParser().ParseUnverified(passport, claims)
	require.NoError(t, err)
	expiresAt, ok := claims["exp"].(float64)
	require.True(t, ok)
	return int64(expiresAt)
}
