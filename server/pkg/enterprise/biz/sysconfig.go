package biz

import (
	"log/slog"

	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	saml2 "github.com/russellhaering/gosaml2"
	dsig "github.com/russellhaering/goxmldsig"
	"golang.org/x/oauth2"
)

type RawValue struct {
	Data []byte
	ID   string
}

type SysConfigUsecase struct {
	repo              sysconf.SysConfigRepo
	logger            *slog.Logger
	DifyConsoleAPIUrl string
	DifyWebAppAPIUrl  string
	DifyConsoleWebUrl string
	DifyWebAppUrl     string
	EnterpriseUrl     string

	consoleSSOClient   *http.Client
	webSSOClient       *http.Client
	dashboardSSOClient *http.Client
}

func NewSysConfigUsecase(repo sysconf.SysConfigRepo, c *conf.Server, logger *slog.Logger) *SysConfigUsecase {
	timeout := ssoHTTPTimeout(c.Enterprise)
	return &SysConfigUsecase{
		repo:               repo,
		logger:             logger,
		DifyConsoleAPIUrl:  c.Dify.ConsoleApiUrl,
		DifyWebAppAPIUrl:   c.Dify.WebappApiUrl,
		DifyConsoleWebUrl:  c.Dify.ConsoleWebUrl,
		DifyWebAppUrl:      c.Dify.WebappUrl,
		EnterpriseUrl:      c.Enterprise.EnterpriseUrl,
		consoleSSOClient:   newSSOHTTPClient(c.Enterprise.ConsoleSsoSkipCertVerify, timeout),
		webSSOClient:       newSSOHTTPClient(c.Enterprise.WebSsoSkipCertVerify, timeout),
		dashboardSSOClient: newSSOHTTPClient(c.Enterprise.DashboardSsoSkipCertVerify, timeout),
	}
}

type SysconfigFull struct {
	WorkspaceSettings        *sysconf.SSOSettings
	WebSettings              *sysconf.SSOSettings
	DashboardSettings        *sysconf.SSOSettings
	UserSSOSamlAcsUrl        string
	UserSSOOidcCallbackUrl   string
	UserSSOOauth2CallbackUrl string

	DashboardSsoSamlAcsUrl        string
	DashboardSsoOidcCallbackUrl   string
	DashboardSsoOauth2CallbackUrl string

	WebSSOSamlAcsUrl               string
	WebSSOOidcCallbackUrl          string
	WebSSOOauth2CallbackUrl        string
	WebSSOMembersSamlAcsUrl        string
	WebSSOMembersOidcCallbackUrl   string
	WebSSOMembersOauth2CallbackUrl string
}

func type2Key(t string) sysconf.ConfigKey[sysconf.SSOSettings] {
	d := map[string]sysconf.ConfigKey[sysconf.SSOSettings]{
		"web":       sysconf.WEB_SSO_SETTINGS,
		"user":      sysconf.USER_SSO_SETTINGS,
		"dashboard": sysconf.DASHBOARD_SSO_SETTINGS,
	}
	v, ok := d[t]
	if !ok {
		return nil
	}
	return v
}

func (s *SysConfigUsecase) type2Validator(t string) func(ctx context.Context, ssoSettings *sysconf.SSOSettings) error {
	switch t {
	case "dashboard":
		return func(ctx context.Context, ssoSettings *sysconf.SSOSettings) error {
			systemUserSetting, err := s.GetSystemUserSetting(ctx)
			if err != nil {
				return err
			}
			if !ssoSettings.SSOEnforced && !systemUserSetting.EnableEmailPasswordLogin {
				return errors.BadRequest("INVALID_ARGUMENT", "at least one login method must be enabled")
			}
			return nil
		}
	default:
		return func(ctx context.Context, ssoSettings *sysconf.SSOSettings) error {
			return nil
		}
	}
}

func (s *SysConfigUsecase) UpdateAuthentication(ctx context.Context, authType string, ssoSettings *sysconf.SSOSettings) error {
	userID, err := getUserIDFromCtx(ctx)
	if err != nil {
		return err
	}

	validator := s.type2Validator(authType)
	if err := validator(ctx, ssoSettings); err != nil {
		return err
	}

	key := type2Key(authType)
	if key == nil {
		s.logger.Error("invalid auth type", "auth_type", authType)
		return errors2.ErrorInvalidArgument
	}
	existingSettings, err := sysconf.GetOrDefault(ctx, s.repo, key)
	if err != nil {
		return err
	}
	ssoSettings = sysconf.MergeSysSettings(existingSettings, ssoSettings)
	err = sysconf.SetWithUserId(ctx, s.repo, key, ssoSettings, userID)
	if err != nil {
		return err
	}
	return nil
}

