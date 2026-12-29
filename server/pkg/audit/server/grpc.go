package server

import (
	"fmt"
	"log/slog"

	"github.com/go-kratos/kratos/v3/middleware/recovery"
	"github.com/go-kratos/kratos/v3/transport/grpc"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	logmw "github.com/langgenius/dify-enterprise/pkg/util/log"
)

// NewGRPCServer new a gRPC server.
func NewGRPCServer(c *conf.Server, logger *slog.Logger) *grpc.Server {
	var opts = []grpc.ServerOption{
		grpc.Middleware(
			recovery.Recovery(),
			obstrace.Middleware(),
			logmw.Server(logger),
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
	return srv
}
