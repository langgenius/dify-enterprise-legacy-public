package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
)

// SSOTokenCacheKeyPrefix is the Redis key prefix for cached IssuedSSOTokens.
const SSOTokenCacheKeyPrefix = "enterprise:sso-issued-token:"

// RedisSSOTokenCache is a Redis-backed SSOTokenCache suitable for
// multi-instance deployments. Cached tokens are JSON-encoded and survive
// process restarts.
type RedisSSOTokenCache struct {
	client redis.UniversalClient
	prefix string
	logger *slog.Logger
}

// NewRedisSSOTokenCache constructs a Redis-backed SSOTokenCache. If prefix is
// empty, SSOTokenCacheKeyPrefix is used. If logger is nil, slog.Default() is used.
func NewRedisSSOTokenCache(client redis.UniversalClient, prefix string, logger *slog.Logger) *RedisSSOTokenCache {
	if prefix == "" {
		prefix = SSOTokenCacheKeyPrefix
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &RedisSSOTokenCache{client: client, prefix: prefix, logger: logger}
}

func (c *RedisSSOTokenCache) key(userID, audience string) string {
	// NUL separator: cannot appear in a URL or UUID, so no collisions.
	return c.prefix + userID + "\x00" + audience
}

// Get returns the cached token or nil. Returns nil on cache miss; non-miss
// errors (connection refused, timeout, decode failure) are logged at Warn so
// operators see Redis-side problems before they convert into IdP rate-limit
// bans from the resulting cache stampede.
func (c *RedisSSOTokenCache) Get(ctx context.Context, userID, audience string) *IssuedSSOToken {
	raw, err := c.client.Get(ctx, c.key(userID, audience)).Bytes()
	if err != nil {
		if !errors.Is(err, redis.Nil) {
			c.logger.Warn("sso token cache: Redis Get error; falling back to fresh IdP refresh",
				"user_id", userID, "error", err)
		}
		return nil
	}
	var tok IssuedSSOToken
	if err := json.Unmarshal(raw, &tok); err != nil {
		c.logger.Warn("sso token cache: malformed cache entry; discarding",
			"user_id", userID, "error", err)
		return nil
	}
	if time.Now().After(tok.ExpiresAt) {
		return nil
	}
	return &tok
}

// Set caches a token for ttl. Zero or negative ttl skips writing. Write
// failures are logged at Warn but not surfaced — the manager already has a
// valid token in hand and will simply refresh again next time.
func (c *RedisSSOTokenCache) Set(ctx context.Context, userID, audience string, token *IssuedSSOToken, ttl time.Duration) {
	if token == nil || ttl <= 0 {
		return
	}
	raw, err := json.Marshal(token)
	if err != nil {
		return
	}
	if err := c.client.Set(ctx, c.key(userID, audience), raw, ttl).Err(); err != nil {
		c.logger.Warn("sso token cache: Redis Set failed; token will not be reused across instances",
			"user_id", userID, "error", err)
	}
}

// Ensure RedisSSOTokenCache implements SSOTokenCache.
var _ SSOTokenCache = (*RedisSSOTokenCache)(nil)
