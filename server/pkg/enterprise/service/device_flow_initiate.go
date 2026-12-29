package service

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/middleware"
	"github.com/langgenius/dify-enterprise/pkg/util/encoding"
	"github.com/langgenius/dify-enterprise/pkg/util/random"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type DeviceFlowInitiateService struct {
	suc            *biz.SysConfigUsecase
	redis          *redisutil.DifyRedis
	licenseUC      *biz.LicenseUsecase
	innerSecretKey string
}

func NewDeviceFlowInitiateService(c *conf.Server, suc *biz.SysConfigUsecase, redis *redisutil.DifyRedis, licenseUC *biz.LicenseUsecase) *DeviceFlowInitiateService {
	return &DeviceFlowInitiateService{
		suc:            suc,
		redis:          redis,
		licenseUC:      licenseUC,
		innerSecretKey: c.Enterprise.ApiSecretKey,
	}
}

type DeviceFlowInitiateRequest struct {
	SignedState string `json:"signed_state"`
}

type DeviceFlowInitiateReply struct {
	URL      string          `json:"url"`
	Protocol biz.SSOProtocol `json:"protocol"`
}

func (d *DeviceFlowInitiateService) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		supplied := r.Header.Get(middleware.EnterpriseSecretKeyHeader)
		if supplied == "" ||
			subtle.ConstantTimeCompare([]byte(supplied), []byte(d.innerSecretKey)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		if !d.licenseUC.IsLicenseAvailable() {
			http.Error(w, "license unavailable", http.StatusForbidden)
			return
		}

		var req DeviceFlowInitiateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if req.SignedState == "" {
			http.Error(w, "signed_state required", http.StatusBadRequest)
			return
		}

		reply, err := d.Initiate(r.Context(), req.SignedState)
		if err != nil {
			http.Error(w, err.Error(), kratosStatus(err))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	})
}

func kratosStatus(err error) int {
	var ke *kratosErrors.Error
	if errors.As(err, &ke) {
		return int(ke.Code)
	}
	return http.StatusInternalServerError
}

func (d *DeviceFlowInitiateService) Initiate(ctx context.Context, signedState string) (*DeviceFlowInitiateReply, error) {
	sysConfig, err := d.suc.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	web := sysConfig.WebSettings
	if !web.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	switch biz.SSOProtocol(web.SSOIdPProvider.Protocol) {
	case biz.ProtocolSAML:
		samlSetting, err := d.suc.WebSAMLExternalSetting(ctx)
		if err != nil {
			return nil, err
		}
		url, err := d.buildSAMLURL(ctx, samlSetting, signedState)
		if err != nil {
			return nil, err
		}
		return &DeviceFlowInitiateReply{URL: url, Protocol: biz.ProtocolSAML}, nil
	case biz.ProtocolOIDC:
		oidcSetting, err := d.suc.WebOIDCExternalSetting(ctx)
		if err != nil {
			return nil, err
		}
		url, err := d.buildOIDCURL(ctx, oidcSetting, signedState)
		if err != nil {
			return nil, err
		}
		return &DeviceFlowInitiateReply{URL: url, Protocol: biz.ProtocolOIDC}, nil
	case biz.ProtocolOAuth2:
		oauth2Setting, err := d.suc.WebOAuth2ExternalSetting(ctx)
		if err != nil {
			return nil, err
		}
		url, err := d.buildOAuth2URL(ctx, oauth2Setting, signedState)
		if err != nil {
			return nil, err
		}
		return &DeviceFlowInitiateReply{URL: url, Protocol: biz.ProtocolOAuth2}, nil
	default:
		return nil, errors2.ErrorSSOConfigurationError
	}
}

func (d *DeviceFlowInitiateService) buildSAMLURL(ctx context.Context, samlSetting *biz.SAMLSetting, signedState string) (string, error) {
	provider, err := biz.GetSAMLIdProvider(*samlSetting)
	if err != nil {
		return "", fmt.Errorf("device-flow: saml provider: %w", err)
	}
	url, err := provider.BuildAuthURL(signedState)
	if err != nil {
		return "", fmt.Errorf("device-flow: saml url: %w", err)
	}
	return url, nil
}

func (d *DeviceFlowInitiateService) buildOIDCURL(ctx context.Context, oidcSetting *biz.OIDCSetting, signedState string) (string, error) {
	ctx = d.suc.WithWebSSOClient(ctx)
	provider, err := oidc.NewProvider(ctx, oidcSetting.IssuerUrl)
	if err != nil {
		return "", fmt.Errorf("device-flow: oidc provider: %w", err)
	}
	config := oauth2.Config{
		ClientID:     oidcSetting.ClientID,
		ClientSecret: oidcSetting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  oidcSetting.CallbackURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
	}
	if !oidcSetting.EnablePKCE {
		return config.AuthCodeURL(signedState), nil
	}
	return d.buildPKCEAuthURL(ctx, config, signedState, "web_external_oidc_pkce:")
}

func (d *DeviceFlowInitiateService) buildOAuth2URL(ctx context.Context, oauth2Setting *biz.OAuth2Setting, signedState string) (string, error) {
	ctx = d.suc.WithWebSSOClient(ctx)
	config := oauth2.Config{
		ClientID:     oauth2Setting.ClientID,
		ClientSecret: oauth2Setting.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  oauth2Setting.AuthUrl,
			TokenURL: oauth2Setting.TokenUrl,
		},
		RedirectURL: oauth2Setting.CallbackURL,
		Scopes:      strings.Split(oauth2Setting.Scopes, ","),
	}
	if !oauth2Setting.EnablePKCE {
		return config.AuthCodeURL(signedState), nil
	}
	return d.buildPKCEAuthURL(ctx, config, signedState, "web_external_oauth2_pkce:")
}

func (d *DeviceFlowInitiateService) buildPKCEAuthURL(ctx context.Context, config oauth2.Config, state, cacheKeyPrefix string) (string, error) {
	verifier, err := random.RandomURLSafe(64)
	if err != nil {
		return "", err
	}
	codeChallenge := encoding.Sha256Base64URL(verifier)
	if err := d.redis.NewCache().Set(ctx, cacheKeyPrefix+state, verifier, 10*time.Minute); err != nil {
		return "", err
	}
	return config.AuthCodeURL(state,
		oauth2.SetAuthURLParam("code_challenge", codeChallenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	), nil
}
