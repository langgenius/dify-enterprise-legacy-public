package redisutil

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/redis/go-redis/v9"
)

var (
	ErrorLockAlreadyExists = errors.Conflict("DISTRIBUTED_LOCK_ALREADY_EXISTS", "lock already exists")
)

type DifyRedis struct {
	client redis.UniversalClient
}

func NewDifyRedis(client redis.UniversalClient) *DifyRedis {
	return &DifyRedis{client: client}
}

func (w *DifyRedis) Client() redis.UniversalClient {
	return w.client
}

func (w *DifyRedis) Close() error {
	return w.client.Close()
}

// Strings - removed thin wrapper, use Client().Get().Result() directly

func (w *DifyRedis) Set(ctx context.Context, key string, value string, ttl time.Duration, onlyIfNotExists ...bool) (bool, error) {
	onlyIfNotExistsFlag := false
	if len(onlyIfNotExists) > 0 {
		onlyIfNotExistsFlag = onlyIfNotExists[0]
	}

	if onlyIfNotExistsFlag {
		return w.client.SetNX(ctx, key, value, ttl).Result()
	}

	err := w.client.Set(ctx, key, value, ttl).Err()
	return true, err
}

func (w *DifyRedis) DelKeys(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	return w.client.Del(ctx, keys...).Err()
}

