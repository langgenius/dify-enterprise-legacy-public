package server

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/service"
	"github.com/langgenius/dify-enterprise/pkg/auth"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/middleware/selector"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	"github.com/go-kratos/kratos/v3/transport/http"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	httpUtils "github.com/langgenius/dify-enterprise/pkg/util/http"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"
)

func JWTSkipListMatcher() selector.MatchFunc {
	skipList := make(map[string]struct{})
	skipPrefixes := []string{
		v1.OperationEnterpriseTelemetryHealthz,
	}

	// Add apis that should be skipped from JWT authentication

	return func(ctx context.Context, operation string) bool {
		if _, ok := skipList[operation]; ok {
			return false
		}
		for _, v := range skipPrefixes {
			if strings.HasPrefix(operation, v) {
				return false
			}
		}
		return true
	}
}

// NewHTTPServer new an HTTP server.
func NewHTTPServer(c *conf.Server, auditService *service.AuditService, telemetryService *service.TelemetryService, logger *slog.Logger) *http.Server {
	var opts = []http.ServerOption{
		http.Filter(),

		http.Middleware(
			recovery.Recovery(),
			obstrace.Middleware(),
			validate.Validator(),
			logmw.Server(logger),
			// JWT Middleware
			selector.Server(auth.FromCookieOrHeader().WithKey(c.Audit.EnterpriseJwtToken).WithVerifier(auth.ValidateDynamic).WithValidateCsrf(true).AsMiddleware()).
				Match(JWTSkipListMatcher()).Build(),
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
	v1.RegisterAuditLogHTTPServer(srv, auditService)
	v1.RegisterEnterpriseTelemetryHTTPServer(srv, telemetryService)

	r := srv.Route("/v1/audit")
	r.GET("/logs/download", httpUtils.BuildHttpMiddlewareCompatibleWrapper(auditService.DownloadAuditLogs))
	return srv
}
