package biz

import (
	"context"
	"time"
)

// SSOUserToken is the domain type for a stored IdP refresh token used to mint
// downstream tokens (e.g. for MCP identity forwarding) on behalf of an SSO
// user. Covers both OIDC and OAuth2 SSO flows — the protocol that produced
// the refresh_token is opaque at this layer.
type SSOUserToken struct {
	ID                    string
	UserID                string
	EncryptedRefreshToken string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// SSOUserTokenRepo is the persistence interface for SSOUserToken.
// Implementation lives in pkg/enterprise/data/sso-user-token.go.
type SSOUserTokenRepo interface {
	Upsert(ctx context.Context, t *SSOUserToken) error
	GetByUser(ctx context.Context, userID string) (*SSOUserToken, error)
	UpdateRefreshToken(ctx context.Context, id, encryptedRefreshToken string) error
	DeleteByUser(ctx context.Context, userID string) error
}
