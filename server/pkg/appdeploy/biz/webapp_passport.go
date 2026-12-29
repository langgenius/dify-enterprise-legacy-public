package biz

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/util/jws"
)

const webAppPassportSubject = "Web API Passport"

var errWebAppPassportInvalid = errors.New("webapp passport: invalid grant")

type WebAppPassportClaims struct {
	TenantID      uuid.UUID                    `json:"tenant_id"`
	AppID         uuid.UUID                    `json:"app_id"`
	EnvironmentID uuid.UUID                    `json:"environment_id"`
	Sub           string                       `json:"sub"`
	EndUserID     uuid.UUID                    `json:"end_user_id"`
	AccountID     string                       `json:"account_id,omitempty"`
	AuthType      runtimeidentity.UserAuthType `json:"auth_type"`
}

func (c *WebAppPassportClaims) Anonymous() bool {
	return c.AuthType == runtimeidentity.UserAuthTypePublic
}

type WebAppPassportSigningKey string

type DifyWebAppLoginSigningKey string

type WebAppPassportTTL time.Duration

type WebAppPassportUsecase struct {
	keys       *jws.KeySet
	difySecret []byte
	ttl        time.Duration
	endUsers   WebAppEndUserRepo
}

func NewWebAppPassportUsecase(
	signingKey WebAppPassportSigningKey,
	difySecret DifyWebAppLoginSigningKey,
	ttl WebAppPassportTTL,
	endUsers WebAppEndUserRepo,
) (*WebAppPassportUsecase, error) {
	keys, err := jws.NewKeySetFromSharedSecret(string(signingKey))
	if err != nil {
		return nil, fmt.Errorf("webapp passport: signing key: %w", err)
	}
	if difySecret == "" {
		return nil, errors.New("webapp passport: dify signing key is empty")
	}
	if ttl <= 0 {
		return nil, errors.New("webapp passport: ttl must be positive")
	}
	if endUsers == nil {
		return nil, errors.New("webapp passport: end user repo is required")
	}
	return &WebAppPassportUsecase{
		keys:       keys,
		difySecret: []byte(difySecret),
		ttl:        time.Duration(ttl),
		endUsers:   endUsers,
	}, nil
}

func (uc *WebAppPassportUsecase) Verify(token string, settingID uuid.UUID) (*WebAppPassportClaims, error) {
	var claims WebAppPassportClaims
	if err := jws.Verify(uc.keys, token, webAppPassportAudience(settingID), &claims); err != nil {
		return nil, fmt.Errorf("webapp passport: verify: %w", err)
	}
	if claims.Sub != webAppPassportSubject || claims.EndUserID == uuid.Nil {
		return nil, errors.New("webapp passport: invalid identity")
	}
	return &claims, nil
}

type webAppPassportGrant struct {
	settingID uuid.UUID
	claims    WebAppPassportClaims
	issuedAt  time.Time
	expiresAt time.Time
}

type webAppPassportIdentity struct {
	endUserID uuid.UUID
	accountID string
	authType  runtimeidentity.UserAuthType
}

func (uc *WebAppPassportUsecase) grantPublic(
	ctx context.Context,
	setting *EnvironmentWebAppSetting,
	userID string,
	token string,
) (webAppPassportGrant, error) {
	var endUser *WebAppEndUser
	if userID == "" && token != "" {
		claims, err := uc.Verify(token, setting.ID)
		if err == nil && claims.AuthType == runtimeidentity.UserAuthTypePublic {
			endUser, err = uc.endUsers.GetEndUserByID(ctx, setting.TenantID, setting.AppID, claims.EndUserID)
			if err != nil {
				return webAppPassportGrant{}, err
			}
		}
	}
	if endUser == nil {
		if userID == "" {
			userID = uuid.NewString()
		}
		var err error
		endUser, err = uc.endUsers.GetOrCreateEndUserByType(ctx, GetOrCreateEndUserByTypeParams{
			TenantID: setting.TenantID, AppID: setting.AppID, Type: EndUserTypeBrowser,
			UserID: userID, IsAnonymous: true,
		})
		if err != nil {
			return webAppPassportGrant{}, err
		}
	}
	return uc.newGrant(setting, webAppPassportIdentity{
		endUserID: endUser.ID,
		authType:  runtimeidentity.UserAuthTypePublic,
	}, timeNow(), uc.ttl), nil
}

