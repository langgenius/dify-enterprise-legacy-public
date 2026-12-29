// Package dbprovider is a confmap provider that loads the collector's dynamic
// configuration from the enterprise database. The scheme is purely a routing
// trigger — all connection parameters are read from the environment by
// common.DataSourceFromEnv, so credentials never pass through a URL (which
// would corrupt passwords containing URL-reserved characters such as '#',
// '@', '?', '/').
package dbprovider

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/otel/confmap/provider/helper"
	"go.opentelemetry.io/collector/confmap"
)

const (
	scheme = "db"
)

type Provider struct {
	logger *slog.Logger
}

func NewFactory() confmap.ProviderFactory {
	return confmap.NewProviderFactory(newProvider)
}

func newProvider(set confmap.ProviderSettings) confmap.Provider {
	return &Provider{
		logger: slog.New(slog.NewTextHandler(os.Stdout, nil)),
	}
}

func (p *Provider) Scheme() string {
	return scheme
}

// Retrieve loads the collector configuration from the enterprise database.
// The uri is only used to route to this provider (must start with "db:");
// all connection parameters come from the environment.
func (p *Provider) Retrieve(ctx context.Context, uri string, watchFunc confmap.WatcherFunc) (*confmap.Retrieved, error) {
	if !strings.HasPrefix(uri, scheme+":") {
		return nil, fmt.Errorf("uri must start with %q", scheme+":")
	}

	datasource, err := common.DataSourceFromEnv()
	if err != nil {
		return nil, err
	}
	return helper.Retrieve(ctx, datasource, watchFunc)
}

func (p *Provider) Shutdown(ctx context.Context) error {
	return nil
}