func (s *SysConfigUsecase) GetAuthentication(ctx context.Context, withMask bool) (*SysconfigFull, error) {
	var webSettings, workspaceSettings, dashboardSettings *sysconf.SSOSettings
	var err error
	webSettings, err = sysconf.GetOrDefault(ctx, s.repo, sysconf.WEB_SSO_SETTINGS)
	if err != nil {
		return nil, err
	}
	workspaceSettings, err = sysconf.GetOrDefault(ctx, s.repo, sysconf.USER_SSO_SETTINGS)
	if err != nil {
		return nil, err
	}
	dashboardSettings, err = sysconf.GetOrDefault(ctx, s.repo, sysconf.DASHBOARD_SSO_SETTINGS)
	if err != nil {
		return nil, err
	}

	webRes := webSettings
	workspaceRes := workspaceSettings
	dashboardRes := dashboardSettings
	if withMask {
		webRes = MaskSensitiveInfo(webSettings)
		workspaceRes = MaskSensitiveInfo(workspaceSettings)
		dashboardRes = MaskSensitiveInfo(dashboardSettings)
	}
	return &SysconfigFull{
		WebSettings:                    webRes,
		WorkspaceSettings:              workspaceRes,
		DashboardSettings:              dashboardRes,
		UserSSOSamlAcsUrl:              s.consoleAPIJoin("/console/api/enterprise/sso/saml/acs"),
		UserSSOOidcCallbackUrl:         s.consoleAPIJoin("/console/api/enterprise/sso/oidc/callback"),
		UserSSOOauth2CallbackUrl:       s.consoleAPIJoin("/console/api/enterprise/sso/oauth2/callback"),
		DashboardSsoSamlAcsUrl:         s.dashboardAPIJoin("/v1/dashboard/sso/saml/acs"),
		DashboardSsoOidcCallbackUrl:    s.dashboardAPIJoin("/v1/dashboard/sso/oidc/callback"),
		DashboardSsoOauth2CallbackUrl:  s.dashboardAPIJoin("/v1/dashboard/sso/oauth2/callback"),
		WebSSOSamlAcsUrl:               s.webAppAPIJoin("/api/enterprise/sso/saml/acs"),
		WebSSOOidcCallbackUrl:          s.webAppAPIJoin("/api/enterprise/sso/oidc/callback"),
		WebSSOOauth2CallbackUrl:        s.webAppAPIJoin("/api/enterprise/sso/oauth2/callback"),
		WebSSOMembersSamlAcsUrl:        s.webAppAPIJoin("/api/enterprise/sso/members/saml/acs"),
		WebSSOMembersOidcCallbackUrl:   s.webAppAPIJoin("/api/enterprise/sso/members/oidc/callback"),
		WebSSOMembersOauth2CallbackUrl: s.webAppAPIJoin("/api/enterprise/sso/members/oauth2/callback"),
	}, nil
}

func (s *SysConfigUsecase) DeleteAuthentication(ctx context.Context, authType string) error {
	key := type2Key(authType)
	if key == nil {
		s.logger.Error("invalid auth type", "auth_type", authType)
		return errors2.ErrorInvalidArgument
	}
	return sysconf.Delete(ctx, s.repo, key)
}

func (s *SysConfigUsecase) consoleAPIJoin(path string) string {
	f, _ := url.JoinPath(s.DifyConsoleAPIUrl, path)
	return f
}

func (s *SysConfigUsecase) webAppAPIJoin(path string) string {
	f, _ := url.JoinPath(s.DifyWebAppAPIUrl, path)
	return f
}

func (s *SysConfigUsecase) dashboardAPIJoin(path string) string {
	f, _ := url.JoinPath(s.EnterpriseUrl, path)
	return f
}

