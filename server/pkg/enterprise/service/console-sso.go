package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util/oidcemail"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util/pkce"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"github.com/langgenius/dify-enterprise/pkg/util/encoding"
	"github.com/langgenius/dify-enterprise/pkg/util/random"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"golang.org/x/oauth2"
	"google.golang.org/protobuf/types/known/emptypb"
)

const webAppSSONotConfiguredMessage = "SSO sign-in isn't available for this app yet. Please contact your workspace administrator."

type ConsoleSSOService struct {
	v1.UnimplementedConsoleSSOServer
	suc          *biz.SysConfigUsecase
	uc           *biz.UserUsecase
	muc          *biz.MemberUsecase
	luc          *biz.LicenseUsecase
	ssoRepo      biz.SSOUserTokenRepo
	auditEmitter *auditevents.AuditEmitter
	logger       *slog.Logger
	cu           *CookieUsecase
	redis        *redisutil.DifyRedis
}

func NewConsoleSSOService(redis *redisutil.DifyRedis, suc *biz.SysConfigUsecase, uc *biz.UserUsecase, muc *biz.MemberUsecase, luc *biz.LicenseUsecase, ssoRepo biz.SSOUserTokenRepo, auditEmitter *auditevents.AuditEmitter, logger *slog.Logger, cu *CookieUsecase) *ConsoleSSOService {
	return &ConsoleSSOService{
		redis:        redis,
		suc:          suc,
		uc:           uc,
		muc:          muc,
		luc:          luc,
		ssoRepo:      ssoRepo,
		auditEmitter: auditEmitter,
		logger:       logger,
		cu:           cu,
	}
}

func (c *ConsoleSSOService) SAMLLogin(ctx context.Context, _ *emptypb.Empty) (*v1.SAMLLoginReply, error) {
	provider, err := c.suc.SAMLProvider(ctx)
	if err != nil {
		return nil, err
	}

	url, err := provider.BuildAuthURL("")
	if err != nil {
		return nil, err
	}
	return &v1.SAMLLoginReply{
		Url: url,
	}, nil
}

func (c *ConsoleSSOService) SAMLAcs() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		var samlResp string
		var relayState string
		if r.Method == http.MethodPost {
			samlResp = r.FormValue("SAMLResponse")
			relayState = r.FormValue("RelayState")
		}

		provider, err := c.suc.SAMLProvider(ctx)
		if err != nil {
			w.Write([]byte("error saml config"))
			return
		}

		assertionInfo, err := provider.RetrieveAssertionInfo(samlResp)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error retrieve assertion info: %v", err))
			return
		}

		if assertionInfo.WarningInfo.InvalidTime {
			w.Write(fmt.Appendf(nil, "error invalid time: %v", assertionInfo.WarningInfo.InvalidTime))
			return
		}

		if webAppState, ok := biz.WebAppLoginState(relayState); ok {
			c.redirectWebAppLoginRejected(w, r, webAppState)
			return
		}

		loginTypes, err := c.suc.GetLoginTypes(ctx)
		if err != nil {
			w.Write([]byte("error get login types"))
			return
		}

		workspaceQuota, err := c.luc.GetWorkspaceQuota(ctx)
		if err != nil {
			w.Write([]byte("error get workspace quota"))
			return
		}
		settings, err := c.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		refreshTokenExpiry := time.Duration(settings.WorkspaceSettings.SessionTimeout) * 24 * time.Hour
		if refreshTokenExpiry <= 0 {
			refreshTokenExpiry = 24 * time.Hour * 30 // 30 days
		}
		result, err := c.muc.SSOLoginWithEmail(ctx, assertionInfo.NameID, loginTypes.IsAllowRegister, loginTypes.IsAllowCreateWorkspace, !workspaceQuota.IsAllowed(), refreshTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/signin?message=%s", c.suc.DifyConsoleWebUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		c.cu.SetCookie(r, w, result.Token, result.RefreshToken, Console)
		c.cu.SetCsrfToken(ctx, r, w, Console, result.Account.ID)
		p := fmt.Sprintf("%s/signin", c.suc.DifyConsoleWebUrl)
		http.Redirect(w, r, p, http.StatusMovedPermanently)

		ipAddress := auditevents.GetClientIP(r)
		err = c.emitConsoleSSOLoginEvent(result, ipAddress)
		if err != nil {
			c.logger.Error("failed to emit console sso login event", "error", err)
		}

	})
}

