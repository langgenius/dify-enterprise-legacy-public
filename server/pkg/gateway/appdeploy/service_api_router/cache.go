package service_api_router

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
)

func (m *Middleware) lookupL2(ctx context.Context, hashedToken string) (apprunnerroute.APITokenResolution, bool, error) {
	if hashedToken == "" {
		return apprunnerroute.APITokenResolution{}, false, nil
	}
	key := apprunnerroute.RouteCacheKey(hashedToken)
	value, err, _ := m.l2Group.Do(key, func() (any, error) {
		return m.lookupL2Key(ctx, key)
	})
	var reply apprunnerroute.APITokenResolution
	if err == nil {
		reply = value.(apprunnerroute.APITokenResolution)
	}
	if errors.Is(err, redis.Nil) {
		return apprunnerroute.APITokenResolution{}, false, nil
	}
	if err != nil {
		return apprunnerroute.APITokenResolution{}, false, err
	}
	return reply, true, nil
}

func (m *Middleware) lookupL2Key(ctx context.Context, key string) (apprunnerroute.APITokenResolution, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, l2LookupTimeout)
	defer cancel()
	raw, err := m.redisCli.Get(lookupCtx, key).Bytes()
	if err != nil {
		return apprunnerroute.APITokenResolution{}, err
	}
	var reply apprunnerroute.APITokenResolution
	if err := json.Unmarshal(raw, &reply); err != nil {
		return apprunnerroute.APITokenResolution{}, fmt.Errorf("appdeploy_service_api_router: decode L2 resolution: %w", err)
	}
	return reply, nil
}
