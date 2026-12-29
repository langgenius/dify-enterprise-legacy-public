package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"log/slog"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/langgenius/dify-enterprise/pkg/access"
	appdeploybiz "github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/util/contextkeys"
	"github.com/langgenius/dify-enterprise/pkg/util/encoding"
	"github.com/langgenius/dify-enterprise/pkg/util/random"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	saml2 "github.com/russellhaering/gosaml2"
	"golang.org/x/oauth2"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util/oidcemail"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/util/pkce"
)

// Prefer the verified <saml:Issuer> over admin config — it's bound to the
// IdP signing cert. Admin URL only as fallback for assertions missing it.
func extractSAMLIssuer(info *saml2.AssertionInfo, idpSSOURL string) string {
	if info != nil {
		for i := range info.Assertions {
			if info.Assertions[i].Issuer != nil {
				if v := strings.TrimSpace(info.Assertions[i].Issuer.Value); v != "" {
					return v
				}
			}
		}
	}
	return idpSSOURL
}

// Plain OAuth2 has no iss claim — synthesise scheme://host from the
// admin-configured authorize URL.
func oauth2IssuerFromAuthURL(authURL string) string {
	u, err := url.Parse(authURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return authURL
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}

type WebSSOService struct {
	v1.UnimplementedWebSSOServer
	suc           *biz.SysConfigUsecase
	uc            *biz.UserUsecase
	muc           *biz.MemberUsecase
	wuc           *biz.WebAppUsecase
	auditEmitter  *auditevents.AuditEmitter
	logger        *slog.Logger
	cu            *CookieUsecase
	redis         *redisutil.DifyRedis
	deviceFlow    *DeviceFlowDispatcher
	webappSSORepo biz.WebAppSSOUserTokenRepo
	envWebApps    *appdeploybiz.EnvironmentWebAppSettingUsecase
}

func NewWebSSOService(redis *redisutil.DifyRedis, auditEmitter *auditevents.AuditEmitter, wuc *biz.WebAppUsecase, suc *biz.SysConfigUsecase, uc *biz.UserUsecase, muc *biz.MemberUsecase, logger *slog.Logger, cu *CookieUsecase, deviceFlow *DeviceFlowDispatcher, webappSSORepo biz.WebAppSSOUserTokenRepo, envWebApps *appdeploybiz.EnvironmentWebAppSettingUsecase) *WebSSOService {
	return &WebSSOService{
		redis:         redis,
		suc:           suc,
		uc:            uc,
		muc:           muc,
		wuc:           wuc,
		auditEmitter:  auditEmitter,
		logger:        logger,
		cu:            cu,
		deviceFlow:    deviceFlow,
		webappSSORepo: webappSSORepo,
		envWebApps:    envWebApps,
	}
}

// WebSSO Internal
func (ws *WebSSOService) WebSAMLLogin(ctx context.Context, req *v1.WebSAMLLoginReq) (*v1.WebSAMLLoginReply, error) {
	samlSetting, err := ws.suc.WebSAMLSetting(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := biz.GetSAMLIdProvider(*samlSetting)
	if err != nil {
		return nil, err
	}

	// check if app is ready for visit
	if ok, err := ws.wuc.IsWebAppReadyForVisit(ctx, req.AppCode); !ok || err != nil {
		return nil, err
	}

	state := &biz.State{
		RedirectURL: req.RedirectUrl,
		AppCode:     req.AppCode,
	}

	stateB64, err := state.Encoded()
	if err != nil {
		return nil, err
	}

	url, err := provider.BuildAuthURL(stateB64)
	if err != nil {
		return nil, err
	}

	return &v1.WebSAMLLoginReply{
		Url: url,
	}, nil
}

// under insecure mode, we need to add the token to the redirect url
// because cookie with same site none requires secure context
func (ws *WebSSOService) redirectWithTokenOrCookie(w http.ResponseWriter, r *http.Request, token string, redirectURL string) {
	p := fmt.Sprintf("%s/webapp-signin?redirect_url=%s", ws.suc.DifyWebAppUrl, redirectURL)
	if !ws.cu.IsSecure() {
		p = p + "&web_sso_token=" + token
	} else {
		ws.cu.SetCookie(r, w, token, "", WebApp)
	}
	http.Redirect(w, r, p, http.StatusMovedPermanently)
}

func (ws *WebSSOService) WebSAMLAcs() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		var samlResp string
		var relayState string
		if r.Method == http.MethodPost {
			samlResp = r.FormValue("SAMLResponse")
			relayState = r.FormValue("RelayState")
		}
		samlSetting, err := ws.suc.WebSAMLSetting(ctx)
		if err != nil {
			w.Write([]byte("error saml config"))
			return
		}

		provider, err := biz.GetSAMLIdProvider(*samlSetting)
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

		state, err := biz.DecodeBase64State(relayState)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error decode state: %v", err))
			return
		}

		// verify if user is allowed to login
		err = ws.verifyUserPermission(ctx, state.AppCode, assertionInfo.NameID)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, state.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		settings, err := ws.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		accessTokenExpiry := time.Duration(settings.WorkspaceSettings.SessionTimeout) * 24 * time.Hour
		if accessTokenExpiry <= 0 {
			accessTokenExpiry = 24 * time.Hour
		}
		loginResult, err := ws.muc.WebSSOLogin(ctx, assertionInfo.NameID, state.AppCode, accessTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s", ws.suc.DifyWebAppUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		ws.redirectWithTokenOrCookie(w, r, loginResult.Token, state.RedirectURL)
	})
}

