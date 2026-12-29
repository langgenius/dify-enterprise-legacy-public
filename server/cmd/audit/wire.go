//go:build wireinject

// The build tag makes sure the stub is not built in the final build.

package main

import (
	"log/slog"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/audit/data"
	"github.com/langgenius/dify-enterprise/pkg/audit/dispenser"
	"github.com/langgenius/dify-enterprise/pkg/audit/redis"
	"github.com/langgenius/dify-enterprise/pkg/audit/server"
	"github.com/langgenius/dify-enterprise/pkg/audit/service"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"

	"github.com/go-kratos/kratos/v3"
	"github.com/google/wire"
)

// wireApp init kratos application.
func wireApp(bootstrap.ServiceInfo, *conf.Server, *conf.Data, *slog.Logger) (*kratos.App, func(), error) {
	panic(wire.Build(
		server.ProviderSet,
		data.ProviderSet,
		biz.ProviderSet,
		service.ProviderSet,
		dispenser.ProviderSet,
		redis.ProviderSet,
		newApp,
	))
}
