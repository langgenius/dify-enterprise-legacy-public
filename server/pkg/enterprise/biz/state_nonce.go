package biz

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const stateNonceTTL = 10 * time.Minute

type StateNonceStore interface {
	// Returns (true, nil) on first claim; (false, nil) on collision; non-nil err on transport failure.
	Claim(ctx context.Context, nonce string) (bool, error)
}

var ErrNonceEmpty = errors.New("state_nonce: empty nonce")

type RedisStateNonceStore struct {
	redis *redisutil.DifyRedis
}

func NewRedisStateNonceStore(redis *redisutil.DifyRedis) *RedisStateNonceStore {
	return &RedisStateNonceStore{redis: redis}
}

func (s *RedisStateNonceStore) Claim(ctx context.Context, nonce string) (bool, error) {
	if nonce == "" {
		return false, ErrNonceEmpty
	}
	key := fmt.Sprintf("state_nonce:%s", nonce)
	return s.redis.Set(ctx, key, "1", stateNonceTTL, true)
}

// Test-only: no TTL eviction, single-process only.
type MemoryStateNonceStore struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

func NewMemoryStateNonceStore() *MemoryStateNonceStore {
	return &MemoryStateNonceStore{seen: map[string]struct{}{}}
}

func (s *MemoryStateNonceStore) Claim(_ context.Context, nonce string) (bool, error) {
	if nonce == "" {
		return false, ErrNonceEmpty
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[nonce]; ok {
		return false, nil
	}
	s.seen[nonce] = struct{}{}
	return true, nil
}
