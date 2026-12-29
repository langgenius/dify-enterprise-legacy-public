package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/transport"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/service"
	"github.com/langgenius/dify-enterprise/pkg/auth"
)

type environmentWebAppSettingRepo struct {
	biz.EnvironmentWebAppSettingRepo
	setting *biz.EnvironmentWebAppSetting
}

func (r environmentWebAppSettingRepo) GetByAppCode(_ context.Context, appCode string) (*biz.EnvironmentWebAppSetting, error) {
	if appCode != r.setting.AppCode {
		return nil, biz.ErrEnvironmentWebAppSettingNotFound
	}
	return r.setting, nil
}

type environmentWebAppAuthorizer struct{}

type environmentWebAppEndUserRepo struct{}

func (environmentWebAppEndUserRepo) GetEndUserByID(
	_ context.Context,
	tenantID, appID, endUserID uuid.UUID,
) (*biz.WebAppEndUser, error) {
	return &biz.WebAppEndUser{
		ID: endUserID, TenantID: tenantID, AppID: appID, Type: biz.EndUserTypeBrowser,
	}, nil
}

func (environmentWebAppEndUserRepo) GetOrCreateEndUserByType(
	_ context.Context,
	params biz.GetOrCreateEndUserByTypeParams,
) (*biz.WebAppEndUser, error) {
	return &biz.WebAppEndUser{
		ID: uuid.New(), TenantID: params.TenantID, AppID: params.AppID,
		Type: params.Type, SessionID: params.UserID, IsAnonymous: params.IsAnonymous,
	}, nil
}

func (environmentWebAppAuthorizer) IsActiveTenantMember(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, nil
}

func (environmentWebAppAuthorizer) IsAccountInAnyGroup(context.Context, uuid.UUID, []uuid.UUID) (bool, error) {
	return false, nil
}

func TestPublicCredentialReader_RejectsMissingTransportContext(t *testing.T) {
	credentials, err := NewPublicCredentialReader().Credentials(t.Context())

	require.Error(t, err)
	require.Empty(t, credentials)
	require.EqualError(t, err, "kratos server transport context is required")
}

func TestPublicCredentialReader_UsesExternalLoginCookie(t *testing.T) {
	header := transport.Header(headerCarrier{})
	header.Set("Authorization", "Bearer internal-login-token")
	header.Set("Cookie", "__Host-"+auth.CookieWebAccessToken+"=external-login-token")
	ctx := transport.NewServerContext(t.Context(), fakeTransport{header: header})

	credentials, err := NewPublicCredentialReader().Credentials(ctx)

	require.NoError(t, err)
	require.Equal(t, "Bearer external-login-token", credentials.Authorization)
}

func TestWebAppPublicHTTPServerBindsCanonicalRouteIdentity(t *testing.T) {
	setting := &biz.EnvironmentWebAppSetting{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
		AppCode:       "web-app",
		Enabled:       true,
		Mode:          access.ModePublic,
	}
	passports, err := biz.NewWebAppPassportUsecase(
		biz.WebAppPassportSigningKey("environment-webapp-passport-key"),
		biz.DifyWebAppLoginSigningKey("environment-webapp-login-key"),
		biz.WebAppPassportTTL(time.Hour),
		environmentWebAppEndUserRepo{},
	)
	require.NoError(t, err)
	settings := environmentWebAppSettingRepo{setting: setting}
	access := biz.NewWebAppAccessUsecase(settings, passports, environmentWebAppAuthorizer{})
	publicService := service.NewWebAppPublicService(access, NewPublicCredentialReader(), nil, nil, nil, service.WebAppUploadLimits{})
	server := kratoshttp.NewServer()
	v1.RegisterWebAppPublicServiceHTTPServer(server, publicService)
	request := httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/api/environment/%s/passport", setting.AppCode),
		nil,
	)
	response := httptest.NewRecorder()

	server.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	var body map[string]string
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	require.NotEmpty(t, body["access_token"])

	passport := body["access_token"]
	request = httptest.NewRequest(
		http.MethodGet,
		fmt.Sprintf("/api/environment/%s/webapp/permission?appId=%s", setting.AppCode, setting.AppID),
		nil,
	)
	request.Header.Set("X-App-Passport", passport)
	response = httptest.NewRecorder()

	server.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	var permission map[string]bool
	require.NoError(t, json.NewDecoder(response.Body).Decode(&permission))
	require.True(t, permission["result"])
}