func (s *SysConfigUsecase) GetLoginTypes(ctx context.Context) (*sysconf.LoginTypes, error) {
	loginTypes, err := sysconf.GetOrDefault(ctx, s.repo, sysconf.LOGIN_TYPES_SETTINGS)
	if err != nil {
		return nil, err
	}
	// Check if SCIM is enabled, if so disable registration
	scimEnabled, _ := s.isScimEnabled(ctx)
	if scimEnabled {
		loginTypes.IsAllowRegister = false
	}

	return loginTypes, nil
}

// isScimEnabled checks if SCIM is enabled by querying the database directly
func (s *SysConfigUsecase) isScimEnabled(ctx context.Context) (bool, error) {
	settings, err := sysconf.GetOrDefault(ctx, s.repo, sysconf.SCIM_SETTINGS)
	if err != nil {
		return false, err
	}
	return settings.Enabled, nil
}

func (s *SysConfigUsecase) GetSystemUserSetting(ctx context.Context) (*sysconf.SystemUserSetting, error) {
	systemUserSetting, err := sysconf.GetOrDefault(ctx, s.repo, sysconf.SYSTEM_USER_SETTING)
	if err != nil {
		return nil, err
	}
	return systemUserSetting, nil
}

func (s *SysConfigUsecase) UpdateLoginTypes(ctx context.Context, lt *sysconf.LoginTypes) error {
	userID, err := getUserIDFromCtx(ctx)
	if err != nil {
		return err
	}

	err = sysconf.SetWithUserId(ctx, s.repo, sysconf.LOGIN_TYPES_SETTINGS, lt, userID)
	if err != nil {
		return err
	}
	return nil
}

func (s *SysConfigUsecase) UpdateSystemUserSetting(ctx context.Context, su *sysconf.SystemUserSetting) error {
	ssoSettings, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return err
	}
	if !ssoSettings.DashboardSettings.SSOEnforced && !su.EnableEmailPasswordLogin {
		return errors.BadRequest("INVALID_ARGUMENT", "at least one login method must be enabled")
	}

	userID, err := getUserIDFromCtx(ctx)
	if err != nil {
		return err
	}

	err = sysconf.SetWithUserId(ctx, s.repo, sysconf.SYSTEM_USER_SETTING, su, userID)
	if err != nil {
		return err
	}
	return nil
}

func (s *SysConfigUsecase) UpdateSystemUserSettingWithoutUser(ctx context.Context, su *sysconf.SystemUserSetting) error {
	ssoSettings, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return err
	}
	if !ssoSettings.DashboardSettings.SSOEnforced && !su.EnableEmailPasswordLogin {
		return errors.BadRequest("INVALID_ARGUMENT", "at least one login method must be enabled")
	}

	userID := uuid.Nil.String()

	err = sysconf.SetWithUserId(ctx, s.repo, sysconf.SYSTEM_USER_SETTING, su, userID)
	if err != nil {
		return err
	}
	return nil
}

func MaskSensitiveInfo(ssoSettings *sysconf.SSOSettings) *sysconf.SSOSettings {
	// mask SAML certificate
	ssoSettings.SSOIdPProvider.SAMLConfig.Certificate = SSOSettingLengthLimit(ssoSettings.SSOIdPProvider.SAMLConfig.Certificate)

	// mask OIDC client id and secret
	ssoSettings.SSOIdPProvider.OIDCConfig.ClientID = SSOSettingLengthLimit(ssoSettings.SSOIdPProvider.OIDCConfig.ClientID)
	ssoSettings.SSOIdPProvider.OIDCConfig.ClientSecret = SSOSettingLengthLimit(ssoSettings.SSOIdPProvider.OIDCConfig.ClientSecret)

	// mask OAuth2 client id and secret
	ssoSettings.SSOIdPProvider.OAuth2Config.ClientID = SSOSettingLengthLimit(ssoSettings.SSOIdPProvider.OAuth2Config.ClientID)
	ssoSettings.SSOIdPProvider.OAuth2Config.ClientSecret = SSOSettingLengthLimit(ssoSettings.SSOIdPProvider.OAuth2Config.ClientSecret)

	return ssoSettings
}

func SSOSettingLengthLimit(value string) string {
	// SAML certificate
	if strings.HasPrefix(value, "-----BEGIN CERTIFICATE-----") {
		return strings.Repeat("*", 12)
	}

	if value == "" {
		return value
	}

	if len(value) > 8 {
		return value[:6] + strings.Repeat("*", 12) + value[len(value)-2:]
	}

	return strings.Repeat("*", 12)
}