func (ws *WebSSOService) WebOIDCLogin(ctx context.Context, req *v1.WebOIDCLoginReq) (*v1.WebOIDCLoginReply, error) {
	ctx = ws.suc.WithWebSSOClient(ctx)
	oidcSetting, err := ws.suc.WebOIDCSetting(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := oidc.NewProvider(ctx, oidcSetting.IssuerUrl)
	if err != nil {
		return nil, err
	}

	config := oauth2.Config{
		ClientID:     oidcSetting.ClientID,
		ClientSecret: oidcSetting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  oidcSetting.CallbackURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
	}

	// check if app is ready for visit
	if ok, err := ws.wuc.IsWebAppReadyForVisit(ctx, req.AppCode); !ok || err != nil {
		return nil, err
	}

	state := &biz.State{
		RedirectURL: req.RedirectUrl,
		AppCode:     req.AppCode,
	}

	stateB64, err := state.Encoded()
	if err != nil {
		return nil, err
	}

	refreshParams := refreshTokenAuthParams(oidcSupportsOfflineAccess(provider))

	var url string
	if oidcSetting.EnablePKCE {
		verifier, err := random.RandomURLSafe(64)
		if err != nil {
			return nil, err
		}
		codeChallenge := encoding.Sha256Base64URL(verifier)

		cache := ws.redis.NewCache()
		err = cache.Set(ctx, "web_oidc_pkce:"+stateB64, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = config.AuthCodeURL(stateB64, append(refreshParams,
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)...)
	} else {
		url = config.AuthCodeURL(stateB64, refreshParams...)
	}

	return &v1.WebOIDCLoginReply{
		Url: url,
	}, nil
}

func (ws *WebSSOService) WebOIDCCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = ws.suc.WithWebSSOClient(ctx)
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		state := r.FormValue("state")
		code := r.FormValue("code")
		oidcSetting, err := ws.suc.WebOIDCSetting(ctx)
		if err != nil {
			w.Write([]byte("error config error"))
			return
		}
		provider, err := oidc.NewProvider(ctx, oidcSetting.IssuerUrl)
		if err != nil {
			w.Write([]byte("error config error"))
			return
		}

		config := oauth2.Config{
			ClientID:     oidcSetting.ClientID,
			ClientSecret: oidcSetting.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  oidcSetting.CallbackURL,
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
		}

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, &config, oidcSetting.EnablePKCE, ws.redis.NewCache(), "web_oidc_pkce:"+state, code, state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error exchange token: %v", err))
			return
		}

		email, err := oidcemail.Resolve(ctx, provider, oidcSetting.ClientID, oauth2Token)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error get user info: %v", err))
			return
		}

		nState, err := biz.DecodeBase64State(state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error decode state: %v", err))
			return
		}

		// verify if user is allowed to login
		err = ws.verifyUserPermission(ctx, nState.AppCode, email)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, nState.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		settings, err := ws.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		accessTokenExpiry := time.Duration(settings.WorkspaceSettings.SessionTimeout) * 24 * time.Hour
		if accessTokenExpiry <= 0 {
			accessTokenExpiry = 24 * time.Hour
		}
		loginResult, err := ws.muc.WebSSOLogin(ctx, email, nState.AppCode, accessTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s", ws.suc.DifyWebAppUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		// Persist the IdP refresh token (encrypted) for MCP identity forwarding.
		// idp_ref="workspace": internal webapp SSO uses the workspace IdP.
		accountID := ""
		if loginResult.User != nil {
			accountID = loginResult.User.ID
		}
		persistWebAppSSORefreshToken(ctx, ws.logger, ws.webappSSORepo, ws.suc,
			loginResult.TenantID, loginResult.AppID, loginResult.EndUserID,
			"workspace", email, accountID, oauth2Token.RefreshToken)
		ws.redirectWithTokenOrCookie(w, r, loginResult.Token, nState.RedirectURL)

		ipAddress := auditevents.GetClientIP(r)
		err = ws.emitWebSSOLoginEvent(loginResult, ipAddress)
		if err != nil {
			ws.logger.Error("failed to emit web sso login event", "error", err)
		}

	})
}

