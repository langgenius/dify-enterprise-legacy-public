// Package auth implements the SSO-side token plumbing that backs MCP
// per-user identity forwarding. See SSOTokenManager for the high-level
// contract; types here are infrastructure (token cache, IdP token-endpoint
// client, RFC 6749 error parsing).
package auth

import (
	"context"
	"sync"
	"time"
)

// IssuedSSOToken is a bearer token minted from an IdP refresh exchange and
// handed back to callers of SSOTokenManager for forwarding to an MCP server.
//
// Token holds either an OIDC id_token or an OAuth2 access_token depending on
// the IdP flow that produced it. The MCP server is responsible for
// validating it (JWKS for OIDC id_tokens, introspection for OAuth2
// access_tokens). At this layer the value is opaque.
type IssuedSSOToken struct {
	Token     string    `json:"token"`
	TokenType string    `json:"token_type"`
	ExpiresAt time.Time `json:"expires_at"`
}

// SSOTokenCache caches freshly-minted IssuedSSOTokens keyed by
// (user_id, audience). Implementations must be safe for concurrent use.
type SSOTokenCache interface {
	Get(ctx context.Context, userID, audience string) *IssuedSSOToken
	Set(ctx context.Context, userID, audience string, token *IssuedSSOToken, ttl time.Duration)
}

// InMemorySSOTokenCache is a process-local cache. Useful for tests or
// single-instance deployments. Not safe across processes.
type InMemorySSOTokenCache struct {
	mu sync.RWMutex
	m  map[string]inMemEntry
}

type inMemEntry struct {
	token *IssuedSSOToken
	exp   time.Time
}

// NewInMemorySSOTokenCache returns a process-local cache.
func NewInMemorySSOTokenCache() *InMemorySSOTokenCache {
	return &InMemorySSOTokenCache{m: map[string]inMemEntry{}}
}

func ssoTokenKey(userID, audience string) string {
	// NUL separator: cannot appear in a URL or UUID, so no collisions.
	return userID + "\x00" + audience
}

func (c *InMemorySSOTokenCache) Get(_ context.Context, userID, audience string) *IssuedSSOToken {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.m[ssoTokenKey(userID, audience)]
	if !ok || time.Now().After(e.exp) {
		return nil
	}
	return e.token
}

func (c *InMemorySSOTokenCache) Set(_ context.Context, userID, audience string, token *IssuedSSOToken, ttl time.Duration) {
	if ttl <= 0 || token == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[ssoTokenKey(userID, audience)] = inMemEntry{token: token, exp: time.Now().Add(ttl)}
}