func (c *ConsoleSSOService) redirectWebAppLoginRejected(w http.ResponseWriter, r *http.Request, state biz.State) {
	c.logger.Warn("web app SAML login reached the console callback; register the members web app callback at the IdP",
		"app_code", state.AppCode,
		"expected_callback", c.suc.DifyWebAppAPIUrl+"/api/enterprise/sso/members/saml/acs")

	query := url.Values{}
	query.Set("message", webAppSSONotConfiguredMessage)
	query.Set("redirect_url", state.RedirectURL)
	http.Redirect(w, r, c.suc.DifyWebAppUrl+"/webapp-signin?"+query.Encode(), http.StatusMovedPermanently)
}

func (c *ConsoleSSOService) OIDCLogin(ctx context.Context, _ *emptypb.Empty) (*v1.OIDCReply, error) {
	ctx = c.suc.WithConsoleSSOClient(ctx)
	oconfig, provider, enablePKCE, err := c.suc.OIDCConfig(ctx)
	if err != nil {
		return nil, err
	}
	offlineAccessSupported := oidcSupportsOfflineAccess(provider)
	state, err := random.RandomURLSafe(32)
	if err != nil {
		return nil, err
	}
	var url string
	if enablePKCE {
		verifier, err := random.RandomURLSafe(64)
		if err != nil {
			return nil, err
		}
		codeChallenge := encoding.Sha256Base64URL(verifier)

		cache := c.redis.NewCache()
		err = cache.Set(ctx, "oidc_pkce:"+state, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = oconfig.AuthCodeURL(state, append(refreshTokenAuthParams(offlineAccessSupported),
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)...)
	} else {
		url = oconfig.AuthCodeURL(state, refreshTokenAuthParams(offlineAccessSupported)...)
	}

	return &v1.OIDCReply{
		Url:   url,
		State: state,
	}, nil
}

func (c *ConsoleSSOService) OIDCCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = c.suc.WithConsoleSSOClient(ctx)
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		state := r.FormValue("state")
		code := r.FormValue("code")

		stateFromCookie, err := getCookie(r, "user-oidc-state")
		if err != nil {
			w.Write(fmt.Appendf(nil, "error cookie not found: %v", err))
			return
		}

		if stateFromCookie != state || state == "" || code == "" {
			w.Write(fmt.Appendf(nil, "error state incorrect: %v", err))
			return
		}
		oconfig, provider, enablePKCE, err := c.suc.OIDCConfig(ctx)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error config error: %v", err))
			return
		}

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, oconfig, enablePKCE, c.redis.NewCache(), "oidc_pkce:"+state, code, state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error exchange token: %v", err))
			return
		}

		email, err := oidcemail.Resolve(ctx, provider, oconfig.ClientID, oauth2Token)
		if err != nil {
			w.Write([]byte("error get user info"))
			return
		}

		loginTypes, err := c.suc.GetLoginTypes(ctx)
		if err != nil {
			w.Write([]byte("error get login types"))
			return
		}

		workspaceQuota, err := c.luc.GetWorkspaceQuota(ctx)
		if err != nil {
			w.Write([]byte("error get workspace quota"))
			return
		}
		settings, err := c.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		refreshTokenExpiry := time.Duration(settings.WorkspaceSettings.SessionTimeout) * 24 * time.Hour
		if refreshTokenExpiry <= 0 {
			refreshTokenExpiry = 24 * time.Hour * 30 // 30 days
		}
		result, err := c.muc.SSOLoginWithEmail(ctx, email, loginTypes.IsAllowRegister, loginTypes.IsAllowCreateWorkspace, !workspaceQuota.IsAllowed(), refreshTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/signin?message=%s", c.suc.DifyConsoleWebUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// Persist the IdP-issued refresh token (encrypted) for downstream identity
		// forwarding (MCP). Failures are logged but never abort the login.
		persistSSORefreshToken(
			ctx, c.logger, c.ssoRepo, c.suc,
			result.Account.ID, oauth2Token.RefreshToken,
		)

		c.cu.SetCookie(r, w, result.Token, result.RefreshToken, Console)
		c.cu.SetCsrfToken(ctx, r, w, Console, result.Account.ID)
		p := fmt.Sprintf("%s/signin", c.suc.DifyConsoleWebUrl)
		http.Redirect(w, r, p, http.StatusMovedPermanently)

		ipAddress := auditevents.GetClientIP(r)
		err = c.emitConsoleSSOLoginEvent(result, ipAddress)
		if err != nil {
			c.logger.Error("failed to emit console sso login event", "error", err)
		}

	})
}