func (ws *WebSSOService) WebOauth2Login(ctx context.Context, req *v1.WebOAuth2LoginReq) (*v1.WebOAuth2LoginReply, error) {
	oauth2Setting, err := ws.suc.WebOAuth2Setting(ctx)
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

	// check if app is ready for visit
	if ok, err := ws.wuc.IsWebAppReadyForVisit(ctx, req.AppCode); !ok || err != nil {
		return nil, err
	}

	state := &biz.State{
		RedirectURL: req.RedirectUrl,
		AppCode:     req.AppCode,
	}

	stateB64, err := state.Encoded()
	if err != nil {
		return nil, err
	}

	refreshParams := refreshTokenAuthParams(oauth2ScopesRequestRefresh(oauth2Setting.Scopes))

	var url string
	if oauth2Setting.EnablePKCE {
		verifier, err := random.RandomURLSafe(64)
		if err != nil {
			return nil, err
		}
		codeChallenge := encoding.Sha256Base64URL(verifier)

		cache := ws.redis.NewCache()
		err = cache.Set(ctx, "web_oauth2_pkce:"+stateB64, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = config.AuthCodeURL(stateB64, append(refreshParams,
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)...)
	} else {
		url = config.AuthCodeURL(stateB64, refreshParams...)
	}
	return &v1.WebOAuth2LoginReply{
		Url:   url,
		State: stateB64,
	}, nil
}

func (ws *WebSSOService) WebOauth2Callback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = ws.suc.WithWebSSOClient(ctx)
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		state := r.FormValue("state")
		code := r.FormValue("code")

		oauth2Setting, err := ws.suc.WebOAuth2Setting(ctx)
		if err != nil {
			w.Write([]byte("error get settings"))
			return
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

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, &config, oauth2Setting.EnablePKCE, ws.redis.NewCache(), "web_oauth2_pkce:"+state, code, state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error exchange token: %v", err))
			return
		}
		// refresh_token is captured below for MCP forwarding; never logged.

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

		nState, err := biz.DecodeBase64State(state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error decode state: %v", err))
			return
		}

		// verify if user is allowed to login
		err = ws.verifyUserPermission(ctx, nState.AppCode, userInfo.Email)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, nState.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		settings, err := ws.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		accessTokenExpiry := time.Duration(settings.WorkspaceSettings.SessionTimeout) * 24 * time.Hour
		if accessTokenExpiry <= 0 {
			accessTokenExpiry = 24 * time.Hour
		}
		loginResult, err := ws.muc.WebSSOLogin(ctx, userInfo.Email, nState.AppCode, accessTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s", ws.suc.DifyWebAppUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return

		}
		// Persist the IdP refresh token (encrypted) for MCP identity forwarding.
		// idp_ref="workspace": internal webapp SSO uses the workspace IdP.
		accountID := ""
		if loginResult.User != nil {
			accountID = loginResult.User.ID
		}
		persistWebAppSSORefreshToken(ctx, ws.logger, ws.webappSSORepo, ws.suc,
			loginResult.TenantID, loginResult.AppID, loginResult.EndUserID,
			"workspace", userInfo.Email, accountID, oauth2Token.RefreshToken)
		ws.redirectWithTokenOrCookie(w, r, loginResult.Token, nState.RedirectURL)

		ipAddress := auditevents.GetClientIP(r)
		err = ws.emitWebSSOLoginEvent(loginResult, ipAddress)
		if err != nil {
			ws.logger.Error("failed to emit web sso login event", "error", err)
		}

	})
}

