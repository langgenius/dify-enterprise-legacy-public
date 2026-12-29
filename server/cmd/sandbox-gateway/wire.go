//go:build wireinject

// The build tag makes sure the stub is not built in the final build.

package main

import (
	"log/slog"

	"github.com/go-kratos/kratos/v3"
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/biz"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/server"
	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/service"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
)

// wireApp init kratos application.
func wireApp(bootstrap.ServiceInfo, *conf.Server, *slog.Logger) (*kratos.App, func(), error) {
	panic(wire.Build(
		provideRestConfig,
		server.ProviderSet,
		biz.ProviderSet,
		service.ProviderSet,
		newApp,
	))
}
