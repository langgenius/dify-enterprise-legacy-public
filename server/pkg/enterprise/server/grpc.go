package server

import (
	"fmt"
	"log/slog"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	"github.com/go-kratos/kratos/v3/transport/grpc"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/consoleauth"
	appdeployserver "github.com/langgenius/dify-enterprise/pkg/appdeploy/server"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/observability/metrics"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"
)

func NewGRPCServer(c *conf.Server, logger *slog.Logger, appDeploy *appdeployserver.Registrar, appDeployControlAuth *appdeployserver.ControlAuthMiddleware, appDeployConsoleAuth *consoleauth.Middleware) *grpc.Server {
	var opts = []grpc.ServerOption{
		grpc.Middleware(
			recovery.Recovery(),
			obstrace.Middleware(),
			metrics.REDMetrics(),
			validate.Validator(),
			logmw.Server(logger),
			selector.Server(auth.FromCookieOrHeader().WithKey(c.Dify.SecretKey).WithVerifier(auth.ValidateDifyToken).WithValidateCsrf(true).AsMiddleware()).Match(NewDifyUserRouterList()).Build(),
			selector.Server(appDeployConsoleAuth.AsMiddleware()).Match(consoleauth.Matcher()).Build(),
			selector.Server(appDeployControlAuth.ControlTokenAuth()).Match(appdeployserver.RunnerControlAuthMatcher()).Build(),
			selector.Server(appdeployserver.NoStoreMiddleware()).Match(appdeployserver.NoStoreMatcher()).Build(),
		),
		// grpc.Middleware above is unary-only, so streaming RPCs (FetchRevisionBundle)
		// get none of recovery/trace/metrics/validate/log/no-store -- this raw
		// interceptor is their whole policy chain. grpc.StreamMiddleware is not an
		// alternative: kratos v3.0.0 discards the chained handler it builds.
		grpc.StreamInterceptor(appDeployControlAuth.ControlTokenStreamAuth()),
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
	appDeploy.RegisterGRPC(srv)
	return srv
}