// WebSSO External
func (ws *WebSSOService) WebSAMLExternalLogin(ctx context.Context, req *v1.WebSAMLLoginReq) (*v1.WebSAMLLoginReply, error) {
	samlSetting, err := ws.suc.WebSAMLExternalSetting(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := biz.GetSAMLIdProvider(*samlSetting)
	if err != nil {
		return nil, err
	}

	// check if app is ready for visit
	if ok, err := ws.isExternalWebAppReadyForVisit(ctx, req.AppCode); !ok || err != nil {
		return nil, err
	}

	state := &biz.State{
		RedirectURL: req.RedirectUrl,
		AppCode:     req.AppCode,
	}

	stateB64, err := state.Encoded()
	if err != nil {
		return nil, err
	}

	url, err := provider.BuildAuthURL(stateB64)
	if err != nil {
		return nil, err
	}

	return &v1.WebSAMLLoginReply{
		Url: url,
	}, nil
}

func (ws *WebSSOService) WebOIDCExternalLogin(ctx context.Context, req *v1.WebOIDCLoginReq) (*v1.WebOIDCLoginReply, error) {
	ctx = ws.suc.WithWebSSOClient(ctx)
	oidcSetting, err := ws.suc.WebOIDCExternalSetting(ctx)
	if err != nil {
		return nil, err
	}

	provider, err := oidc.NewProvider(ctx, oidcSetting.IssuerUrl)
	if err != nil {
		return nil, err
	}

	config := oauth2.Config{
		ClientID:     oidcSetting.ClientID,
		ClientSecret: oidcSetting.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  oidcSetting.CallbackURL,
		Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
	}

	// check if app is ready for visit
	if ok, err := ws.isExternalWebAppReadyForVisit(ctx, req.AppCode); !ok || err != nil {
		return nil, err
	}

	state := &biz.State{
		RedirectURL: req.RedirectUrl,
		AppCode:     req.AppCode,
	}

	stateB64, err := state.Encoded()
	if err != nil {
		return nil, err
	}

	refreshParams := refreshTokenAuthParams(oidcSupportsOfflineAccess(provider))

	var url string
	if oidcSetting.EnablePKCE {
		verifier, err := random.RandomURLSafe(64)
		if err != nil {
			return nil, err
		}
		codeChallenge := encoding.Sha256Base64URL(verifier)

		cache := ws.redis.NewCache()
		err = cache.Set(ctx, "web_external_oidc_pkce:"+stateB64, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = config.AuthCodeURL(stateB64, append(refreshParams,
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)...)
	} else {
		url = config.AuthCodeURL(stateB64, refreshParams...)
	}

	return &v1.WebOIDCLoginReply{
		Url: url,
	}, nil
}

func (ws *WebSSOService) WebOauth2ExternalLogin(ctx context.Context, req *v1.WebOAuth2LoginReq) (*v1.WebOAuth2LoginReply, error) {
	oauth2Setting, err := ws.suc.WebOAuth2ExternalSetting(ctx)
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

	// check if app is ready for visit
	if ok, err := ws.isExternalWebAppReadyForVisit(ctx, req.AppCode); !ok || err != nil {
		return nil, err
	}

	state := &biz.State{
		RedirectURL: req.RedirectUrl,
		AppCode:     req.AppCode,
	}

	stateB64, err := state.Encoded()
	if err != nil {
		return nil, err
	}

	refreshParams := refreshTokenAuthParams(oauth2ScopesRequestRefresh(oauth2Setting.Scopes))

	var url string
	if oauth2Setting.EnablePKCE {
		verifier, err := random.RandomURLSafe(64)
		if err != nil {
			return nil, err
		}
		codeChallenge := encoding.Sha256Base64URL(verifier)

		cache := ws.redis.NewCache()
		err = cache.Set(ctx, "web_external_oauth2_pkce:"+stateB64, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = config.AuthCodeURL(stateB64, append(refreshParams,
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)...)
	} else {
		url = config.AuthCodeURL(stateB64, refreshParams...)
	}
	return &v1.WebOAuth2LoginReply{
		Url:   url,
		State: stateB64,
	}, nil
}

func (ws *WebSSOService) WebSAMLExternalAcs() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		var samlResp string
		var relayState string
		if r.Method == http.MethodPost {
			samlResp = r.FormValue("SAMLResponse")
			relayState = r.FormValue("RelayState")
		}
		state, stateVerified := ws.deviceFlow.DecodeState(relayState)
		respond := ws.deviceFlow.ErrorResponder(w, r, state, stateVerified)

		samlSetting, err := ws.suc.WebSAMLExternalSetting(ctx)
		if err != nil {
			respond("error saml config")
			return
		}

		provider, err := biz.GetSAMLIdProvider(*samlSetting)
		if err != nil {
			respond("error saml config")
			return
		}

		assertionInfo, err := provider.RetrieveAssertionInfo(samlResp)
		if err != nil {
			respond("error saml response")
			return
		}
		if assertionInfo.WarningInfo.InvalidTime {
			respond("error invalid time")
			return
		}

		samlIssuer := extractSAMLIssuer(assertionInfo, samlSetting.IdpSSOUrl)
		if ws.deviceFlow.Handle(w, r, state, stateVerified, assertionInfo.NameID, samlIssuer) {
			return
		}

		envWebApp, err := ws.resolveEnvironmentWebApp(ctx, state.AppCode)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, state.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// verify if user is allowed to login
		err = ws.verifyExternalUserPermission(ctx, state.AppCode, envWebApp)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, state.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		settings, err := ws.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		accessTokenExpiry := time.Duration(settings.WebSettings.SessionTimeout) * 24 * time.Hour
		if accessTokenExpiry <= 0 {
			accessTokenExpiry = 24 * time.Hour
		}
		loginResult, err := ws.externalLogin(ctx, assertionInfo.NameID, state.AppCode, envWebApp, accessTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s", ws.suc.DifyWebAppUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		ws.redirectWithTokenOrCookie(w, r, loginResult.Token, state.RedirectURL)
	})
}

func (ws *WebSSOService) WebOIDCExternalCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = ws.suc.WithWebSSOClient(ctx)
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		state := r.FormValue("state")
		code := r.FormValue("code")
		nState, nStateVerified := ws.deviceFlow.DecodeState(state)
		respond := ws.deviceFlow.ErrorResponder(w, r, nState, nStateVerified)

		if idpErr := r.FormValue("error"); idpErr != "" {
			respond(fmt.Sprintf("error idp: %v", idpErr))
			return
		}

		oidcSetting, err := ws.suc.WebOIDCExternalSetting(ctx)
		if err != nil {
			respond("error config error")
			return
		}
		provider, err := oidc.NewProvider(ctx, oidcSetting.IssuerUrl)
		if err != nil {
			respond("error config error")
			return
		}

		config := oauth2.Config{
			ClientID:     oidcSetting.ClientID,
			ClientSecret: oidcSetting.ClientSecret,
			Endpoint:     provider.Endpoint(),
			RedirectURL:  oidcSetting.CallbackURL,
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email", "offline_access"},
		}

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, &config, oidcSetting.EnablePKCE, ws.redis.NewCache(), "web_external_oidc_pkce:"+state, code, state)
		if err != nil {
			respond(fmt.Sprintf("error exchange token: %v", err))
			return
		}

		email, err := oidcemail.Resolve(ctx, provider, oidcSetting.ClientID, oauth2Token)
		if err != nil {
			respond("error get user info")
			return
		}

		if ws.deviceFlow.Handle(w, r, nState, nStateVerified, email, oidcSetting.IssuerUrl) {
			return
		}

		envWebApp, err := ws.resolveEnvironmentWebApp(ctx, nState.AppCode)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, nState.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// verify if user is allowed to login
		err = ws.verifyExternalUserPermission(ctx, nState.AppCode, envWebApp)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, nState.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		settings, err := ws.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		accessTokenExpiry := time.Duration(settings.WebSettings.SessionTimeout) * 24 * time.Hour
		if accessTokenExpiry <= 0 {
			accessTokenExpiry = 24 * time.Hour
		}
		loginResult, err := ws.externalLogin(ctx, email, nState.AppCode, envWebApp, accessTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s", ws.suc.DifyWebAppUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		// Persist the IdP refresh token (encrypted) for MCP identity forwarding.
		// idp_ref="web": external webapp SSO uses the WebSettings IdP; no dify Account.
		persistWebAppSSORefreshToken(ctx, ws.logger, ws.webappSSORepo, ws.suc,
			loginResult.TenantID, loginResult.AppID, loginResult.EndUserID,
			"web", email, "", oauth2Token.RefreshToken)
		ws.redirectWithTokenOrCookie(w, r, loginResult.Token, nState.RedirectURL)

		ipAddress := auditevents.GetClientIP(r)
		err = ws.emitWebSSOExternalLoginEvent(loginResult, ipAddress)
		if err != nil {
			ws.logger.Error("failed to emit web sso external login event", "error", err)
		}

	})
}

