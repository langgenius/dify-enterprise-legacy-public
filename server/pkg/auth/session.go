package auth

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	SessionKeyPrefix = "enterprise:session:"

	LoginMethodPassword  = "password"
	LoginMethodSSOSAML   = "sso_saml"
	LoginMethodSSOOIDC   = "sso_oidc"
	LoginMethodSSOOAuth2 = "sso_oauth2"
)

// Session represents an authenticated user session stored in Redis.
type Session struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	LoginMethod string `json:"login_method"`
	CreatedAt   int64  `json:"created_at"`
}

// SessionStore defines the interface for session storage operations.
type SessionStore interface {
	// CreateSession creates a new session and returns the sessionID.
	// The TTL should match the JWT token expiration time.
	CreateSession(ctx context.Context, userID, loginMethod string, ttl time.Duration) (string, error)

	// SessionExists checks if a session exists.
	SessionExists(ctx context.Context, sessionID string) (bool, error)

	// DeleteSession removes a session.
	DeleteSession(ctx context.Context, sessionID string) error
}

// RedisSessionStore implements SessionStore using Redis.
type RedisSessionStore struct {
	client redis.UniversalClient
}

// NewRedisSessionStore creates a new Redis-backed session store.
// Returns SessionStore interface for Wire dependency injection.
func NewRedisSessionStore(client redis.UniversalClient) SessionStore {
	return &RedisSessionStore{
		client: client,
	}
}

// CreateSession creates a new session and returns the sessionID.
func (s *RedisSessionStore) CreateSession(ctx context.Context, userID, loginMethod string, ttl time.Duration) (string, error) {
	sessionID := uuid.NewString()
	session := &Session{
		ID:          sessionID,
		UserID:      userID,
		LoginMethod: loginMethod,
		CreatedAt:   time.Now().UTC().Unix(),
	}
	data, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	if err := s.client.Set(ctx, SessionKeyPrefix+sessionID, string(data), ttl).Err(); err != nil {
		return "", err
	}
	return sessionID, nil
}

// SessionExists checks if a session exists in Redis.
func (s *RedisSessionStore) SessionExists(ctx context.Context, sessionID string) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	result, err := s.client.Exists(ctx, SessionKeyPrefix+sessionID).Result()
	if err != nil {
		return false, err
	}
	return result > 0, nil
}

// DeleteSession removes a session from Redis.
func (s *RedisSessionStore) DeleteSession(ctx context.Context, sessionID string) error {
	if sessionID == "" {
		return nil
	}
	return s.client.Del(ctx, SessionKeyPrefix+sessionID).Err()
}

// Ensure RedisSessionStore implements SessionStore
var _ SessionStore = (*RedisSessionStore)(nil)