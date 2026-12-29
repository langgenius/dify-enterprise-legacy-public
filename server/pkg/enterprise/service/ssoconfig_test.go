package service

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	jwtv5 "github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

type noopTx struct{}

func (noopTx) Commit() error   { return nil }
func (noopTx) Rollback() error { return nil }

type memorySysConfigRepo struct {
	sysconf.SysConfigRepo
	store map[string]string
}

func (m *memorySysConfigRepo) Begin(ctx context.Context) (data.TransactionalRepository[sysconf.SysConfigRepo], error) {
	return m, nil
}
func (m *memorySysConfigRepo) GetTx() data.Transaction  { return noopTx{} }
func (m *memorySysConfigRepo) Unwrap() sysconf.SysConfigRepo { return m }

func (m *memorySysConfigRepo) FindByKey(ctx context.Context, key string) (string, error) {
	v, ok := m.store[key]
	if !ok {
		return "", &ent.NotFoundError{}
	}
	return v, nil
}

func (m *memorySysConfigRepo) SetValue(ctx context.Context, key string, value string, userID string) error {
	m.store[key] = value
	return nil
}

func TestSSOService_UpdateAuthSettings_PreservesProvider(t *testing.T) {
	repo := &memorySysConfigRepo{store: map[string]string{}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	suc := biz.NewSysConfigUsecase(repo, &conf.Server{
		Dify:       &conf.Server_Dify{},
		Enterprise: &conf.Server_Enterprise{},
	}, logger)
	svc := NewSSOService(nil, nil, nil, suc, nil, nil)

	claims := jwtv5.MapClaims{"user_id": "admin-1"}
	ctx := jwtctx.NewContext(context.Background(), &claims)
	_, err := svc.UpdateAuthSettings(ctx, &v1.AuthSettingsReq{
		SsoType: "user",
		SsoSettings: &v1.SSOSettings{
			SsoEnforced:    false,
			SessionTimeout: 7,
			SsoIdpProvider: &v1.SSOIdPProvider{
				Protocol:   "oauth2",
				Provider:   "custom",
				SamlConfig: &v1.SAMLConfig{},
				OidcConfig: &v1.OIDCConfig{},
				Oauth2Config: &v1.OAuth2Config{
					ClientId:     "client-id",
					ClientSecret: "client-secret",
					AuthUrl:      "https://idp.example.com/authorize",
					TokenUrl:     "https://idp.example.com/token",
					UserinfoUrl:  "https://idp.example.com/userinfo",
					Scopes:       "openid,profile,email",
				},
			},
		},
	})
	require.NoError(t, err)

	raw, ok := repo.store[sysconf.USER_SSO_SETTINGS.Key()]
	require.True(t, ok)
	var saved sysconf.SSOSettings
	require.NoError(t, json.Unmarshal([]byte(raw), &saved))
	assert.Equal(t, "custom", saved.SSOIdPProvider.Provider)
	assert.Equal(t, "oauth2", saved.SSOIdPProvider.Protocol)

	reply, err := svc.GetAuthSettings(ctx, nil)
	require.NoError(t, err)
	assert.Equal(t, "custom", reply.UserSsoSettings.SsoIdpProvider.Provider)
}
