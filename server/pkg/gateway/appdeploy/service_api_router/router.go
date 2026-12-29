package service_api_router

import (
	"context"
	"net/http"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/gateway/appdeploy/runtimeproxy"
	"github.com/langgenius/dify-enterprise/pkg/gateway/logging"
)

func (m *Middleware) resolve(ctx context.Context, token string) (*apprunnerroute.CachedRoute, *runtimeproxy.Response) {
	resolution, ok, err := m.lookupL2(ctx, m.hashToken(token))
	if err != nil {
		logging.Logger.Warn("appdeploy_service_api_router: L2 lookup failed",
			"error", err, "token_prefix", safePrefix(token))
		return nil, enterpriseUnavailable()
	}
	if ok {
		return admit(resolution)
	}

	resolution, status, err := m.lookup(ctx, token)
	if err != nil {
		logging.Logger.Warn("appdeploy_service_api_router: lookup failed",
			"error", err, "token_prefix", safePrefix(token))
		return nil, enterpriseUnavailable()
	}

	switch status {
	case http.StatusOK:
		return admit(resolution)
	case http.StatusNotFound:
		return nil, invalidAPIToken()
	default:
		logging.Logger.Warn("appdeploy_service_api_router: enterprise non-ok status",
			"status", status, "token_prefix", safePrefix(token))
		return nil, enterpriseUnavailable()
	}
}

func admit(resolution apprunnerroute.APITokenResolution) (*apprunnerroute.CachedRoute, *runtimeproxy.Response) {
	if resolution.Decision == apprunnerroute.APITokenUnknown {
		return nil, invalidAPIToken()
	}
	if denial, denied := runtimeproxy.DenyAPIToken(resolution.Decision); denied {
		return nil, &denial
	}
	if resolution.Route == nil {
		return nil, enterpriseUnavailable()
	}
	return resolution.Route, nil
}

func invalidAPIToken() *runtimeproxy.Response {
	return &runtimeproxy.Response{
		Status:  http.StatusUnauthorized,
		Code:    runtimeproxy.CodeTokenInvalid,
		Message: "invalid api token",
	}
}

func enterpriseUnavailable() *runtimeproxy.Response {
	response := runtimeproxy.EnterpriseUnavailable()
	return &response
}

// hashToken keeps cache keys compatible with Enterprise without storing plaintext tokens.
func (m *Middleware) hashToken(token string) string {
	return apprunnerroute.RouteDigest(m.InnerSecret, token)
}

func safePrefix(token string) string {
	if len(token) <= 8 {
		return token
	}
	return token[:8] + "****"
}