type SAMLSetting struct {
	IdpSSOUrl   string
	SigningCert string
	CallbackUrl string
	AudienceURI string
}

type OIDCSetting struct {
	IssuerUrl    string
	ClientID     string
	ClientSecret string
	CallbackURL  string
	EnablePKCE   bool
}

type OAuth2Setting struct {
	ClientID     string
	ClientSecret string
	AuthUrl      string
	TokenUrl     string
	UserInfoUrl  string
	Scopes       string
	CallbackURL  string
	EnablePKCE   bool
}

// Omitempty on added fields preserves round-trip with legacy base64-JSON rows.
// Non-empty Intent requires EncodeSigned / DecodeSigned; legacy path unsigned.
type State struct {
	RedirectURL    string `json:"redirect_url"`
	AppCode        string `json:"app_code"`
	Intent         SSOIntent `json:"intent,omitempty"`
	UserCode       string `json:"user_code,omitempty"`
	Nonce          string `json:"nonce,omitempty"`
	ReturnTo       string `json:"return_to,omitempty"`
	IdPCallbackURL string `json:"idp_callback_url,omitempty"`
}

func (s *State) Encoded() (string, error) {
	stateBytes, err := json.Marshal(s)
	if err != nil {
		return "", errors2.ErrorEncodeFailed
	}
	encodedState := base64.StdEncoding.EncodeToString(stateBytes)
	return encodedState, nil
}

func DecodeBase64State(encodedBase64State string) (State, error) {
	var state State
	decodedState, err := base64.StdEncoding.DecodeString(encodedBase64State)
	if err != nil {
		return state, errors2.ErrorDecodeFailed
	}

	err = json.Unmarshal(decodedState, &state)
	if err != nil {
		return state, errors2.ErrorDecodeFailed
	}

	return state, nil
}

func WebAppLoginState(relayState string) (State, bool) {
	state, err := DecodeBase64State(relayState)
	if err != nil || state.AppCode == "" {
		return State{}, false
	}
	return state, true
}

func GetSAMLIdProvider(samlSetting SAMLSetting) (*saml2.SAMLServiceProvider, error) {
	x509Certificates := samlSetting.SigningCert

	block, _ := pem.Decode([]byte(x509Certificates))
	if block == nil {
		return nil, errors2.ErrorSSOConfigurationError
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, errors2.ErrorSSOConfigurationError
	}

	certStore := dsig.MemoryX509CertificateStore{
		Roots: []*x509.Certificate{cert},
	}

	samlServiceProvider := &saml2.SAMLServiceProvider{
		IdentityProviderSSOURL:      samlSetting.IdpSSOUrl,
		ServiceProviderIssuer:       samlSetting.CallbackUrl,
		AssertionConsumerServiceURL: samlSetting.CallbackUrl,
		AudienceURI:                 samlSetting.AudienceURI,
		IDPCertificateStore:         &certStore,
		AllowMissingAttributes:      true,
	}
	return samlServiceProvider, nil
}

func (s *SysConfigUsecase) SAMLProvider(ctx context.Context) (*saml2.SAMLServiceProvider, error) {
	sysConfig, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !sysConfig.WorkspaceSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	samlSetting := SAMLSetting{
		IdpSSOUrl:   sysConfig.WorkspaceSettings.SSOIdPProvider.SAMLConfig.IdPSSOUrl,
		SigningCert: sysConfig.WorkspaceSettings.SSOIdPProvider.SAMLConfig.Certificate,
		CallbackUrl: s.DifyConsoleAPIUrl + "/console/api/enterprise/sso/saml/acs",
		AudienceURI: s.DifyConsoleAPIUrl + "/console/api/enterprise/sso/saml/acs",
	}
	return GetSAMLIdProvider(samlSetting)
}

func (s *SysConfigUsecase) OIDCSetting(ctx context.Context) (*OIDCSetting, error) {
	sysConfig, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !sysConfig.WorkspaceSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	ssoSetting := sysConfig.WorkspaceSettings
	return &OIDCSetting{
		ClientID:     ssoSetting.SSOIdPProvider.OIDCConfig.ClientID,
		IssuerUrl:    ssoSetting.SSOIdPProvider.OIDCConfig.IssuerUrl,
		ClientSecret: ssoSetting.SSOIdPProvider.OIDCConfig.ClientSecret,
		CallbackURL:  s.DifyConsoleAPIUrl + "/console/api/enterprise/sso/oidc/callback",
		EnablePKCE:   ssoSetting.SSOIdPProvider.OIDCConfig.EnablePKCE,
	}, nil
}

