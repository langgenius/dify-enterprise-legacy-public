package oauthtoken

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

// Cache wire format and TTLs are pinned to dify/api/libs/oauth_bearer.py so
// the Python middleware and Go handler can share the same `auth:token:<sha>`
// keyspace. Drift here = silent cross-language miss.
const (
	tokenCacheKeyFmt = "auth:token:%s"
	positiveTTL      = 60 * time.Second
	negativeTTL      = 10 * time.Second
	negativeSentinel = "invalid"
)

// SHA256Hex returns the lowercase hex sha256 of raw. Exposed so the
// inner-API service can derive the same cache key the cache itself uses.
func SHA256Hex(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// tokenCachePayload mirrors the Python `_row_to_cache` shape. Field names
// are case-sensitive; Prefix is intentionally absent (Python doesn't store
// it — the handler infers variant from AccountID == nil).
type tokenCachePayload struct {
	SubjectEmail  string  `json:"subject_email"`
	SubjectIssuer *string `json:"subject_issuer"`
	AccountID     *string `json:"account_id"`
	TokenID       string  `json:"token_id"`
	ExpiresAt     *string `json:"expires_at"`
}

// Cache is the redis-backed `auth:token:<hash>` cache for the
// oauth_access_tokens row lookup. Wire-compatible with the Python middleware
// (POST cache_set_positive / cache_set_negative / hard_expire delete).
type Cache struct {
	redis *redisutil.DifyRedis
}

func NewCache(r *redisutil.DifyRedis) *Cache {
	return &Cache{redis: r}
}

func (c *Cache) cacheKey(tokenHash string) string {
	return fmt.Sprintf(tokenCacheKeyFmt, tokenHash)
}

// Get returns:
//   - (nil, false, nil) on miss,
//   - (nil, true, nil) on negative-sentinel hit (token known-invalid),
//   - (row, true, nil) on positive hit.
//
// A malformed cache entry is logged-by-caller; here it's reported as a miss.
func (c *Cache) Get(ctx context.Context, tokenHash string) (*AccessToken, bool, error) {
	raw, err := c.redis.NewCache().Get(ctx, c.cacheKey(tokenHash))
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if raw == negativeSentinel {
		return nil, true, nil
	}

	var p tokenCachePayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		// Treat malformed entries as a miss so a clean read-through can
		// rewrite them — same posture as the Python resolver.
		return nil, false, nil
	}

	row, err := payloadToAccessToken(&p)
	if err != nil {
		return nil, false, nil
	}
	return row, true, nil
}

func (c *Cache) SetPositive(ctx context.Context, tokenHash string, row *AccessToken) error {
	payload := accessTokenToPayload(row)
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("oauthtoken cache: marshal payload: %w", err)
	}
	return c.redis.NewCache().Set(ctx, c.cacheKey(tokenHash), string(body), positiveTTL)
}

func (c *Cache) SetNegative(ctx context.Context, tokenHash string) error {
	return c.redis.NewCache().Set(ctx, c.cacheKey(tokenHash), negativeSentinel, negativeTTL)
}

func (c *Cache) Invalidate(ctx context.Context, tokenHash string) error {
	return c.redis.NewCache().Revoke(ctx, c.cacheKey(tokenHash))
}

func accessTokenToPayload(row *AccessToken) tokenCachePayload {
	p := tokenCachePayload{
		SubjectEmail: row.SubjectEmail,
		TokenID:      row.ID.String(),
	}
	if row.SubjectIssuer != "" {
		v := row.SubjectIssuer
		p.SubjectIssuer = &v
	}
	if row.AccountID != nil {
		v := row.AccountID.String()
		p.AccountID = &v
	}
	if !row.ExpiresAt.IsZero() {
		v := row.ExpiresAt.UTC().Format(time.RFC3339Nano)
		p.ExpiresAt = &v
	}
	return p
}

func payloadToAccessToken(p *tokenCachePayload) (*AccessToken, error) {
	id, err := uuid.Parse(p.TokenID)
	if err != nil {
		return nil, fmt.Errorf("oauthtoken cache: parse token_id: %w", err)
	}
	out := &AccessToken{
		ID:           id,
		SubjectEmail: p.SubjectEmail,
	}
	if p.SubjectIssuer != nil {
		out.SubjectIssuer = *p.SubjectIssuer
	}
	if p.AccountID != nil {
		acc, err := uuid.Parse(*p.AccountID)
		if err != nil {
			return nil, fmt.Errorf("oauthtoken cache: parse account_id: %w", err)
		}
		out.AccountID = &acc
	}
	if p.ExpiresAt != nil {
		t, err := time.Parse(time.RFC3339Nano, *p.ExpiresAt)
		if err != nil {
			// Python emits isoformat() which RFC3339Nano accepts for tz-aware
			// values; fall back to RFC3339 for second-precision.
			t, err = time.Parse(time.RFC3339, *p.ExpiresAt)
			if err != nil {
				return nil, fmt.Errorf("oauthtoken cache: parse expires_at: %w", err)
			}
		}
		out.ExpiresAt = t
	}
	return out, nil
}
