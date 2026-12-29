package server

import (
	"context"
	"log/slog"
	"net/http"
	"testing"

	adminapi "github.com/langgenius/dify-enterprise/pkg/apis/adminapi/v1"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/middleware"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/service"
	"github.com/stretchr/testify/require"
)

type pluginServiceStub struct {
	v1.UnimplementedPluginManagerPluginServer
}

func (pluginServiceStub) UploadPluginPackage(context.Context, *http.Request, http.ResponseWriter) error {
	return nil
}

func (pluginServiceStub) DownloadCheckDeletion(context.Context, *http.Request, http.ResponseWriter) error {
	return nil
}

func TestNewGRPCServerRegistersInnerService(t *testing.T) {
	server := NewGRPCServer(
		&conf.Server{
			Grpc:          &conf.Server_GRPC{},
			PluginManager: &conf.Server_PluginManager{InnerApiSecretKey: "test-secret"},
		},
		middleware.NewInnerSecretKeyAuthMiddleware(),
		&service.TelemetryService{},
		&service.CredentialService{},
		&service.CredentialTenantJoinService{},
		&service.CredentialPolicyService{},
		&service.InnerService{},
		pluginServiceStub{},
		slog.Default(),
	)

	_, ok := server.GetServiceInfo()["dify.enterprise.api.plugin_manager.PluginManagerInner"]
	require.True(t, ok)
}

func TestInnerApiAuthMatcherIncludesTenantDeclarations(t *testing.T) {
	match := InnerApiAuthMatcher()

	require.True(t, match(context.Background(), v1.PluginManagerInner_GetInstalledToolForTenant_FullMethodName))
	require.False(t, match(context.Background(), v1.PluginManagerTelemetry_Healthz_FullMethodName))
}

func TestCredentialRoutesRequireInnerAuth(t *testing.T) {
	inner, jwt := InnerApiAuthMatcher(), JWTSkipListMatcher()
	for _, operation := range []string{
		adminapi.OperationModelCredentialServiceListEnterpriseCredentials,
		adminapi.OperationModelCredentialServiceListModelCredentials,
		adminapi.OperationModelCredentialServiceSubmitModelCredentialJob,
		adminapi.OperationModelCredentialServiceGetModelCredentialJob,
		adminapi.OperationModelCredentialServiceSubmitToolCredentialJob,
		adminapi.OperationModelCredentialServiceGetToolCredentialJob,
	} {
		require.True(t, inner(t.Context(), operation), operation)
		require.False(t, jwt(t.Context(), operation), operation)
	}
}
