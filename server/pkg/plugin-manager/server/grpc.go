package server

import (
	"fmt"
	"log/slog"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/plugin-manager/v1"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	middleware "github.com/langgenius/dify-enterprise/pkg/plugin-manager/middleware"
	"github.com/langgenius/dify-enterprise/pkg/plugin-manager/service"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	"github.com/go-kratos/kratos/v3/transport/grpc"
)

// NewGRPCServer new a gRPC server.
func NewGRPCServer(
	c *conf.Server,
	iskm *middleware.InnerSecretKeyAuthMiddleware,
	telemetry *service.TelemetryService,
	credentialService *service.CredentialService,
	credentialTenantJoinService *service.CredentialTenantJoinService,
	credentialPolicyService *service.CredentialPolicyService,
	innerService *service.InnerService,
	pluginService service.PluginService,
	logger *slog.Logger,
) *grpc.Server {
	var opts = []grpc.ServerOption{
		grpc.Middleware(
			recovery.Recovery(),
			obstrace.Middleware(),
			validate.Validator(),
			logmw.Server(logger),
			selector.Server(
				iskm.InnerApiAuth(c.PluginManager.InnerApiSecretKey),
			).Match(InnerApiAuthMatcher()).Build(),
		),
	}
	if c.Grpc.Network != "" {
		opts = append(opts, grpc.Network(c.Grpc.Network))
	}
	if c.Grpc.Addr != "" {
		addr := fmt.Sprintf("%s:%d", c.Grpc.Addr, c.Grpc.Port)
		opts = append(opts, grpc.Address(addr))
	}
	if c.Grpc.Timeout != nil {
		opts = append(opts, grpc.Timeout(c.Grpc.Timeout.AsDuration()))
	}
	srv := grpc.NewServer(opts...)
	v1.RegisterPluginManagerTelemetryServer(srv, telemetry)
	v1.RegisterPluginManagerCredentialServer(srv, credentialService)
	v1.RegisterPluginManagerCredentialTenantJoinServer(srv, credentialTenantJoinService)
	v1.RegisterPluginManagerCredentialPolicyServer(srv, credentialPolicyService)
	v1.RegisterPluginManagerInnerServer(srv, innerService)
	v1.RegisterPluginManagerPluginServer(srv, pluginService)

	return srv
}
