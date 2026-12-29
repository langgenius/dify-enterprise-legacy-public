package server

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	"github.com/go-kratos/kratos/v3/transport/http"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/server/middleware"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/service"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway/v1"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"
)

func HealthSkipMatcher() selector.MatchFunc {
	skipList := []string{
		v1.OperationSandboxHealthServiceHealthz,
	}

	return func(_ context.Context, operation string) bool {
		for _, s := range skipList {
			if strings.HasPrefix(operation, s) {
				return false
			}
		}
		return true
	}
}

// NewHTTPServer creates a new HTTP server.
func NewHTTPServer(
	c *conf.Server,
	sandboxService *service.SandboxService,
	healthService *service.SandboxHealthService,
	proxyRouter *ProxyRouter,
	logger *slog.Logger,
) *http.Server {
	var opts = []http.ServerOption{
		http.Middleware(
			recovery.Recovery(),
			validate.Validator(),
			logmw.Server(logger),
			selector.Server(
				middleware.InnerAPIKeyAuth(c.SandboxGateway.InnerApiSecretKey),
			).Match(HealthSkipMatcher()).Build(),
		),
	}
	if c.Http.Network != "" {
		opts = append(opts, http.Network(c.Http.Network))
	}
	if c.Http.Addr != "" {
		addr := fmt.Sprintf("%s:%d", c.Http.Addr, c.Http.Port)
		opts = append(opts, http.Address(addr))
	}
	if c.Http.Timeout != nil {
		opts = append(opts, http.Timeout(c.Http.Timeout.AsDuration()))
	}
	srv := http.NewServer(opts...)
	v1.RegisterSandboxServiceHTTPServer(srv, sandboxService)
	v1.RegisterSandboxHealthServiceHTTPServer(srv, healthService)
	proxyRouter.RegisterRoutes(srv)

	return srv
}