func (s *SysConfigUsecase) OIDCConfig(ctx context.Context) (*oauth2.Config, *oidc.Provider, bool, error) {
	setting, err := s.OIDCSetting(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	provider, err := oidc.NewProvider(ctx, setting.IssuerUrl)
	if err != nil {
		return nil, nil, false, err
	}

	config := &oauth2.Config{
		ClientID:     setting.ClientID,
		ClientSecret: setting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  setting.CallbackURL,
		// offline_access requests a refresh_token from the IdP. The refresh_token
		// is persisted (encrypted) at SSO callback time so downstream features
		// like MCP identity forwarding can re-mint audience-scoped tokens later.
		Scopes: []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
	}
	return config, provider, setting.EnablePKCE, nil
}

func (s *SysConfigUsecase) MCPIdentityProviders(ctx context.Context) ([]MCPIdentityProvider, error) {
	settings, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	var providers []MCPIdentityProvider
	for _, idp := range []struct {
		settings   *sysconf.SSOSettings
		httpClient *http.Client
	}{
		{settings.WorkspaceSettings, s.consoleSSOClient},
		{settings.WebSettings, s.webSSOClient},
	} {
		if idp.settings == nil || !idp.settings.SSOEnforced {
			continue
		}
		// Only OIDC id_tokens can be checked for issuer and audience; OAuth2
		// IdPs are not supported for built-in MCP identity.
		if cfg := idp.settings.SSOIdPProvider; cfg.Protocol == "oidc" {
			providers = append(providers, MCPIdentityProvider{
				IssuerURL:  cfg.OIDCConfig.IssuerUrl,
				ClientID:   cfg.OIDCConfig.ClientID,
				HTTPClient: idp.httpClient,
			})
		}
	}
	return providers, nil
}

// GetGlobalTenantKeyPair loads the deployment-wide RSA key pair used to encrypt
// at-rest secrets (mirrors the pattern in pkg/sysconf/usecase.go).
// Returned KeyPair is suitable for passing to sysconf.EncryptWithKeyPair /
// sysconf.DecryptWithKeyPair.
func (s *SysConfigUsecase) GetGlobalTenantKeyPair(ctx context.Context) (sysconf.KeyPair, error) {
	kp, err := sysconf.Get(ctx, s.repo, sysconf.GLOBAL_TENANT_KEY_PAIR)
	if err != nil {
		return sysconf.KeyPair{}, err
	}
	return sysconf.KeyPair{
		PublicKey:  kp.PublicKey,
		PrivateKey: kp.PrivateKey,
	}, nil
}

func (s *SysConfigUsecase) OAuth2Setting(ctx context.Context) (*OAuth2Setting, error) {
	sysConfig, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !sysConfig.WorkspaceSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	return &OAuth2Setting{
		ClientID:     sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.ClientID,
		ClientSecret: sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.ClientSecret,
		AuthUrl:      sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.AuthUrl,
		TokenUrl:     sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.TokenUrl,
		UserInfoUrl:  sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.UserInfoUrl,
		Scopes:       sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.Scopes,
		CallbackURL:  s.DifyConsoleAPIUrl + "/console/api/enterprise/sso/oauth2/callback",
		EnablePKCE:   sysConfig.WorkspaceSettings.SSOIdPProvider.OAuth2Config.EnablePKCE,
	}, nil
}

func (s *SysConfigUsecase) OAuth2Config(ctx context.Context) (*oauth2.Config, bool, error) {
	oauth2Setting, err := s.OAuth2Setting(ctx)
	if err != nil {
		return nil, false, err
	}
	config := &oauth2.Config{
		ClientID:     oauth2Setting.ClientID,
		ClientSecret: oauth2Setting.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  oauth2Setting.AuthUrl,
			TokenURL: oauth2Setting.TokenUrl,
		},
		RedirectURL: oauth2Setting.CallbackURL,
		Scopes:      strings.Split(oauth2Setting.Scopes, ","),
	}

	return config, oauth2Setting.EnablePKCE, nil
}

