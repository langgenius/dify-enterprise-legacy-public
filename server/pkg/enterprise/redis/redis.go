package redis

import (
	"log/slog"

	"github.com/google/wire"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	goredis "github.com/redis/go-redis/v9"
)

func NewRedisClient(logger *slog.Logger, cd *conf.Data) (goredis.UniversalClient, func(), error) {
	rdb, err := redisutil.NewClientFromConf(cd.GetRedis(), false)
	if err != nil {
		logger.Error("failed to create redis client", "error", err)
		return nil, nil, err
	}
	cleanup := func() {
		if err := rdb.Close(); err != nil {
			logger.Warn("redis client close failed", "error", err)
		}
	}
	return rdb, cleanup, nil
}

func NewDifyRedis(rdb goredis.UniversalClient) *redisutil.DifyRedis {
	return redisutil.NewDifyRedis(rdb)
}

// ProviderSet is redis providers.
var ProviderSet = wire.NewSet(
	NewRedisClient,
	NewDifyRedis,
)
