package enforcement

import "context"

// TokenStateReader reports whether a group's token quota is exhausted.
type TokenStateReader interface {
	IsTokenLimitReached(ctx context.Context, groupID string) (bool, error)
}

// TokenReachedCacheKey returns the Redis key caching whether a group's token
// limit is reached. TTL is managed by the consumer (tokenMechanism, 1 minute).
func TokenReachedCacheKey(groupID string) string {
	return "rg:token:reached:" + groupID
}
