package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	oss "github.com/langgenius/dify-cloud-kit/oss"
	goredis "github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/cmd/sandbox-gateway/internal/sandboxruntime"
	common "github.com/langgenius/dify-enterprise/pkg/apis/common"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/sandbox-gateway-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/objstore"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

func NewRedisClient(c *conf.Server, logger *slog.Logger) (goredis.UniversalClient, error) {
	if c.Data == nil || c.Data.Redis == nil || c.Data.Redis.GetMode() == "" {
		return nil, fmt.Errorf("redis configuration is required for sandbox inactivity tracking")
	}
	rdb, err := redisutil.NewClientFromConf(c.Data.Redis, true)
	if err != nil {
		return nil, err
	}
	logger.Info("redis connected for sandbox inactivity tracking")
	return rdb, nil
}

func ProvideInactivityTracker(c *conf.Server, rdb goredis.UniversalClient, logger *slog.Logger) *InactivityTracker {
	return NewInactivityTracker(rdb, EffectiveInactiveTTL(c.SandboxGateway), logger)
}

func NewSnapshotStore(c *conf.Server, logger *slog.Logger) oss.OSS {
	hs := c.SandboxGateway.GetHomeSnapshot()
	if hs == nil || !hs.GetEnabled() {
		logger.Info("home snapshot feature disabled")
		return nil
	}
	store, err := objstore.Load(hs.GetStorage())
	if err != nil {
		logger.Error("home snapshot storage is not usable; snapshot ops will return typed errors",
			"error", err)
		return nil
	}
	logger.Info("home snapshot store initialized", "type", store.Type())
	return store
}

// ColdStorageLoader opens the configured backend for cold archive storage.
type ColdStorageLoader func(*common.ObjectStorage) (oss.OSS, error)

func NewColdStorageLoader() ColdStorageLoader { return objstore.Load }

// NewColdStore requires storage for new suspensions and opens it best-effort
// when only existing archives may need to be accessed.
func NewColdStore(c *conf.Server, logger *slog.Logger, load ColdStorageLoader) (*coldStore, error) {
	effective := ResolveOSSColdConfig(c.SandboxGateway)
	if effective.Enabled && strings.TrimSpace(c.SandboxGateway.GetRuntime().GetAuthToken()) == "" {
		return nil, fmt.Errorf("workspace cold storage requires runtime.auth_token")
	}
	if !effective.Enabled && effective.Storage.GetType() == "" {
		return nil, nil
	}
	store, err := openColdStore(effective.Storage, effective.KeyPrefix, effective.MaxConcurrent, load)
	if err == nil {
		return store, nil
	}
	if effective.Enabled {
		return nil, err
	}
	if errors.Is(err, objstore.ErrInvalidConfig) {
		logger.Warn("ignoring invalid cold storage settings while suspension is disabled", "error", err)
		return nil, nil
	}
	logger.Warn("cold storage initialization will be retried on access", "error", err)
	return store, nil
}

func openColdStore(settings *common.ObjectStorage, prefix string, maxConcurrent int32, load ColdStorageLoader) (*coldStore, error) {
	if !IsValidRelativeColdKeyPrefix(prefix) {
		return nil, fmt.Errorf("%w: workspace_cold.oss.key_prefix must be a relative object key prefix", objstore.ErrInvalidConfig)
	}
	prefix = NormalizeColdKeyPrefix(prefix)
	ioCap := max(minColdStoreIORequests, 4*int(max(1, maxConcurrent)))
	store := &coldStore{
		keyPrefix: prefix,
		ioSem:     make(chan struct{}, ioCap),
		open: func() (oss.OSS, error) {
			return load(settings)
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	_, err := store.ensureStorage(ctx)
	return store, err
}

// NewSandboxRuntimeClient shares runtime connection settings across use cases.
func NewSandboxRuntimeClient(c *conf.Server) sandboxruntime.Client {
	hs := c.SandboxGateway.GetHomeSnapshot()
	runtime := c.SandboxGateway.GetRuntime()
	return sandboxruntime.New(sandboxruntime.Options{
		Port:         runtime.GetPort(),
		AuthToken:    runtime.GetAuthToken(),
		MaxSaveBytes: hs.GetMaxSizeBytes(),
		Excludes:     hs.GetExcludes(),
	})
}
