package runtime

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/resource-group/enforcement"
	"github.com/redis/go-redis/v9"
)

var rpmTrackingScript = redis.NewScript(`
local count = 0
for i = 1, #KEYS do
  local vals = redis.call("HVALS", KEYS[i])
  for j = 1, #vals do
    count = count + tonumber(vals[j] or "0")
  end
end
redis.call("HINCRBY", KEYS[#KEYS], ARGV[2], 1)
redis.call("EXPIRE", KEYS[#KEYS], ARGV[1])
return count + 1
`)

var rpmRollbackScript = redis.NewScript(`
local count = redis.call("HINCRBY", KEYS[1], ARGV[1], -1)
if count <= 0 then
  redis.call("HDEL", KEYS[1], ARGV[1])
end
return count
`)

var concurrencyTrackingScript = redis.NewScript(`
redis.call("ZREMRANGEBYSCORE", KEYS[1], "-inf", ARGV[2])
redis.call("ZADD", KEYS[1], ARGV[1], ARGV[3])
redis.call("PEXPIRE", KEYS[1], ARGV[4])
return redis.call("ZCARD", KEYS[1])
`)

type rpmMechanism struct {
	redis  redis.UniversalClient
	logger *slog.Logger
}

func newRPMMechanism(rdb redis.UniversalClient, logger *slog.Logger) *rpmMechanism {
	return &rpmMechanism{redis: rdb, logger: logger}
}

func (m *rpmMechanism) Type() v1.LimitType { return v1.LimitType_LIMIT_TYPE_RPM }

func (m *rpmMechanism) Admit(ctx context.Context, req enforcement.AdmissionContext, limit enforcement.Limit) (enforcement.AdmissionResult, error) {
	rpmKeys := rpmWindowKeys(req.GroupID, req.Now.Unix())
	currentBucketKey := rpmKeys[len(rpmKeys)-1]
	rpmTTLSeconds := strconv.FormatInt(int64(rpmKeyTTL/time.Second), 10)
	count, err := rpmTrackingScript.Run(ctx, m.redis, rpmKeys, rpmTTLSeconds, req.AppID).Int64()
	if err != nil {
		return enforcement.AdmissionResult{}, err
	}
	return enforcement.AdmissionResult{
		Admitted: limit.Threshold <= 0 || count <= limit.Threshold,
		Rollback: func() {
			if _, err := rpmRollbackScript.Run(context.Background(), m.redis, []string{currentBucketKey}, req.AppID).Result(); err != nil {
				m.logger.Warn("failed to rollback rpm marker", "key", currentBucketKey, "error", err)
			}
		},
	}, nil
}

type concurrencyMechanism struct {
	redis  redis.UniversalClient
	logger *slog.Logger
}

func newConcurrencyMechanism(rdb redis.UniversalClient, logger *slog.Logger) *concurrencyMechanism {
	return &concurrencyMechanism{redis: rdb, logger: logger}
}

func (m *concurrencyMechanism) Type() v1.LimitType { return v1.LimitType_LIMIT_TYPE_CONCURRENCY }

func (m *concurrencyMechanism) Admit(ctx context.Context, req enforcement.AdmissionContext, limit enforcement.Limit) (enforcement.AdmissionResult, error) {
	groupKey := groupConcurrencyKey(req.GroupID)
	nowMs := req.Now.UnixMilli()
	concurrencyCutoff := strconv.FormatInt(req.Now.Add(-concurrencyTTL).UnixMilli(), 10)

	remove := func() {
		if err := m.redis.ZRem(context.Background(), groupKey, req.Marker).Err(); err != nil {
			m.logger.Warn("failed to remove concurrency marker", "key", groupKey, "error", err)
		}
	}

	count, err := concurrencyTrackingScript.Run(ctx, m.redis, []string{groupKey}, nowMs, concurrencyCutoff, req.Marker, concurrencyScriptTTLMs).Int64()
	if err != nil {
		return enforcement.AdmissionResult{}, err
	}
	return enforcement.AdmissionResult{
		Admitted:      limit.Threshold <= 0 || count <= limit.Threshold,
		Rollback:      remove,
		ReleaseOnDone: remove,
	}, nil
}

const tokenReachedCacheTTL = time.Minute

type tokenMechanism struct {
	redis  redis.UniversalClient
	reader enforcement.TokenStateReader
	logger *slog.Logger
}

func (m *tokenMechanism) Type() v1.LimitType { return v1.LimitType_LIMIT_TYPE_TOKEN }

func (m *tokenMechanism) Admit(ctx context.Context, req enforcement.AdmissionContext, limit enforcement.Limit) (enforcement.AdmissionResult, error) {
	// TRACK action never blocks; skip the lookup entirely.
	if limit.Action == v1.LimitAction_LIMIT_ACTION_TRACK {
		return enforcement.AdmissionResult{Admitted: true}, nil
	}
	cacheKey := enforcement.TokenReachedCacheKey(req.GroupID)
	if val, err := m.redis.Get(ctx, cacheKey).Result(); err == nil {
		return enforcement.AdmissionResult{Admitted: val != "1"}, nil
	} else if !errors.Is(err, redis.Nil) {
		m.logger.Warn("failed to read token reached cache, falling back to DB", "group_id", req.GroupID, "error", err)
	}
	reached, err := m.reader.IsTokenLimitReached(ctx, req.GroupID)
	if err != nil {
		return enforcement.AdmissionResult{}, err
	}
	val := "0"
	if reached {
		val = "1"
	}
	if err := m.redis.Set(ctx, cacheKey, val, tokenReachedCacheTTL).Err(); err != nil {
		m.logger.Warn("failed to cache token reached state", "group_id", req.GroupID, "error", err)
	}
	return enforcement.AdmissionResult{Admitted: !reached}, nil
}