func (c *ConsoleSSOService) OAuth2Login(ctx context.Context, _ *emptypb.Empty) (*v1.OAuth2LoginReply, error) {
	oauth2Setting, err := c.suc.OAuth2Setting(ctx)
	if err != nil {
		return nil, err
	}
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

	offlineAccessSupported := oauth2ScopesRequestRefresh(oauth2Setting.Scopes)

	state, err := random.RandomURLSafe(32)
	if err != nil {
		return nil, err
	}
	var url string
	if oauth2Setting.EnablePKCE {
		verifier, err := random.RandomURLSafe(64)
		if err != nil {
			return nil, err
		}
		codeChallenge := encoding.Sha256Base64URL(verifier)

		cache := c.redis.NewCache()
		err = cache.Set(ctx, "oauth2_pkce:"+state, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = config.AuthCodeURL(state, append(refreshTokenAuthParams(offlineAccessSupported),
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)...)
	} else {
		url = config.AuthCodeURL(state, refreshTokenAuthParams(offlineAccessSupported)...)
	}

	return &v1.OAuth2LoginReply{
		Url:   url,
		State: state,
	}, nil
}

// refreshTokenAuthParams returns the extra authorization params needed to get a
// refresh_token from IdPs that can mint one but not via the offline_access scope
// (Google, AWS Cognito, and anything shaped like them) — they need
// access_type=offline + prompt=consent. When offline_access works, behaviour is
// unchanged. The decision is by capability, not vendor name: the caller passes
// whether offline_access is supported.
func refreshTokenAuthParams(offlineAccessSupported bool) []oauth2.AuthCodeOption {
	if offlineAccessSupported {
		return nil
	}
	return []oauth2.AuthCodeOption{
		oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "consent"),
	}
}

// oidcSupportsOfflineAccess reports whether the IdP advertises offline_access in
// its discovery metadata (scopes_supported) — the vendor-neutral "Google-like"
// signal. Unreadable or absent metadata is treated as supported, so a compliant
// IdP is never second-guessed.
func oidcSupportsOfflineAccess(provider *oidc.Provider) bool {
	if provider == nil {
		return true
	}
	var meta struct {
		ScopesSupported []string `json:"scopes_supported"`
	}
	if err := provider.Claims(&meta); err != nil || len(meta.ScopesSupported) == 0 {
		return true
	}
	return slices.Contains(meta.ScopesSupported, oidc.ScopeOfflineAccess)
}

// oauth2ScopesRequestRefresh reports whether the admin-configured OAuth2 scopes
// already ask for a refresh_token (offline_access, or Salesforce's
// refresh_token). The OAuth2 path has no discovery doc, so the configured scopes
// are the capability signal.
func oauth2ScopesRequestRefresh(scopes string) bool {
	for _, s := range strings.Split(scopes, ",") {
		switch strings.TrimSpace(s) {
		case oidc.ScopeOfflineAccess, "refresh_token":
			return true
		}
	}
	return false
}

