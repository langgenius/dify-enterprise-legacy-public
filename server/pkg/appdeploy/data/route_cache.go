package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

const routeRevocationKeyPrefix = "apitoken:revocation:"

const routeEpochKeyPrefix = "apitoken:access-generation:"

const deploymentCutoverRouteTTL = 5 * time.Second

var setRouteIfCurrentScript = redis.NewScript(`
local current = redis.call("GET", KEYS[1])
local proposed = tonumber(ARGV[1])
if current and tonumber(current) > proposed then
  return 0
end
redis.call("SET", KEYS[1], ARGV[1])
redis.call("SET", KEYS[2], ARGV[2], "PX", ARGV[3])
return 1
`)

var advanceRouteEpochScript = redis.NewScript(`
local current = redis.call("GET", KEYS[1])
local proposed = tonumber(ARGV[1])
if not current or tonumber(current) < proposed then
  redis.call("SET", KEYS[1], ARGV[1])
end
return 1
`)

type routeCache struct {
	client redis.UniversalClient
	key    []byte
	ttl    time.Duration
}

func NewRouteCache(dr *redisutil.DifyRedis, c *conf.Server) (*routeCache, error) {
	if c == nil || c.Enterprise == nil {
		return nil, fmt.Errorf("route cache: enterprise config is required")
	}
	if c.Enterprise.ApiSecretKey == "" {
		return nil, fmt.Errorf("route cache: enterprise api secret key is required")
	}
	return &routeCache{client: dr.Client(), key: []byte(c.Enterprise.ApiSecretKey), ttl: apprunnerroute.RouteCacheMaxAge}, nil
}

func (c *routeCache) digest(token string) string {
	return apprunnerroute.RouteDigest(string(c.key), token)
}

func (c *routeCache) SetRoute(ctx context.Context, token string, resolution apprunnerroute.APITokenResolution) error {
	if token == "" {
		return nil
	}
	raw, err := json.Marshal(resolution)
	if err != nil {
		return fmt.Errorf("route cache marshal: %w", err)
	}
	routeKey := apprunnerroute.RouteCacheKey(c.digest(token))
	ttl := c.ttl
	if resolution.CutoverDeny {
		ttl = min(ttl, deploymentCutoverRouteTTL)
	}
	route := resolution.Route
	if route == nil || route.TenantID == "" || route.AppID == "" || route.EnvironmentID == "" {
		if err := c.client.Set(ctx, routeKey, raw, ttl).Err(); err != nil {
			return fmt.Errorf("route cache set: %w", err)
		}
		return nil
	}
	if _, err := setRouteIfCurrentScript.Run(
		ctx,
		c.client,
		[]string{routeEpochKeyRaw(route.TenantID, route.AppID, route.EnvironmentID), routeKey},
		resolution.RouteEpoch,
		raw,
		ttl.Milliseconds(),
	).Result(); err != nil {
		return fmt.Errorf("route cache set: %w", err)
	}
	return nil
}

// SetRouteIfAbsent writes only where nothing is cached. A not-found verdict has
// no route epoch to be fenced on, so it must never land on a valid route
// another request primed while it was reading.
func (c *routeCache) SetRouteIfAbsent(ctx context.Context, token string, resolution apprunnerroute.APITokenResolution) error {
	if token == "" {
		return nil
	}
	raw, err := json.Marshal(resolution)
	if err != nil {
		return fmt.Errorf("route cache marshal: %w", err)
	}
	if err := c.client.SetNX(ctx, apprunnerroute.RouteCacheKey(c.digest(token)), raw, c.ttl).Err(); err != nil {
		return fmt.Errorf("route cache set: %w", err)
	}
	return nil
}

func (c *routeCache) RouteEpoch(ctx context.Context, ref biz.DeploymentRef) (int64, error) {
	generation, err := c.client.Get(ctx, routeEpochKey(ref)).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("route cache route epoch: %w", err)
	}
	return generation, nil
}

func (c *routeCache) AdvanceRouteEpoch(ctx context.Context, ref biz.DeploymentRef, generation int64) error {
	if _, err := advanceRouteEpochScript.Run(ctx, c.client, []string{routeEpochKey(ref)}, generation).Result(); err != nil {
		return fmt.Errorf("route cache advance route epoch: %w", err)
	}
	return nil
}

func (c *routeCache) BumpRouteEpoch(ctx context.Context, ref biz.DeploymentRef) error {
	if err := c.client.Incr(ctx, routeEpochKey(ref)).Err(); err != nil {
		return fmt.Errorf("route cache bump route epoch: %w", err)
	}
	return nil
}

func (c *routeCache) InvalidateRoute(ctx context.Context, token string) error {
	return c.invalidateEntry(ctx, c.digest(token))
}

func (c *routeCache) InvalidateEntries(ctx context.Context, entries []string) error {
	for _, entry := range entries {
		if err := c.invalidateEntry(ctx, entry); err != nil {
			return err
		}
	}
	return nil
}

func (c *routeCache) invalidateEntry(ctx context.Context, entry string) error {
	if entry == "" {
		return nil
	}
	if err := c.client.Del(ctx, apprunnerroute.RouteCacheKey(entry)).Err(); err != nil {
		return fmt.Errorf("route cache delete: %w", err)
	}
	return nil
}

func (c *routeCache) PutRevocation(
	ctx context.Context,
	id biz.RouteRevocationID,
	tokens []string,
) ([]string, error) {
	entries := make([]string, 0, len(tokens))
	for _, token := range tokens {
		entries = append(entries, c.digest(token))
	}
	raw, err := json.Marshal(entries)
	if err != nil {
		return nil, fmt.Errorf("route revocation marshal: %w", err)
	}
	if err := c.client.Set(ctx, routeRevocationKey(id), raw, 0).Err(); err != nil {
		return nil, fmt.Errorf("route revocation put: %w", err)
	}
	return entries, nil
}

func (c *routeCache) FindRevocation(ctx context.Context, id biz.RouteRevocationID) ([]string, error) {
	raw, err := c.client.Get(ctx, routeRevocationKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("route revocation find: %w", err)
	}
	var entries []string
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("route revocation unmarshal: %w", err)
	}
	return entries, nil
}

func (c *routeCache) DeleteRevocation(ctx context.Context, id biz.RouteRevocationID) error {
	if err := c.client.Del(ctx, routeRevocationKey(id)).Err(); err != nil {
		return fmt.Errorf("route revocation delete: %w", err)
	}
	return nil
}

func routeRevocationKey(id biz.RouteRevocationID) string {
	return routeRevocationKeyPrefix + string(id)
}

func routeEpochKeyRaw(tenantID, appID, environmentID string) string {
	return routeEpochKeyPrefix + tenantID + ":" + appID + ":" + environmentID
}

func routeEpochKey(ref biz.DeploymentRef) string {
	return routeEpochKeyRaw(ref.TenantID.String(), ref.AppID.String(), ref.EnvironmentID.String())
}

var _ biz.RouteCache = (*routeCache)(nil)
