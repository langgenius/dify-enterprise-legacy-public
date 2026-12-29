package service

import (
	"context"
	"log/slog"

	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

// persistWebAppSSORefreshToken encrypts and upserts the IdP-issued refresh_token
// for a just-logged-in PUBLISHED-WEBAPP end-user. Keyed by (tenant, app, endUser).
//
// Never aborts login: worst case is MCP forwarding won't work for this user until
// they re-SSO. An empty refreshToken (the IdP didn't grant offline_access) is a no-op.
func persistWebAppSSORefreshToken(
	ctx context.Context,
	logger *slog.Logger,
	repo biz.WebAppSSOUserTokenRepo,
	suc *biz.SysConfigUsecase,
	tenantID, appID, endUserID, idpRef, subject, accountID, refreshToken string,
) {
	if refreshToken == "" || repo == nil || suc == nil {
		return
	}
	keyPair, err := suc.GetGlobalTenantKeyPair(ctx)
	if err != nil {
		logger.Warn("webapp sso refresh token: keypair load failed", "end_user_id", endUserID, "error", err)
		return
	}
	ciphertext, err := sysconf.EncryptWithKeyPair(refreshToken, keyPair)
	if err != nil {
		logger.Warn("webapp sso refresh token: encryption failed", "end_user_id", endUserID, "error", err)
		return
	}
	if err := repo.Upsert(ctx, &biz.WebAppSSOUserToken{
		TenantID:              tenantID,
		AppID:                 appID,
		EndUserID:             endUserID,
		IdPRef:                idpRef,
		Subject:               subject,
		AccountID:             accountID,
		EncryptedRefreshToken: ciphertext,
	}); err != nil {
		logger.Warn("webapp sso refresh token: persistence failed", "end_user_id", endUserID, "error", err)
		return
	}
	logger.Info("webapp sso refresh token: persisted", "end_user_id", endUserID, "idp_ref", idpRef)
}
