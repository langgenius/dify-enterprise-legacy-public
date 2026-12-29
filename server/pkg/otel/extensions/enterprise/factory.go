package enterprise

import (
	"context"
	"fmt"

	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/extension"
)

const (
	Version = "dev"
)

func NewFactory() extension.Factory {
	return extension.NewFactory(
		component.MustNewType(Name),
		createDefaultConfig,
		createExtension,
		component.StabilityLevelDevelopment,
	)
}

func createExtension(ctx context.Context, set extension.Settings, cfg component.Config) (extension.Extension, error) {
	config, ok := cfg.(*config)
	if !ok {
		return nil, fmt.Errorf("invalid config type: %T", cfg)
	}
	client, err := redisutil.NewClientFromDSNAuto(config.RedisDsn, false)
	if err != nil {
		return nil, err
	}
	info := bootstrap.NewServiceInfo(Name, Version)
	logger := bootstrap.NewLogger(
		info,
	)

	return &Ext{
		redisClient:      client,
		dataTransferChan: make(chan int64, 2048),
		errorMsgChan:     make(chan string, 256),
		queueSizeChan:    make(chan int, 256),
		epType:           config.EndpointType,
		logger:           logger,
	}, nil
}