func (ws *WebSSOService) WebOauth2ExternalCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = ws.suc.WithWebSSOClient(ctx)
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		state := r.FormValue("state")
		code := r.FormValue("code")
		nState, nStateVerified := ws.deviceFlow.DecodeState(state)
		respond := ws.deviceFlow.ErrorResponder(w, r, nState, nStateVerified)

		if idpErr := r.FormValue("error"); idpErr != "" {
			respond(fmt.Sprintf("error idp: %v", idpErr))
			return
		}

		oauth2Setting, err := ws.suc.WebOAuth2ExternalSetting(ctx)
		if err != nil {
			respond("error get settings")
			return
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

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, &config, oauth2Setting.EnablePKCE, ws.redis.NewCache(), "web_external_oauth2_pkce:"+state, code, state)
		if err != nil {
			respond(fmt.Sprintf("error exchange token: %v", err))
			return
		}
		// refresh_token is captured below for MCP forwarding; never logged.

		tokenSource := config.TokenSource(ctx, oauth2Token)
		client := oauth2.NewClient(ctx, tokenSource)

		resp, err := client.Get(oauth2Setting.UserInfoUrl)
		if err != nil {
			respond("error get user info")
			return
		}
		defer resp.Body.Close()
		userInfoResp, err := io.ReadAll(resp.Body)
		if err != nil {
			respond("error read user info")
			return
		}

		var userInfo userInfoRaw

		if err := json.Unmarshal(userInfoResp, &userInfo); err != nil {
			respond("error read user info")
			return
		}

		if ws.deviceFlow.Handle(w, r, nState, nStateVerified, userInfo.Email, oauth2IssuerFromAuthURL(oauth2Setting.AuthUrl)) {
			return
		}

		envWebApp, err := ws.resolveEnvironmentWebApp(ctx, nState.AppCode)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, nState.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// verify if user is allowed to login
		err = ws.verifyExternalUserPermission(ctx, nState.AppCode, envWebApp)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s&redirect_url=%s", ws.suc.DifyWebAppUrl, err, nState.RedirectURL)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		settings, err := ws.suc.GetAuthentication(ctx, false)
		if err != nil {
			w.Write([]byte("error get authentication"))
			return
		}
		accessTokenExpiry := time.Duration(settings.WebSettings.SessionTimeout) * 24 * time.Hour
		if accessTokenExpiry <= 0 {
			accessTokenExpiry = 24 * time.Hour
		}
		loginResult, err := ws.externalLogin(ctx, userInfo.Email, nState.AppCode, envWebApp, accessTokenExpiry)
		if err != nil {
			p := fmt.Sprintf("%s/webapp-signin?message=%s", ws.suc.DifyWebAppUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return

		}
		// Persist the IdP refresh token (encrypted) for MCP identity forwarding.
		// idp_ref="web": external webapp SSO uses the WebSettings IdP; no dify Account.
		persistWebAppSSORefreshToken(ctx, ws.logger, ws.webappSSORepo, ws.suc,
			loginResult.TenantID, loginResult.AppID, loginResult.EndUserID,
			"web", userInfo.Email, "", oauth2Token.RefreshToken)
		ws.redirectWithTokenOrCookie(w, r, loginResult.Token, nState.RedirectURL)
	})
}

