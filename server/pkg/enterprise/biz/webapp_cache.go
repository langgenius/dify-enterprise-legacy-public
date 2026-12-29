package biz

import (
    "context"
    "encoding/json"
    "errors"
    "fmt"
    "time"

    "github.com/redis/go-redis/v9"
)

const (
    externallyAccessibleAppsCacheKey = "webapp:ext_app_ids:v1"
    externallyAccessibleAppsCacheTTL = 10 * time.Minute
)

type ExternallyAccessibleAppsCache struct {
    rdb redis.UniversalClient
}

func NewExternallyAccessibleAppsCache(rdb redis.UniversalClient) *ExternallyAccessibleAppsCache {
    return &ExternallyAccessibleAppsCache{rdb: rdb}
}

func (c *ExternallyAccessibleAppsCache) Get(ctx context.Context) ([]string, bool, error) {
    raw, err := c.rdb.Get(ctx, externallyAccessibleAppsCacheKey).Bytes()
    if errors.Is(err, redis.Nil) {
        return nil, false, nil
    }
    if err != nil {
        return nil, false, fmt.Errorf("cache get: %w", err)
    }
    var out []string
    if err := json.Unmarshal(raw, &out); err != nil {
        return nil, false, fmt.Errorf("cache decode: %w", err)
    }
    if out == nil {
        out = []string{}
    }
    return out, true, nil
}

func (c *ExternallyAccessibleAppsCache) Set(ctx context.Context, ids []string) error {
    if ids == nil {
        ids = []string{}
    }
    raw, err := json.Marshal(ids)
    if err != nil {
        return fmt.Errorf("cache encode: %w", err)
    }
    if err := c.rdb.Set(ctx, externallyAccessibleAppsCacheKey, raw, externallyAccessibleAppsCacheTTL).Err(); err != nil {
        return fmt.Errorf("cache set: %w", err)
    }
    return nil
}

func (c *ExternallyAccessibleAppsCache) Del(ctx context.Context) error {
    if err := c.rdb.Del(ctx, externallyAccessibleAppsCacheKey).Err(); err != nil {
        return fmt.Errorf("cache del: %w", err)
    }
    return nil
}