func (c *ConsoleSSOService) OAuth2Callback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = c.suc.WithConsoleSSOClient(ctx)
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		state := r.FormValue("state")
		code := r.FormValue("code")

		stateFromCookie, err := getCookie(r, "user-oauth2-state")
		if err != nil {
			w.Write(fmt.Appendf(nil, "error cookie not found: %v", err))
			return
		}

		if stateFromCookie != state || state == "" || code == "" {
			w.Write(fmt.Appendf(nil, "error state incorrect: %v", err))
			return
		}

		oauth2Setting, err := c.suc.OAuth2Setting(ctx)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error get settings: %v", err))
			return
		}

		config, enablePKCE, err := c.suc.OAuth2Config(ctx)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error oauth2 config: %v", err))
			return
		}

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, config, enablePKCE, c.redis.NewCache(), "oauth2_pkce:"+state, code, state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error exchange token: %v", err))
			return
		}

		c.logger.Info("Refresh token obtained", "refresh_token_present", oauth2Token.RefreshToken != "")

		tokenSource := config.TokenSource(ctx, oauth2Token)
		client := oauth2.NewClient(ctx, tokenSource)

		resp, err := client.Get(oauth2Setting.UserInfoUrl)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error get user info: %v", err))
			return
		}
		defer resp.Body.Close()
		userInfoResp, err := io.ReadAll(resp.Body)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error read user info: %v", err))
			return
		}

		var userInfo userInfoRaw
		if err := json.Unmarshal(userInfoResp, &userInfo); err != nil {
			w.Write([]byte("error read user info"))
			return
		}

		if userInfo.Email == "" {
			w.Write([]byte("error userinfo email not found"))
			return
		}

		loginTypes, err := c.suc.GetLoginTypes(ctx)
		if err != nil {
			w.Write([]byte("error get login types"))
			return
		}

		workspaceQuota, err := c.luc.GetWorkspaceQuota(ctx)
		if err != nil {
			w.Write([]byte("error get workspace quota"))
			return
		}
		settings, err := c.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		refreshTokenExpiry := time.Duration(settings.WorkspaceSettings.SessionTimeout) * 24 * time.Hour
		if refreshTokenExpiry <= 0 {
			refreshTokenExpiry = 24 * time.Hour * 30 // 30 days
		}
		result, err := c.muc.SSOLoginWithEmail(ctx, userInfo.Email, loginTypes.IsAllowRegister, loginTypes.IsAllowCreateWorkspace, !workspaceQuota.IsAllowed(), refreshTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/signin?message=%s", c.suc.DifyConsoleWebUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// Persist the IdP-issued OAuth2 refresh token (encrypted) for downstream
		// identity forwarding (MCP). Same helper / storage as the OIDC path —
		// the only difference at issuance time is the manager will forward
		// access_token instead of id_token (handled in SSOTokenManager).
		persistSSORefreshToken(
			ctx, c.logger, c.ssoRepo, c.suc,
			result.Account.ID, oauth2Token.RefreshToken,
		)

		c.cu.SetCookie(r, w, result.Token, result.RefreshToken, Console)
		c.cu.SetCsrfToken(ctx, r, w, Console, result.Account.ID)
		p := fmt.Sprintf("%s/signin", c.suc.DifyConsoleWebUrl)
		http.Redirect(w, r, p, http.StatusMovedPermanently)

		ipAddress := auditevents.GetClientIP(r)
		err = c.emitConsoleSSOLoginEvent(result, ipAddress)
		if err != nil {
			c.logger.Error("failed to emit console sso login event", "error", err)
		}

	})
}

func (c *ConsoleSSOService) emitConsoleSSOLoginEvent(loginResult *biz.SSOLoginResult, ipAddress string) error {
	// mask sensitive data
	loginResult.Token = ""
	loginResult.RefreshToken = ""
	loginResult.Account.Password = ""
	loginResult.Account.PasswordSalt = ""

	rawResult, err := json.Marshal(loginResult)
	if err != nil {
		return err
	}

	// check if new account is created
	if loginResult.IsAccountNew {
		err = c.auditEmitter.Emit(&auditevents.AuditEntryV1{
			Method:     "POST",
			Path:       "/console_sso_login_account_new",
			Response:   rawResult,
			UserId:     loginResult.Account.ID,
			ClientIP:   ipAddress,
			Timestamp:  time.Now().Unix(),
			StatusCode: 200,
		})
		if err != nil {
			return err
		}
	}

	// check if new workspace is created
	if loginResult.IsWorkspaceNew {
		err = c.auditEmitter.Emit(&auditevents.AuditEntryV1{
			Method:     "POST",
			Path:       "/console_sso_login_workspace_new",
			Response:   rawResult,
			UserId:     loginResult.Account.ID,
			ClientIP:   ipAddress,
			Timestamp:  time.Now().Unix(),
			StatusCode: 200,
		})
		if err != nil {
			return err
		}
	}

	// log account login
	err = c.auditEmitter.Emit(&auditevents.AuditEntryV1{
		Method:     "POST",
		Path:       "/console_sso_login_account_login",
		UserId:     loginResult.Account.ID,
		ClientIP:   ipAddress,
		Timestamp:  time.Now().Unix(),
		StatusCode: 200,
	})
	if err != nil {
		return err
	}
	// c.log.Infof("emit console sso login account login event: %s (in %s)", loginResult.Account.ID, ipAddress)
	return nil
}

type userInfoRaw struct {
	Subject string `json:"sub"`
	Profile string `json:"profile"`
	Email   string `json:"email"`
}

func getCookie(r *http.Request, name string) (string, error) {
	cookie, err := r.Cookie(name)
	if err != nil {
		return "", err
	}
	return cookie.Value, nil
}