func (uc *WebAppPassportUsecase) grantFromDifyLoginToken(
	ctx context.Context,
	setting *EnvironmentWebAppSetting,
	difyLoginToken string,
) (webAppPassportGrant, error) {
	claims, err := uc.verifyDifyLoginToken(difyLoginToken)
	if err != nil {
		return webAppPassportGrant{}, fmt.Errorf("%w: %v", errWebAppPassportInvalid, err)
	}
	now := timeNow()
	ttl := min(uc.ttl, claims.ExpiresAt.Time.Sub(now))
	if ttl <= 0 {
		return webAppPassportGrant{}, errWebAppPassportInvalid
	}
	accountID, authType := claims.UserID, runtimeidentity.UserAuthTypeInternal
	var endUser *WebAppEndUser
	if claims.AuthType == difyWebAppLoginAuthTypeExternal {
		endUserID, err := uuid.Parse(claims.EndUserID)
		if err != nil {
			return webAppPassportGrant{}, errWebAppPassportInvalid
		}
		endUser, err = uc.endUsers.GetEndUserByID(ctx, setting.TenantID, setting.AppID, endUserID)
		if err != nil {
			return webAppPassportGrant{}, err
		}
		accountID = ""
		authType = runtimeidentity.UserAuthTypeExternal
	} else {
		endUser, err = uc.endUsers.GetOrCreateEndUserByType(ctx, GetOrCreateEndUserByTypeParams{
			TenantID: setting.TenantID, AppID: setting.AppID, Type: EndUserTypeBrowser,
			UserID: claims.SessionID, IsAnonymous: false,
		})
		if err != nil {
			return webAppPassportGrant{}, err
		}
	}
	return uc.newGrant(setting, webAppPassportIdentity{
		endUserID: endUser.ID,
		accountID: accountID,
		authType:  authType,
	}, now, ttl), nil
}

func (uc *WebAppPassportUsecase) newGrant(
	setting *EnvironmentWebAppSetting,
	identity webAppPassportIdentity,
	now time.Time,
	ttl time.Duration,
) webAppPassportGrant {
	return webAppPassportGrant{
		settingID: setting.ID,
		claims: WebAppPassportClaims{
			TenantID:      setting.TenantID,
			AppID:         setting.AppID,
			EnvironmentID: setting.EnvironmentID,
			Sub:           webAppPassportSubject,
			EndUserID:     identity.endUserID,
			AccountID:     identity.accountID,
			AuthType:      identity.authType,
		},
		issuedAt:  now,
		expiresAt: now.Add(ttl),
	}
}

func (uc *WebAppPassportUsecase) sign(grant webAppPassportGrant) (string, error) {
	token, err := jws.Sign(uc.keys, jws.NewClaimsAt(
		webAppPassportAudience(grant.settingID),
		grant.issuedAt,
		grant.expiresAt,
		grant.claims,
	))
	if err != nil {
		return "", fmt.Errorf("webapp passport: sign: %w", err)
	}
	return token, nil
}

const (
	webAppLoginTokenSource          = "webapp_login_token"
	difyWebAppLoginAuthTypeExternal = "external"
)

type difyWebAppLoginClaims struct {
	UserID      string `json:"user_id"`
	SessionID   string `json:"session_id"`
	EndUserID   string `json:"end_user_id"`
	AuthType    string `json:"auth_type"`
	TokenSource string `json:"token_source"`
	jwt.RegisteredClaims
}

func (uc *WebAppPassportUsecase) verifyDifyLoginToken(raw string) (*difyWebAppLoginClaims, error) {
	claims := &difyWebAppLoginClaims{}
	token, err := jwt.ParseWithClaims(
		raw,
		claims,
		func(*jwt.Token) (any, error) {
			return uc.difySecret, nil
		},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithoutClaimsValidation(),
	)
	if err != nil {
		return nil, fmt.Errorf("webapp passport: verify dify login token: %w", err)
	}
	if !token.Valid {
		return nil, errors.New("webapp passport: invalid dify login token")
	}
	if claims.TokenSource != webAppLoginTokenSource {
		return nil, errors.New("webapp passport: invalid dify login token source")
	}
	if claims.ExpiresAt == nil || !timeNow().Before(claims.ExpiresAt.Time) {
		return nil, errors.New("webapp passport: dify login token expired")
	}
	if claims.AuthType == difyWebAppLoginAuthTypeExternal {
		if claims.EndUserID == "" {
			return nil, errors.New("webapp passport: dify external login identity is incomplete")
		}
		return claims, nil
	}
	if claims.UserID == "" || claims.SessionID == "" {
		return nil, errors.New("webapp passport: dify login identity is incomplete")
	}
	return claims, nil
}

func webAppPassportAudience(settingID uuid.UUID) string {
	return jws.AudWebAppPassportPrefix + settingID.String()
}
