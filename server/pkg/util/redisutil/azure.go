package redisutil

import (
	"fmt"

	commonconf "github.com/langgenius/dify-enterprise/pkg/apis/common"
	entraid "github.com/redis/go-redis-entraid"
	goredis "github.com/redis/go-redis/v9"
	goredisauth "github.com/redis/go-redis/v9/auth"
)

// newEntraIDCredentialsProvider creates a StreamingCredentialsProvider that
// authenticates to Azure Cache for Redis using Entra ID (managed identity).
//
// It relies on DefaultAzureCredential, which transparently supports:
//   - System-assigned managed identity (zero config in Azure)
//   - User-assigned managed identity (set AZURE_CLIENT_ID)
//   - Azure CLI / VS Code credentials (local development)
//
// The caller must ensure TLS is enabled — Azure Cache for Redis requires it.
func newEntraIDCredentialsProvider() (goredisauth.StreamingCredentialsProvider, error) {
	provider, err := entraid.NewDefaultAzureCredentialsProvider(
		entraid.DefaultAzureCredentialsProviderOptions{},
	)
	if err != nil {
		return nil, fmt.Errorf("failed to create Azure Entra ID credentials provider for Redis: %w", err)
	}
	return provider, nil
}

// newClientFromDSNWithEntraID parses a Redis DSN for address and TLS info,
// then creates a client that authenticates via Azure Entra ID streaming
// credentials instead of the static password in the DSN.
func newClientFromDSNWithEntraID(dsn string, ping bool) (goredis.UniversalClient, error) {
	provider, err := newEntraIDCredentialsProvider()
	if err != nil {
		return nil, err
	}

	// Parse the DSN to extract address and TLS settings.
	opt, err := goredis.ParseURL(dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to parse Redis DSN for EntraID: %w", err)
	}

	// Replace static credentials with the streaming provider.
	opt.Username = ""
	opt.Password = ""
	opt.StreamingCredentialsProvider = provider

	// Azure Cache for Redis mandates TLS.
	if opt.TLSConfig == nil {
		opt.TLSConfig = newTLSConfig()
	}

	applyDSNDefaults(opt)

	client := goredis.NewClient(opt)
	if ping {
		if err := testConnectionWithRetry(client); err != nil {
			return nil, err
		}
	}
	return client, nil
}

// applyEntraIDToFailoverOptions patches a FailoverOptions in-place to use
// Azure Entra ID streaming credentials, clearing static username/password
// and forcing TLS.
func applyEntraIDToFailoverOptions(opts *goredis.FailoverOptions) error {
	provider, err := newEntraIDCredentialsProvider()
	if err != nil {
		return err
	}
	patchFailoverOptionsForEntraID(opts, provider)
	return nil
}

// patchFailoverOptionsForEntraID applies EntraID-specific mutations to
// FailoverOptions: clears static creds, sets the streaming provider, and
// forces TLS. Separated from the provider creation so option-building can
// be unit-tested without real Azure credentials.
func patchFailoverOptionsForEntraID(opts *goredis.FailoverOptions, provider goredisauth.StreamingCredentialsProvider) {
	opts.StreamingCredentialsProvider = provider
	opts.Username = ""
	opts.Password = ""
	if opts.TLSConfig == nil {
		opts.TLSConfig = newTLSConfig()
	}
}

// newStandaloneWithEntraID creates a standalone Redis client using Azure Entra
// ID streaming credentials. TLS is forced because Azure Cache for Redis
// mandates encrypted connections.
func newStandaloneWithEntraID(
	host string,
	port int,
	common *commonconf.RedisCommon,
	ping bool,
) (goredis.UniversalClient, error) {
	provider, err := newEntraIDCredentialsProvider()
	if err != nil {
		return nil, err
	}

	opts := buildStandaloneOptionsForEntraID(host, port, common, provider)

	client := goredis.NewClient(opts)
	if ping {
		if err := testConnectionWithRetry(client); err != nil {
			return nil, err
		}
	}
	return client, nil
}

// buildStandaloneOptionsForEntraID constructs the goredis.Options for a
// standalone Azure Redis connection. Separated from client creation so
// option-building can be unit-tested without real Azure credentials.
func buildStandaloneOptionsForEntraID(
	host string,
	port int,
	common *commonconf.RedisCommon,
	provider goredisauth.StreamingCredentialsProvider,
) *goredis.Options {
	return &goredis.Options{
		Addr:                         fmt.Sprintf("%s:%d", host, port),
		DB:                           int(common.GetDb()),
		StreamingCredentialsProvider: provider,
		TLSConfig:                    newTLSConfig(),
		WriteTimeout:                 durationOr(common.GetWriteTimeout().AsDuration(), defaultWriteTimeout),
		ReadTimeout:                  durationOr(common.GetReadTimeout().AsDuration(), defaultReadTimeout),
		DialTimeout:                  durationOr(common.GetDialTimeout().AsDuration(), defaultDialTimeout),
		MaxRetries:                   intOr(int(common.GetMaxRetries()), defaultMaxRetries),
		MinRetryBackoff:              defaultMinRetryBackoff,
		MaxRetryBackoff:              defaultMaxRetryBackoff,
		PipelinePoolSize:             pipelinePoolSizeShared,
	}
}
