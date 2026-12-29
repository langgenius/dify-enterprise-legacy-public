package helper

import (
	"context"

	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/otel/confmap/provider/conv"
	"github.com/langgenius/dify-enterprise/pkg/otel/confmap/provider/watcher"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"go.opentelemetry.io/collector/confmap"
)

func Retrieve(ctx context.Context, datasource common.DataSource, watchFunc confmap.WatcherFunc) (*confmap.Retrieved, error) {
	enterpriseClient, err := data.NewEnterpriseClient(datasource)
	if err != nil {
		return nil, fmt.Errorf("create enterprise client: %w", err)
	}

	sysConfigRepo := sysconf.NewSysConfigRepo(enterpriseClient)
	sysConfig, err := sysconf.GetOrDefaultOtelExporterEndpoint(ctx, sysConfigRepo)
	if err != nil {
		return nil, fmt.Errorf("get system config: %w", err)
	}
	config, err := conv.ToConfig(sysConfig).AsMap()
	if err != nil {
		return nil, fmt.Errorf("convert config to map: %w", err)
	}
	defer func() {
		go watcher.Watch(ctx, sysConfig, enterpriseClient, watchFunc)
	}()
	return confmap.NewRetrieved(config, confmap.WithRetrievedClose(func(ctx context.Context) error {
		return nil
	}))

}