// helpers
func (ws *WebSSOService) verifyUserPermission(ctx context.Context, appCode string, email string) error {
	// verify if user is allowed to login
	if allowed, err := ws.wuc.IsUserAllowedToAccessWebAppByEmail(ctx, appCode, email, true); err != nil {
		return err
	} else if !allowed {
		return fmt.Errorf("user %s is not allowed to access app %s", email, appCode)
	}
	return nil
}

// An app code belongs to exactly one webapp channel, and the environment
// namespace is the one that can answer "not mine": the ordinary lookups either
// fabricate a public setting for unknown codes or cannot tell a missing code
// from an unusable one. So the channel is decided here, once, and a nil result
// means the ordinary channel.
func (ws *WebSSOService) resolveEnvironmentWebApp(ctx context.Context, appCode string) (*appdeploybiz.EnvironmentWebAppSetting, error) {
	setting, err := ws.envWebApps.GetByAppCode(ctx, appCode)
	if errors.Is(err, appdeploybiz.ErrEnvironmentWebAppSettingNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return setting, nil
}

func (ws *WebSSOService) isExternalWebAppReadyForVisit(ctx context.Context, appCode string) (bool, error) {
	envWebApp, err := ws.resolveEnvironmentWebApp(ctx, appCode)
	if err != nil {
		return false, err
	}
	if envWebApp == nil {
		return ws.wuc.IsWebAppReadyForVisit(ctx, appCode)
	}
	if !envWebApp.Enabled {
		return false, fmt.Errorf("app with code %s is not ready for visit", appCode)
	}
	return true, nil
}

func (ws *WebSSOService) externalLogin(ctx context.Context, sessionID string, appCode string, envWebApp *appdeploybiz.EnvironmentWebAppSetting, accessTokenExpiry time.Duration) (*biz.WebSSOExternalLoginResult, error) {
	if envWebApp == nil {
		return ws.muc.WebSSOExternalLogin(ctx, sessionID, appCode, accessTokenExpiry)
	}
	return ws.muc.WebSSOExternalLoginForApp(ctx, sessionID, appCode, envWebApp.TenantID.String(), envWebApp.AppID.String(), accessTokenExpiry)
}

func (ws *WebSSOService) verifyExternalUserPermission(ctx context.Context, appCode string, envWebApp *appdeploybiz.EnvironmentWebAppSetting) error {
	if envWebApp != nil {
		if !envWebApp.Enabled || (envWebApp.Mode != access.ModeSSOVerified && envWebApp.Mode != access.ModePublic) {
			return fmt.Errorf("app %s does not allow external user", appCode)
		}
		return nil
	}
	// as long as the app is sso_verified, we allow the user to access the app
	webAppSettings, err := ws.wuc.GetWebAppSettingByAppCode(ctx, appCode)
	if err != nil {
		return err
	}
	mode := access.Mode(webAppSettings.AccessMode)
	if mode != access.ModeSSOVerified && mode != access.ModePublic {
		return fmt.Errorf("app %s does not allow external user", appCode)
	}
	return nil
}

func (ws *WebSSOService) emitWebSSOLoginEvent(loginResult *biz.WebSSOLoginResult, ipAddress string) error {
	// mask sensitive data
	loginResult.Token = ""
	loginResult.User.Password = ""
	loginResult.User.PasswordSalt = ""

	rawResult, err := json.Marshal(loginResult)
	if err != nil {
		return err
	}

	err = ws.auditEmitter.Emit(&auditevents.AuditEntryV1{
		Method:     "POST",
		Path:       "/web_sso_login",
		UserId:     loginResult.User.ID,
		Response:   rawResult,
		ClientIP:   ipAddress,
		Timestamp:  time.Now().Unix(),
		StatusCode: 200,
	})
	if err != nil {
		return err
	}

	return nil

}

func (ws *WebSSOService) emitWebSSOExternalLoginEvent(loginResult *biz.WebSSOExternalLoginResult, ipAddress string) error {
	// mask sensitive data
	loginResult.Token = ""

	rawResult, err := json.Marshal(loginResult)
	if err != nil {
		return err
	}

	// log account login
	err = ws.auditEmitter.Emit(&auditevents.AuditEntryV1{
		Method:     "POST",
		Path:       "/web_sso_external_login",
		UserName:   loginResult.Email,
		Response:   rawResult,
		ClientIP:   ipAddress,
		Timestamp:  time.Now().Unix(),
		StatusCode: 200,
	})
	if err != nil {
		return err
	}

	return nil
}
