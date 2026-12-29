package biz

import (
	"context"
	"time"
)

// WebAppSSOUserToken is the domain type for a stored IdP refresh token belonging
// to a published-webapp end-user. Keyed by (TenantID, AppID, EndUserID).
//
// IdPRef records which IdP to refresh against: "workspace" (internal webapp SSO
// uses the workspace IdP) or "web" (external webapp SSO uses the WebSettings IdP).
// AccountID is empty for external users (no dify Account exists).
type WebAppSSOUserToken struct {
	ID                    string
	TenantID              string
	AppID                 string
	EndUserID             string
	IdPRef                string // "workspace" | "web"
	Subject               string
	AccountID             string // empty for external users
	EncryptedRefreshToken string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// WebAppSSOUserTokenRepo is the persistence interface for WebAppSSOUserToken.
// Implementation lives in pkg/enterprise/data/webapp-sso-user-token.go.
type WebAppSSOUserTokenRepo interface {
	Upsert(ctx context.Context, t *WebAppSSOUserToken) error
	GetByEndUser(ctx context.Context, tenantID, appID, endUserID string) (*WebAppSSOUserToken, error)
	UpdateRefreshToken(ctx context.Context, id, encryptedRefreshToken string) error
	DeleteByEndUser(ctx context.Context, tenantID, appID, endUserID string) error
}
