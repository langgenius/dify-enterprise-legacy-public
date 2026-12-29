package invalidation

import (
	"context"
	"log/slog"

	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	goredis "github.com/redis/go-redis/v9"
)

type Invalidator interface {
	InvalidateAppMemberships(ctx context.Context, appIDs []string)
	InvalidateGroups(ctx context.Context, groupIDs []string)
}

type redisInvalidator struct {
	redis  goredis.UniversalClient
	logger *slog.Logger
}

func NewInvalidator(redisClient goredis.UniversalClient, logger *slog.Logger) Invalidator {
	return &redisInvalidator{redis: redisClient, logger: logger}
}

func (i *redisInvalidator) InvalidateAppMemberships(ctx context.Context, appIDs []string) {
	if i.redis == nil || len(appIDs) == 0 {
		return
	}
	keys := make([]string, 0, len(appIDs))
	seen := make(map[string]struct{}, len(appIDs))
	for _, appID := range appIDs {
		if appID == "" {
			continue
		}
		if _, ok := seen[appID]; ok {
			continue
		}
		seen[appID] = struct{}{}
		keys = append(keys, enforcement.ResolveMembershipCacheKey(appID))
	}
	if len(keys) == 0 {
		return
	}
	if err := i.redis.Del(ctx, keys...).Err(); err != nil {
		i.logger.Warn("failed to invalidate resource-group membership cache", "keys", keys, "error", err)
	}
}

func (i *redisInvalidator) InvalidateGroups(ctx context.Context, groupIDs []string) {
	if i.redis == nil || len(groupIDs) == 0 {
		return
	}
	keys := make([]string, 0, len(groupIDs)*2)
	seen := make(map[string]struct{}, len(groupIDs))
	for _, groupID := range groupIDs {
		if groupID == "" {
			continue
		}
		if _, ok := seen[groupID]; ok {
			continue
		}
		seen[groupID] = struct{}{}
		keys = append(keys,
			enforcement.ResolveGroupStateCacheKey(groupID),
			enforcement.TokenReachedCacheKey(groupID),
		)
	}
	if len(keys) == 0 {
		return
	}
	if err := i.redis.Del(ctx, keys...).Err(); err != nil {
		i.logger.Warn("failed to invalidate resource-group group-state cache", "keys", keys, "error", err)
	}
}

var ProviderSet = wire.NewSet(NewInvalidator)
