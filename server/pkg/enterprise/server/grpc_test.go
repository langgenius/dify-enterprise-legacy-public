package server

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
	appdeployserver "github.com/langgenius/dify-enterprise/pkg/appdeploy/server"
)

func TestNewGRPCServerRegistersRunnerControlOnly(t *testing.T) {
	c := &conf.Server{
		Grpc: &conf.Server_GRPC{},
		Dify: &conf.Server_Dify{SecretKey: "test-secret-key"},
	}
	srv := NewGRPCServer(
		c,
		slog.Default(),
		appdeployserver.NewRegistrar(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil),
		&appdeployserver.ControlAuthMiddleware{},
		&consoleauth.Middleware{},
	)

	registered := srv.GetServiceInfo()
	require.NotContains(t, registered, v1.EnterpriseWorkspace_ServiceDesc.ServiceName)
	require.NotContains(t, registered, v1.EnterpriseTelemetry_ServiceDesc.ServiceName)
	require.Contains(t, registered, appdeployv1.RunnerControlService_ServiceDesc.ServiceName)
}