func (s *SysConfigUsecase) WebSAMLSetting(ctx context.Context) (*SAMLSetting, error) {
	ssoSetting, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !ssoSetting.WorkspaceSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}
	return &SAMLSetting{
		IdpSSOUrl:   ssoSetting.WorkspaceSettings.SSOIdPProvider.SAMLConfig.IdPSSOUrl,
		SigningCert: ssoSetting.WorkspaceSettings.SSOIdPProvider.SAMLConfig.Certificate,
		CallbackUrl: s.DifyWebAppAPIUrl + "/api/enterprise/sso/members/saml/acs",
		AudienceURI: s.DifyConsoleAPIUrl + "/console/api/enterprise/sso/saml/acs",
	}, nil
}

func (s *SysConfigUsecase) WebSAMLExternalSetting(ctx context.Context) (*SAMLSetting, error) {
	ssoSetting, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !ssoSetting.WebSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}
	return &SAMLSetting{
		IdpSSOUrl:   ssoSetting.WebSettings.SSOIdPProvider.SAMLConfig.IdPSSOUrl,
		SigningCert: ssoSetting.WebSettings.SSOIdPProvider.SAMLConfig.Certificate,
		CallbackUrl: s.DifyWebAppAPIUrl + "/api/enterprise/sso/saml/acs",
		AudienceURI: s.DifyWebAppAPIUrl + "/api/enterprise/sso/saml/acs",
	}, nil
}

// WebOIDCSetting / WebOIDCExternalSetting return the IdP settings that drive
// published-webapp end-user SSO login. The login methods (see web-sso.go)
// request a refresh_token — the offline_access scope, plus an access_type=offline
// fallback for IdPs that ignore that scope (e.g. Google) — and persist it per
// (tenant, app, end-user) so published-webapp MCP identity forwarding can mint
// forwarded tokens for end-users.
func (s *SysConfigUsecase) WebOIDCSetting(ctx context.Context) (*OIDCSetting, error) {
	ssoSetting, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !ssoSetting.WorkspaceSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}
	return &OIDCSetting{
		ClientID:     ssoSetting.WorkspaceSettings.SSOIdPProvider.OIDCConfig.ClientID,
		IssuerUrl:    ssoSetting.WorkspaceSettings.SSOIdPProvider.OIDCConfig.IssuerUrl,
		ClientSecret: ssoSetting.WorkspaceSettings.SSOIdPProvider.OIDCConfig.ClientSecret,
		CallbackURL:  s.DifyWebAppAPIUrl + "/api/enterprise/sso/members/oidc/callback",
		EnablePKCE:   ssoSetting.WorkspaceSettings.SSOIdPProvider.OIDCConfig.EnablePKCE,
	}, nil

}

func (s *SysConfigUsecase) WebOIDCExternalSetting(ctx context.Context) (*OIDCSetting, error) {
	ssoSetting, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !ssoSetting.WebSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}
	return &OIDCSetting{
		ClientID:     ssoSetting.WebSettings.SSOIdPProvider.OIDCConfig.ClientID,
		IssuerUrl:    ssoSetting.WebSettings.SSOIdPProvider.OIDCConfig.IssuerUrl,
		ClientSecret: ssoSetting.WebSettings.SSOIdPProvider.OIDCConfig.ClientSecret,
		CallbackURL:  s.DifyWebAppAPIUrl + "/api/enterprise/sso/oidc/callback",
		EnablePKCE:   ssoSetting.WebSettings.SSOIdPProvider.OIDCConfig.EnablePKCE,
	}, nil

}

func (s *SysConfigUsecase) WebOAuth2Setting(ctx context.Context) (*OAuth2Setting, error) {
	ssoSetting, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !ssoSetting.WorkspaceSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}
	return &OAuth2Setting{
		ClientID:     ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.ClientID,
		ClientSecret: ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.ClientSecret,
		AuthUrl:      ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.AuthUrl,
		TokenUrl:     ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.TokenUrl,
		UserInfoUrl:  ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.UserInfoUrl,
		Scopes:       ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.Scopes,
		CallbackURL:  s.DifyWebAppAPIUrl + "/api/enterprise/sso/members/oauth2/callback",
		EnablePKCE:   ssoSetting.WorkspaceSettings.SSOIdPProvider.OAuth2Config.EnablePKCE,
	}, nil
}