var globMetacharacterEscaper = strings.NewReplacer(
	`\`, `\\`,
	`*`, `\*`,
	`?`, `\?`,
	`[`, `\[`,
	`]`, `\]`,
)

// EscapeGlobLiteral escapes Redis glob metacharacters (\, *, ?, [, ]) in s so
// it matches only itself when embedded in a SCAN/KEYS MATCH pattern built
// from untrusted input.
func EscapeGlobLiteral(s string) string {
	return globMetacharacterEscaper.Replace(s)
}

func (w *DifyRedis) DeleteKeysByPattern(ctx context.Context, pattern string) error {
	const scanBatchSize = 100
	cursor := uint64(0)
	for {
		keys, nextCursor, err := w.client.Scan(ctx, cursor, pattern, scanBatchSize).Result()
		if err != nil {
			return err
		}
		if err := w.DelKeys(ctx, keys...); err != nil {
			return err
		}
		if nextCursor == 0 {
			break
		}
		cursor = nextCursor
	}
	return nil
}

// DistributedLock provides a robust distributed locking mechanism
type DistributedLock struct {
	client     redis.UniversalClient
	key        string
	identifier string
	ttl        time.Duration
}

func (w *DifyRedis) NewDistributedLock(key string, ttl time.Duration) *DistributedLock {
	return &DistributedLock{
		client:     w.client,
		key:        key,
		identifier: generateUniqueValue(),
		ttl:        ttl,
	}
}

// NewDistributedLockWithIdentifier creates a lock with a specific identifier (useful for cross-process lock management)
func (w *DifyRedis) NewDistributedLockWithIdentifier(key string, identifier string, ttl time.Duration) *DistributedLock {
	return &DistributedLock{
		client:     w.client,
		key:        key,
		identifier: identifier,
		ttl:        ttl,
	}
}

// GetLockIdentifier retrieves the current lock identifier for a given key
func (w *DifyRedis) GetLockIdentifier(ctx context.Context, key string) (string, error) {
	return w.client.Get(ctx, key).Result()
}

func (dl *DistributedLock) Lock(ctx context.Context) error {
	success, err := dl.client.SetNX(ctx, dl.key, dl.identifier, dl.ttl).Result()
	if err != nil {
		return err
	}
	if !success {
		return ErrorLockAlreadyExists
	}
	return nil
}

func (dl *DistributedLock) Unlock(ctx context.Context) error {
	// Use Lua script to ensure we only delete our own lock
	script := `
		if redis.call("get", KEYS[1]) == ARGV[1] then
			return redis.call("del", KEYS[1])
		else
			return 0
		end
	`
	return dl.client.Eval(ctx, script, []string{dl.key}, dl.identifier).Err()
}

func (dl *DistributedLock) Extend(ctx context.Context, ttl time.Duration) error {
	_, err := dl.ExtendWithOwnership(ctx, ttl)
	return err
}

func (dl *DistributedLock) ExtendWithOwnership(ctx context.Context, ttl time.Duration) (bool, error) {
	script := `
		if redis.call("get", KEYS[1]) == ARGV[1] then
			return redis.call("expire", KEYS[1], ARGV[2])
		else
			return 0
		end
	`
	extended, err := dl.client.Eval(ctx, script, []string{dl.key}, dl.identifier, int(ttl.Seconds())).Int64()
	if err != nil {
		return false, err
	}
	return extended == 1, nil
}

// Cache provides a dedicated cache interface with automatic expiration
type Cache struct {
	client redis.UniversalClient
}

// NewCache creates a new cache instance
func (w *DifyRedis) NewCache() *Cache {
	return &Cache{client: w.client}
}

// Set stores a value in cache with TTL
func (c *Cache) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}

// Get retrieves a value from cache
func (c *Cache) Get(ctx context.Context, key string) (string, error) {
	return c.client.Get(ctx, key).Result()
}

func (c *Cache) GetDel(ctx context.Context, key string) (string, error) {
	res, err := c.client.Get(ctx, key).Result()
	if err != nil {
		return "", err
	}
	_, err = c.client.Del(ctx, key).Result()
	return res, err
}

// GetOrSet retrieves a value from cache, or sets it using the provided setter function
func (c *Cache) GetOrSet(ctx context.Context, key string, ttl time.Duration, setter func() (string, error)) (string, error) {
	// Try to get from cache first
	value, err := c.client.Get(ctx, key).Result()
	if err == nil {
		return value, nil
	}

	value, err = setter()
	if err != nil {
		return "", err
	}

	// Set in cache
	if err := c.client.Set(ctx, key, value, ttl).Err(); err != nil {
		return "", err
	}

	return value, nil
}

// GetOrDefault retrieves a value from cache, or returns the default value if not found
func (c *Cache) GetOrDefault(ctx context.Context, key string, defaultValue string) (string, error) {
	value, err := c.client.Get(ctx, key).Result()
	if err == nil {
		return value, nil
	}
	return defaultValue, nil
}

// Revoke removes a key from cache
func (c *Cache) Revoke(ctx context.Context, key string) error {
	return c.client.Del(ctx, key).Err()
}

// Exists checks if a key exists in cache
func (c *Cache) Exists(ctx context.Context, key string) (bool, error) {
	result, err := c.client.Exists(ctx, key).Result()
	return result > 0, err
}

// SetMultiple stores multiple key-value pairs with the same TTL
func (c *Cache) SetMultiple(ctx context.Context, pairs map[string]string, ttl time.Duration) error {
	pipe := c.client.Pipeline()
	for key, value := range pairs {
		pipe.Set(ctx, key, value, ttl)
	}
	_, err := pipe.Exec(ctx)
	return err
}

// GetMultiple retrieves multiple values from cache
func (c *Cache) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	if len(keys) == 0 {
		return make(map[string]string), nil
	}

	pipe := c.client.Pipeline()
	cmds := make(map[string]*redis.StringCmd)

	for _, key := range keys {
		cmds[key] = pipe.Get(ctx, key)
	}

	_, err := pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return nil, err
	}

	result := make(map[string]string)
	for key, cmd := range cmds {
		if val, err := cmd.Result(); err == nil {
			result[key] = val
		}
	}

	return result, nil
}

// RevokeMultiple removes multiple keys from cache
func (c *Cache) RevokeMultiple(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	return c.client.Del(ctx, keys...).Err()
}

// ExtendTTL extends the TTL of an existing key
func (c *Cache) ExtendTTL(ctx context.Context, key string, ttl time.Duration) error {
	return c.client.Expire(ctx, key, ttl).Err()
}

// GetTTL returns the remaining TTL of a key
func (c *Cache) GetTTL(ctx context.Context, key string) (time.Duration, error) {
	return c.client.TTL(ctx, key).Result()
}

// JSON Methods - Auto marshal/unmarshal support

// SetJSON stores a Go object as JSON in cache with TTL
func (c *Cache) SetJSON(ctx context.Context, key string, value any, ttl time.Duration) error {
	jsonData, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("failed to marshal value to JSON: %w", err)
	}
	return c.client.Set(ctx, key, string(jsonData), ttl).Err()
}

// GetJSON retrieves a JSON value from cache and unmarshals it into the provided object
func (c *Cache) GetJSON(ctx context.Context, key string, dest any) error {
	jsonStr, err := c.client.Get(ctx, key).Result()
	if err != nil {
		return err
	}

	if err := json.Unmarshal([]byte(jsonStr), dest); err != nil {
		return fmt.Errorf("failed to unmarshal JSON: %w", err)
	}

	return nil
}

// GetOrSetJSON retrieves a JSON value from cache, or sets it using the provided setter function
func (c *Cache) GetOrSetJSON(ctx context.Context, key string, dest any, ttl time.Duration, setter func() (any, error)) error {
	// Try to get from cache first
	err := c.GetJSON(ctx, key, dest)
	if err == nil {
		return nil
	}

	// If not found or other error, call setter
	value, err := setter()
	if err != nil {
		return err
	}

	// Set in cache
	if err := c.SetJSON(ctx, key, value, ttl); err != nil {
		return err
	}

	// Unmarshal the value we just set into dest
	return c.GetJSON(ctx, key, dest)
}

// GetOrDefaultJSON retrieves a JSON value from cache, or returns the default value if not found
func (c *Cache) GetOrDefaultJSON(ctx context.Context, key string, dest any, defaultValue any) error {
	err := c.GetJSON(ctx, key, dest)
	if err == nil {
		return nil
	}

	// If not found, set the default value
	if err := c.SetJSON(ctx, key, defaultValue, 0); err != nil {
		return err
	}

	// Unmarshal the default value into dest
	return c.GetJSON(ctx, key, dest)
}

// SetMultipleJSON stores multiple key-object pairs as JSON with the same TTL
func (c *Cache) SetMultipleJSON(ctx context.Context, pairs map[string]any, ttl time.Duration) error {
	pipe := c.client.Pipeline()

	for key, value := range pairs {
		jsonData, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("failed to marshal value for key %s: %w", key, err)
		}
		pipe.Set(ctx, key, string(jsonData), ttl)
	}

	_, err := pipe.Exec(ctx)
	return err
}

// GetMultipleJSON retrieves multiple JSON values from cache
func (c *Cache) GetMultipleJSON(ctx context.Context, keys []string, destMap map[string]any) error {
	if len(keys) == 0 {
		return nil
	}

	pipe := c.client.Pipeline()
	cmds := make(map[string]*redis.StringCmd)

	for _, key := range keys {
		cmds[key] = pipe.Get(ctx, key)
	}

	_, err := pipe.Exec(ctx)
	if err != nil && err != redis.Nil {
		return err
	}

	for key, cmd := range cmds {
		jsonStr, err := cmd.Result()
		if err == nil {
			var value any
			if err := json.Unmarshal([]byte(jsonStr), &value); err == nil {
				destMap[key] = value
			}
		}
	}

	return nil
}

// Rate Limiting
func (w *DifyRedis) RateLimit(ctx context.Context, key string, limit int64, window time.Duration) (bool, error) {
	script := `
		local key = KEYS[1]
		local limit = tonumber(ARGV[1])
		local window = tonumber(ARGV[2])
		local current = redis.call('INCR', key)
		if current == 1 then
			redis.call('EXPIRE', key, window)
		end
		return current <= limit
	`

	result, err := w.client.Eval(ctx, script, []string{key}, limit, int(window.Seconds())).Result()
	if err != nil {
		return false, err
	}

	return result.(int64) == 1, nil
}

var reserveSlotScript = redis.NewScript(`
redis.call("ZREMRANGEBYSCORE", KEYS[1], "-inf", ARGV[2])
if redis.call("ZCARD", KEYS[1]) >= tonumber(ARGV[3]) then
  return 0
end
redis.call("ZADD", KEYS[1], ARGV[1], ARGV[4])
redis.call("EXPIRE", KEYS[1], ARGV[5])
return 1
`)

// SlidingWindowRateLimiter provides sliding window rate limiting functionality
type SlidingWindowRateLimiter struct {
	client redis.UniversalClient
	key    string
	limit  int64
	window time.Duration
}

// NewSlidingWindowRateLimiter creates a new sliding window rate limiter
func (w *DifyRedis) NewSlidingWindowRateLimiter(key string, limit int64, window time.Duration) *SlidingWindowRateLimiter {
	return &SlidingWindowRateLimiter{
		client: w.client,
		key:    key,
		limit:  limit,
		window: window,
	}
}

// Reserve atomically takes a slot in the window. It returns the slot to pass to Release,
// or false when the limit has been reached.
func (swrl *SlidingWindowRateLimiter) Reserve(ctx context.Context) (string, bool, error) {
	now := time.Now().Unix()
	windowSeconds := int64(swrl.window.Seconds())
	slot := generateUniqueValue()

	reserved, err := reserveSlotScript.Run(ctx, swrl.client, []string{swrl.key},
		now, now-windowSeconds, swrl.limit, slot, windowSeconds).Bool()
	if err != nil {
		return "", false, err
	}
	return slot, reserved, nil
}

// Release gives back a slot taken by Reserve
func (swrl *SlidingWindowRateLimiter) Release(ctx context.Context, slot string) error {
	return swrl.client.ZRem(ctx, swrl.key, slot).Err()
}

// GetCurrentCount returns the current number of requests in the sliding window
func (swrl *SlidingWindowRateLimiter) GetCurrentCount(ctx context.Context) (int64, error) {
	now := time.Now().Unix()
	windowStart := now - int64(swrl.window.Seconds())

	// Remove old entries
	err := swrl.client.ZRemRangeByScore(ctx, swrl.key, "0", fmt.Sprintf("%d", windowStart)).Err()
	if err != nil {
		return 0, err
	}

	// Count current entries
	return swrl.client.ZCard(ctx, swrl.key).Result()
}

// Reset clears all entries from the sliding window
func (swrl *SlidingWindowRateLimiter) Reset(ctx context.Context) error {
	return swrl.client.Del(ctx, swrl.key).Err()
}

// Circuit Breaker
type CircuitBreaker struct {
	client           redis.UniversalClient
	key              string
	failureThreshold int
	timeout          time.Duration
}

func (w *DifyRedis) NewCircuitBreaker(key string, failureThreshold int, timeout time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		client:           w.client,
		key:              key,
		failureThreshold: failureThreshold,
		timeout:          timeout,
	}
}

func (cb *CircuitBreaker) Call(ctx context.Context, fn func() error) error {
	state, err := cb.getState(ctx)
	if err != nil {
		return err
	}

	if state == "open" {
		return fmt.Errorf("circuit breaker is open")
	}

	err = fn()
	if err != nil {
		cb.recordFailure(ctx)
		return err
	}

	cb.recordSuccess(ctx)
	return nil
}

func (cb *CircuitBreaker) getState(ctx context.Context) (string, error) {
	state, err := cb.client.Get(ctx, cb.key+":state").Result()
	if err == redis.Nil {
		return "closed", nil
	}
	return state, err
}

func (cb *CircuitBreaker) recordFailure(ctx context.Context) {
	cb.client.Incr(ctx, cb.key+":failures")
	failures, _ := cb.client.Get(ctx, cb.key+":failures").Int64()

	if failures >= int64(cb.failureThreshold) {
		cb.client.Set(ctx, cb.key+":state", "open", cb.timeout)
		cb.client.Set(ctx, cb.key+":failures", "0", cb.timeout)
	}
}

func (cb *CircuitBreaker) recordSuccess(ctx context.Context) {
	cb.client.Set(ctx, cb.key+":failures", "0", cb.timeout)
	cb.client.Set(ctx, cb.key+":state", "closed", cb.timeout)
}

// Message Queue
func (w *DifyRedis) PublishMessage(ctx context.Context, queue string, message string) error {
	return w.client.LPush(ctx, queue, message).Err()
}

func (w *DifyRedis) ConsumeMessage(ctx context.Context, queue string, timeout time.Duration) (string, error) {
	result, err := w.client.BRPop(ctx, timeout, queue).Result()
	if err != nil {
		return "", err
	}
	if len(result) < 2 {
		return "", fmt.Errorf("invalid message format")
	}
	return result[1], nil
}

func (w *DifyRedis) ConsumeMessages(ctx context.Context, queue string, count int64) ([]string, error) {
	var messages []string
	for range count {
		message, err := w.client.RPop(ctx, queue).Result()
		if err == redis.Nil {
			break
		}
		if err != nil {
			return messages, err
		}
		messages = append(messages, message)
	}
	return messages, nil
}

// Session Management
func (w *DifyRedis) CreateSession(ctx context.Context, sessionID string, data map[string]string, ttl time.Duration) error {
	key := "session:" + sessionID
	return w.client.HSet(ctx, key, data).Err()
}

func (w *DifyRedis) GetSession(ctx context.Context, sessionID string) (map[string]string, error) {
	key := "session:" + sessionID
	return w.client.HGetAll(ctx, key).Result()
}

func (w *DifyRedis) UpdateSession(ctx context.Context, sessionID string, field string, value string) error {
	key := "session:" + sessionID
	return w.client.HSet(ctx, key, field, value).Err()
}

func (w *DifyRedis) DeleteSession(ctx context.Context, sessionID string) error {
	key := "session:" + sessionID
	return w.client.Del(ctx, key).Err()
}

func (w *DifyRedis) ExtendSession(ctx context.Context, sessionID string, ttl time.Duration) error {
	key := "session:" + sessionID
	return w.client.Expire(ctx, key, ttl).Err()
}

// Leaderboard
func (w *DifyRedis) AddToLeaderboard(ctx context.Context, leaderboard string, member string, score float64) error {
	return w.client.ZAdd(ctx, leaderboard, redis.Z{Score: score, Member: member}).Err()
}

func (w *DifyRedis) GetLeaderboard(ctx context.Context, leaderboard string, start, stop int64) ([]redis.Z, error) {
	return w.client.ZRevRangeWithScores(ctx, leaderboard, start, stop).Result()
}

func (w *DifyRedis) GetRank(ctx context.Context, leaderboard string, member string) (int64, error) {
	return w.client.ZRevRank(ctx, leaderboard, member).Result()
}

// Counter with automatic expiration
func (w *DifyRedis) IncrementCounter(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	script := `
		local key = KEYS[1]
		local ttl = ARGV[1]
		local current = redis.call('INCR', key)
		if current == 1 then
			redis.call('EXPIRE', key, ttl)
		end
		return current
	`

	result, err := w.client.Eval(ctx, script, []string{key}, int(ttl.Seconds())).Result()
	if err != nil {
		return 0, err
	}

	return result.(int64), nil
}

func generateUniqueValue() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), rand.Int63())
}
