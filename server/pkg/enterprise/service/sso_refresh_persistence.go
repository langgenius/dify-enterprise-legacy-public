package service

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

// persistSSORefreshToken encrypts and upserts the IdP-issued refresh_token
// for a just-logged-in SSO user. Source of truth for downstream MCP
// identity-token issuance.
//
// Failures here MUST NOT abort the SSO login: the worst case is that MCP
// forwarding won't work for this user until they re-SSO.
//
// Pass an empty refreshToken (which happens when the IdP didn't grant
// offline_access) to make this a no-op.
func persistSSORefreshToken(
	ctx context.Context,
	logger *slog.Logger,
	repo biz.SSOUserTokenRepo,
	suc *biz.SysConfigUsecase,
	userID string,
	refreshToken string,
) {
	if refreshToken == "" {
		return
	}
	if repo == nil || suc == nil {
		return
	}

	keyPair, err := suc.GetGlobalTenantKeyPair(ctx)
	if err != nil {
		logger.Warn("sso refresh token: failed to load tenant keypair",
			"user_id", userID, "error", err)
		return
	}

	ciphertext, err := sysconf.EncryptWithKeyPair(refreshToken, keyPair)
	if err != nil {
		logger.Warn("sso refresh token: encryption failed",
			"user_id", userID, "error", err)
		return
	}

	if err := repo.Upsert(ctx, &biz.SSOUserToken{
		UserID:                userID,
		EncryptedRefreshToken: ciphertext,
	}); err != nil {
		logger.Warn("sso refresh token: persistence failed",
			"user_id", userID, "error", err)
		return
	}
	logger.Info("sso refresh token: persisted", "user_id", userID)
}