func (s *SysConfigUsecase) WebOAuth2ExternalSetting(ctx context.Context) (*OAuth2Setting, error) {
	ssoSetting, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !ssoSetting.WebSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}
	return &OAuth2Setting{
		ClientID:     ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.ClientID,
		ClientSecret: ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.ClientSecret,
		AuthUrl:      ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.AuthUrl,
		TokenUrl:     ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.TokenUrl,
		UserInfoUrl:  ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.UserInfoUrl,
		Scopes:       ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.Scopes,
		CallbackURL:  s.DifyWebAppAPIUrl + "/api/enterprise/sso/oauth2/callback",
		EnablePKCE:   ssoSetting.WebSettings.SSOIdPProvider.OAuth2Config.EnablePKCE,
	}, nil
}

// WebOIDCConfig builds the OIDC oauth2.Config for INTERNAL webapp SSO (workspace
// IdP), requesting offline_access so a refresh_token is issued for MCP forwarding.
func (s *SysConfigUsecase) WebOIDCConfig(ctx context.Context) (*oauth2.Config, *oidc.Provider, bool, error) {
	setting, err := s.WebOIDCSetting(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	provider, err := oidc.NewProvider(ctx, setting.IssuerUrl)
	if err != nil {
		return nil, nil, false, err
	}
	config := &oauth2.Config{
		ClientID:     setting.ClientID,
		ClientSecret: setting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  setting.CallbackURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
	}
	return config, provider, setting.EnablePKCE, nil
}

// WebOIDCExternalConfig builds the OIDC oauth2.Config for EXTERNAL webapp SSO
// (WebSettings IdP), requesting offline_access.
func (s *SysConfigUsecase) WebOIDCExternalConfig(ctx context.Context) (*oauth2.Config, *oidc.Provider, bool, error) {
	setting, err := s.WebOIDCExternalSetting(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	provider, err := oidc.NewProvider(ctx, setting.IssuerUrl)
	if err != nil {
		return nil, nil, false, err
	}
	config := &oauth2.Config{
		ClientID:     setting.ClientID,
		ClientSecret: setting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  setting.CallbackURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
	}
	return config, provider, setting.EnablePKCE, nil
}

// WebOAuth2Config builds the OAuth2 oauth2.Config for INTERNAL webapp SSO,
// ensuring offline_access is among the requested scopes.
func (s *SysConfigUsecase) WebOAuth2Config(ctx context.Context) (*oauth2.Config, bool, error) {
	setting, err := s.WebOAuth2Setting(ctx)
	if err != nil {
		return nil, false, err
	}
	return buildWebappOAuth2Config(setting), setting.EnablePKCE, nil
}

// WebOAuth2ExternalConfig builds the OAuth2 oauth2.Config for EXTERNAL webapp SSO.
func (s *SysConfigUsecase) WebOAuth2ExternalConfig(ctx context.Context) (*oauth2.Config, bool, error) {
	setting, err := s.WebOAuth2ExternalSetting(ctx)
	if err != nil {
		return nil, false, err
	}
	return buildWebappOAuth2Config(setting), setting.EnablePKCE, nil
}

// buildWebappOAuth2Config converts an OAuth2Setting to an oauth2.Config and
// guarantees offline_access is present in the scope list (some admin configs omit it).
func buildWebappOAuth2Config(setting *OAuth2Setting) *oauth2.Config {
	scopes := strings.Split(setting.Scopes, ",")
	hasOffline := false
	for i := range scopes {
		scopes[i] = strings.TrimSpace(scopes[i])
		if scopes[i] == "offline_access" {
			hasOffline = true
		}
	}
	if !hasOffline {
		scopes = append(scopes, "offline_access")
	}
	return &oauth2.Config{
		ClientID:     setting.ClientID,
		ClientSecret: setting.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  setting.AuthUrl,
			TokenURL: setting.TokenUrl,
		},
		RedirectURL: setting.CallbackURL,
		Scopes:      scopes,
	}
}

const defaultSSOHTTPTimeout = 30 * time.Second

func ssoHTTPTimeout(c *conf.Server_Enterprise) time.Duration {
	if d := c.GetSsoHttpTimeout(); d != nil && d.AsDuration() > 0 {
		return d.AsDuration()
	}
	return defaultSSOHTTPTimeout
}

func newSSOHTTPClient(skipCertVerify bool, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:           http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: skipCertVerify},
			IdleConnTimeout: 90 * time.Second,
		},
	}
}

