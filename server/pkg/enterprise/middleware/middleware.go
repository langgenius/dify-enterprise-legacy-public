package middleware

import (
	"context"
	"strings"

	"github.com/go-kratos/kratos/v3/errors"
	km "github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	jwtv5 "github.com/golang-jwt/jwt/v5"
	"github.com/google/wire"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
)

const (
	EnterpriseSecretKeyHeader = "Enterprise-Api-Secret-Key"
)

// ProviderSet is middleware providers.
var ProviderSet = wire.NewSet(
	NewSecretKeyAuthMiddleware,
	humaninput.NewNoopAuditRecorder,
	humaninput.NewMiddleware,
	NewMFAVerificationMiddleware,
	NewClientIPMiddleware,
	NewSessionValidationMiddleware,
)

type SecretKeyAuthMiddleWare struct {
	uc *biz.SecretKeyUsecase
}

func NewSecretKeyAuthMiddleware(uc *biz.SecretKeyUsecase) *SecretKeyAuthMiddleWare {
	return &SecretKeyAuthMiddleWare{uc: uc}
}

func BlockWhenScimEnabled(scimUc *biz.SCIMUsecase) km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (any, error) {
			enabled, err := scimUc.IsScimEnabled(ctx)
			if err != nil {
				return nil, errors.InternalServer("SCIM_CHECK_FAILED", "failed to check SCIM status")
			}
			if enabled {
				return nil, errors.Forbidden(
					"SCIM_SYNC_ENABLED",
					"cannot modify members or groups when SCIM synchronization is enabled",
				)
			}
			return handler(ctx, req)
		}
	}
}

func InnerRouterAuth(jwtKey string) km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			tr, ok := transport.FromServerContext(ctx)
			if !ok {
				return nil, errors.Unauthorized(reason, "Missing transport headers")
			}
			if tr.RequestHeader().Get(EnterpriseSecretKeyHeader) != jwtKey {
				return nil, ErrTokenInvalid
			}
			return handler(ctx, req)
		}
	}
}

func LicenseAuth(licenseUC *biz.LicenseUsecase) km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			if licenseUC.IsLicenseAvailable() {
				return handler(ctx, req)
			}
			return nil, ErrLicenseInvalid
		}
	}
}

// OverLimitAuth blocks non-allowlisted routes while the license is over its
// limit. Applied via a selector that matches everything except member/workspace/
// license management, so an over-limit admin keeps exactly those in the console.
func OverLimitAuth(licenseUC *biz.LicenseUsecase) km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			if licenseUC.IsOverLimit(ctx) {
				return nil, ErrLicenseOverLimit
			}
			return handler(ctx, req)
		}
	}
}

func (m *SecretKeyAuthMiddleWare) AdminApiAuth() km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (any, error) {
			if tr, ok := transport.FromServerContext(ctx); ok {
				header := tr.RequestHeader()
				authHeader := header.Get("Authorization")
				if authHeader == "" {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Authorization header is missing")
				}
				tokenParts := strings.SplitN(authHeader, " ", 2)
				if len(tokenParts) < 2 || !strings.EqualFold(tokenParts[0], "Bearer") {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Invalid authorization format")
				}
				token := strings.TrimSpace(tokenParts[1])
				exist, err := m.uc.IsSecretKeyExist(ctx, token)
				if err != nil || !exist {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Invalid secret key")
				}
				if err := m.uc.UpdateLastActiveAt(ctx, token); err != nil {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Failed to update secret key last active time")
				}
				return handler(ctx, req)

			}
			return nil, errors.Unauthorized("UNAUTHORIZED", "Missing transport headers")
		}
	}
}

func DifyUserAuth(difySecretKey string) km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			if tr, ok := transport.FromServerContext(ctx); ok {
				header := tr.RequestHeader()
				authHeader := header.Get("Authorization")
				if authHeader == "" {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Authorization header is missing")
				}
				tokenParts := strings.SplitN(authHeader, " ", 2)
				if len(tokenParts) < 2 || !strings.EqualFold(tokenParts[0], "Bearer") {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Invalid authorization format")
				}
				claim, ok := auth.ValidateDifyToken(tokenParts[1], difySecretKey)
				if !ok {
					return nil, errors.Unauthorized("UNAUTHORIZED", "Token Invalid")
				}
				ctx = context.WithValue(ctx, contextkeys.ClaimKey, claim)
				return handler(ctx, req)
			}
			return nil, errors.Unauthorized("UNAUTHORIZED", "Missing transport headers")
		}

	}
}

// ClientIPMiddleware extracts client IP from headers/request and stores it in context
type ClientIPMiddleware struct{}

func NewClientIPMiddleware() *ClientIPMiddleware { return &ClientIPMiddleware{} }

type MFAVerificationMiddleware struct {
	uc *biz.MFAUsecase
}

func NewMFAVerificationMiddleware(uc *biz.MFAUsecase) *MFAVerificationMiddleware {
	return &MFAVerificationMiddleware{
		uc: uc,
	}
}

func (m *MFAVerificationMiddleware) MFACompletedAuth() km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			token, ok := jwtctx.FromContext(ctx)
			if !ok {
				// skip mfa verification if jwt is not found
				return handler(ctx, req)
			}

			mfaVerified := false
			userID := ""
			if claim, ok := token.(*jwtv5.MapClaims); ok {
				if verified, ok := (*claim)["is_mfa_verified"]; ok {
					mfaVerified = verified.(bool)
				}

				userID = (*claim)["user_id"].(string)
			}

			// if mfa is not enabled, skip mfa verification
			yes, err := m.uc.IsMFAEnabled(ctx, userID)
			if err != nil {
				return nil, errors.Unauthorized("UNAUTHORIZED", "Failed to check MFA status")
			}

			if !yes {
				return handler(ctx, req)
			}

			// check if mfa is verified
			if !mfaVerified {
				return nil, errors.Unauthorized("UNAUTHORIZED", "Two-step verification has been enabled globally. Please log in again and configure two-step verification.")
			}

			return handler(ctx, req)
		}
	}
}

// SessionValidationMiddleware validates that the session exists in Redis
type SessionValidationMiddleware struct {
	sessionStore auth.SessionStore
}

func NewSessionValidationMiddleware(sessionStore auth.SessionStore) *SessionValidationMiddleware {
	return &SessionValidationMiddleware{
		sessionStore: sessionStore,
	}
}

// SessionAuth validates that the session ID in the JWT exists in Redis.
// This allows immediate session revocation on logout.
func (m *SessionValidationMiddleware) SessionAuth() km.Middleware {
	return func(handler km.Handler) km.Handler {
		return func(ctx context.Context, req any) (reply any, err error) {
			token, ok := jwtctx.FromContext(ctx)
			if !ok {
				// skip session validation if jwt is not found
				return handler(ctx, req)
			}

			// Extract session ID from claims
			sessionID := ""
			if claim, ok := token.(*jwtv5.MapClaims); ok {
				if sid, ok := (*claim)["sid"].(string); ok {
					sessionID = sid
				}
			}

			// Check if session exists in Redis
			exists, err := m.sessionStore.SessionExists(ctx, sessionID)
			if err != nil {
				return nil, errors.InternalServer("SESSION_CHECK_FAILED", "Failed to validate session")
			}

			if !exists {
				return nil, errors.Unauthorized("SESSION_EXPIRED", "Session has been revoked or expired")
			}

			return handler(ctx, req)
		}
	}
}