func (s *SysConfigUsecase) WithConsoleSSOClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.consoleSSOClient)
}

func (s *SysConfigUsecase) WithWebSSOClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.webSSOClient)
}

func (s *SysConfigUsecase) WithDashboardSSOClient(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, s.dashboardSSOClient)
}

func (s *SysConfigUsecase) DashboardSAMLProvider(ctx context.Context) (*saml2.SAMLServiceProvider, error) {
	sysConfig, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !sysConfig.DashboardSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	samlSetting := SAMLSetting{
		IdpSSOUrl:   sysConfig.DashboardSettings.SSOIdPProvider.SAMLConfig.IdPSSOUrl,
		SigningCert: sysConfig.DashboardSettings.SSOIdPProvider.SAMLConfig.Certificate,
		CallbackUrl: s.EnterpriseUrl + "/v1/dashboard/sso/saml/acs",
		AudienceURI: s.EnterpriseUrl + "/v1/dashboard/sso/saml/acs",
	}
	return GetSAMLIdProvider(samlSetting)
}

func (s *SysConfigUsecase) DashboardOIDCSetting(ctx context.Context) (*OIDCSetting, error) {
	sysConfig, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !sysConfig.DashboardSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	ssoSetting := sysConfig.DashboardSettings
	return &OIDCSetting{
		ClientID:     ssoSetting.SSOIdPProvider.OIDCConfig.ClientID,
		IssuerUrl:    ssoSetting.SSOIdPProvider.OIDCConfig.IssuerUrl,
		ClientSecret: ssoSetting.SSOIdPProvider.OIDCConfig.ClientSecret,
		CallbackURL:  s.EnterpriseUrl + "/v1/dashboard/sso/oidc/callback",
		EnablePKCE:   ssoSetting.SSOIdPProvider.OIDCConfig.EnablePKCE,
	}, nil
}

func (s *SysConfigUsecase) DashboardOIDCConfig(ctx context.Context) (*oauth2.Config, *oidc.Provider, bool, error) {
	setting, err := s.DashboardOIDCSetting(ctx)
	if err != nil {
		return nil, nil, false, err
	}
	provider, err := oidc.NewProvider(ctx, setting.IssuerUrl)
	if err != nil {
		return nil, nil, false, err
	}

	config := &oauth2.Config{
		ClientID:     setting.ClientID,
		ClientSecret: setting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  setting.CallbackURL,
		// offline_access requests a refresh_token from the IdP. Without it the
		// dashboard SSO path would persist an empty refresh_token, breaking
		// later MCP identity-token issuance for dashboard-authenticated users.
		Scopes: []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
	}
	return config, provider, setting.EnablePKCE, nil
}

func (s *SysConfigUsecase) DashboardOAuth2Setting(ctx context.Context) (*OAuth2Setting, error) {
	sysConfig, err := s.GetAuthentication(ctx, false)
	if err != nil {
		return nil, err
	}
	if !sysConfig.DashboardSettings.SSOEnforced {
		return nil, errors2.ErrorSSOConfigurationError
	}

	return &OAuth2Setting{
		ClientID:     sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.ClientID,
		ClientSecret: sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.ClientSecret,
		AuthUrl:      sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.AuthUrl,
		TokenUrl:     sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.TokenUrl,
		UserInfoUrl:  sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.UserInfoUrl,
		Scopes:       sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.Scopes,
		CallbackURL:  s.EnterpriseUrl + "/v1/dashboard/sso/oauth2/callback",
		EnablePKCE:   sysConfig.DashboardSettings.SSOIdPProvider.OAuth2Config.EnablePKCE,
	}, nil
}

func (s *SysConfigUsecase) DashboardOAuth2Config(ctx context.Context) (*oauth2.Config, bool, error) {
	oauth2Setting, err := s.DashboardOAuth2Setting(ctx)
	if err != nil {
		return nil, false, err
	}
	config := &oauth2.Config{
		ClientID:     oauth2Setting.ClientID,
		ClientSecret: oauth2Setting.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  oauth2Setting.AuthUrl,
			TokenURL: oauth2Setting.TokenUrl,
		},
		RedirectURL: oauth2Setting.CallbackURL,
		Scopes:      strings.Split(oauth2Setting.Scopes, ","),
	}

	return config, oauth2Setting.EnablePKCE, nil
}
