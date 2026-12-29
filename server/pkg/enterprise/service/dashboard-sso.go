package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	auditevents "github.com/langgenius/dify-enterprise/pkg/audit/events"
	"github.com/langgenius/dify-enterprise/pkg/auth"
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

type DashboardSSOLoginService struct {
	v1.UnimplementedDashboardSSOLoginServer
	suc          *biz.SysConfigUsecase
	uc           *biz.UserUsecase
	muc          *biz.MFAUsecase
	ssoRepo      biz.SSOUserTokenRepo
	auditEmitter *auditevents.AuditEmitter
	logger       *slog.Logger
	cu           *CookieUsecase
	redis        *redisutil.DifyRedis
	sessionStore auth.SessionStore
}

func NewDashboardSSOLoginService(redis *redisutil.DifyRedis, suc *biz.SysConfigUsecase, uc *biz.UserUsecase, muc *biz.MFAUsecase, ssoRepo biz.SSOUserTokenRepo, auditEmitter *auditevents.AuditEmitter, logger *slog.Logger, cu *CookieUsecase, sessionStore auth.SessionStore) *DashboardSSOLoginService {
	return &DashboardSSOLoginService{
		redis:        redis,
		suc:          suc,
		uc:           uc,
		muc:          muc,
		ssoRepo:      ssoRepo,
		auditEmitter: auditEmitter,
		logger:       logger,
		cu:           cu,
		sessionStore: sessionStore,
	}
}

func (c *DashboardSSOLoginService) SAMLLogin(ctx context.Context, _ *emptypb.Empty) (*v1.DashboardSSOSAMLLoginReply, error) {
	provider, err := c.suc.DashboardSAMLProvider(ctx)
	if err != nil {
		return nil, err
	}

	url, err := provider.BuildAuthURL("")
	if err != nil {
		return nil, err
	}
	return &v1.DashboardSSOSAMLLoginReply{
		Url: url,
	}, nil
}

func (c *DashboardSSOLoginService) SAMLAcs() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = context.WithValue(ctx, contextkeys.CallbackRequestKey, r)
		var samlResp string
		if r.Method == http.MethodPost {
			samlResp = r.FormValue("SAMLResponse")
		}

		provider, err := c.suc.DashboardSAMLProvider(ctx)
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

		systemUserSetting, err := c.suc.GetSystemUserSetting(ctx)
		if err != nil {
			w.Write([]byte("error get system user setting"))
			return
		}

		userResult, err := c.uc.SSOLoginWithEmail(ctx, assertionInfo.NameID, systemUserSetting.IsAllowRegister)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		authSettings, err := c.suc.GetAuthentication(ctx, false)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		sessionTTL := authSettings.DashboardSettings.GetSessionTimeout()
		sessionID, err := c.sessionStore.CreateSession(ctx, userResult.User.ID, auth.LoginMethodSSOSAML, sessionTTL)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		token, err := c.muc.GetLoginTokenByMFAStatus(ctx, userResult.User.ID, sessionID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		mfaRequired, err := c.muc.IsMFAEnabled(ctx, userResult.User.ID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		mfaSetup, err := c.muc.IsIndividualMFASetup(ctx, userResult.User.ID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		c.cu.SetCookie(r, w, token, "", Dashboard)
		c.cu.SetCsrfToken(ctx, r, w, Dashboard, userResult.User.ID)
		p := fmt.Sprintf("%s?mfa_required=%t&mfa_setup=%t",
			c.suc.EnterpriseUrl,
			mfaRequired,
			mfaSetup,
		)
		http.Redirect(w, r, p, http.StatusMovedPermanently)

		ipAddress := auditevents.GetClientIP(r)
		err = c.emitDashboardSSOLoginEvent(userResult, ipAddress)
		if err != nil {
			c.logger.Error("failed to emit dashboard sso login event", "error", err)
		}

	})
}

func (c *DashboardSSOLoginService) OIDCLogin(ctx context.Context, _ *emptypb.Empty) (*v1.DashboardSSOOIDCLoginReply, error) {
	ctx = c.suc.WithDashboardSSOClient(ctx)
	oconfig, _, enablePKCE, err := c.suc.DashboardOIDCConfig(ctx)
	if err != nil {
		return nil, err
	}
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
		err = cache.Set(ctx, "dashboard_oidc_pkce:"+state, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = oconfig.AuthCodeURL(state,
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)
	} else {
		url = oconfig.AuthCodeURL(state)
	}
	return &v1.DashboardSSOOIDCLoginReply{
		Url:   url,
		State: state,
	}, nil

}

func (c *DashboardSSOLoginService) OIDCCallback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = c.suc.WithDashboardSSOClient(ctx)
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
		oconfig, provider, enablePKCE, err := c.suc.DashboardOIDCConfig(ctx)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error config error: %v", err))
			return
		}

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, oconfig, enablePKCE, c.redis.NewCache(), "dashboard_oidc_pkce:"+state, code, state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error exchange token: %v", err))
			return
		}
		email, err := oidcemail.Resolve(ctx, provider, oconfig.ClientID, oauth2Token)
		if err != nil {
			w.Write([]byte("error get user info"))
			return
		}

		systemUserSetting, err := c.suc.GetSystemUserSetting(ctx)
		if err != nil {
			w.Write([]byte("error get system user setting"))
			return
		}

		userResult, err := c.uc.SSOLoginWithEmail(ctx, email, systemUserSetting.IsAllowRegister)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		authSettings, err := c.suc.GetAuthentication(ctx, false)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// Persist the IdP-issued refresh token (encrypted) for downstream identity
		// forwarding (MCP). Failures are logged but never abort the login.
		persistSSORefreshToken(
			ctx, c.logger, c.ssoRepo, c.suc,
			userResult.User.ID, oauth2Token.RefreshToken,
		)

		sessionTTL := authSettings.DashboardSettings.GetSessionTimeout()
		sessionID, err := c.sessionStore.CreateSession(ctx, userResult.User.ID, auth.LoginMethodSSOOIDC, sessionTTL)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		token, err := c.muc.GetLoginTokenByMFAStatus(ctx, userResult.User.ID, sessionID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}
		mfaRequired, err := c.muc.IsMFAEnabled(ctx, userResult.User.ID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		mfaSetup, err := c.muc.IsIndividualMFASetup(ctx, userResult.User.ID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		c.cu.SetCookie(r, w, token, "", Dashboard)
		c.cu.SetCsrfToken(ctx, r, w, Dashboard, userResult.User.ID)
		p := fmt.Sprintf("%s?mfa_required=%t&mfa_setup=%t",
			c.suc.EnterpriseUrl,
			mfaRequired,
			mfaSetup,
		)
		http.Redirect(w, r, p, http.StatusMovedPermanently)

		ipAddress := auditevents.GetClientIP(r)
		err = c.emitDashboardSSOLoginEvent(userResult, ipAddress)
		if err != nil {
			c.logger.Error("failed to emit dashboard sso login event", "error", err)
		}

	})
}

func (c *DashboardSSOLoginService) OAuth2Login(ctx context.Context, _ *emptypb.Empty) (*v1.DashboardSSOOauth2LoginReply, error) {
	oauth2Setting, err := c.suc.DashboardOAuth2Setting(ctx)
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
		err = cache.Set(ctx, "dashboard_oauth2_pkce:"+state, verifier, 10*time.Minute)
		if err != nil {
			return nil, err
		}

		url = config.AuthCodeURL(state,
			oauth2.SetAuthURLParam("code_challenge", codeChallenge),
			oauth2.SetAuthURLParam("code_challenge_method", "S256"),
		)
	} else {
		url = config.AuthCodeURL(state)
	}
	return &v1.DashboardSSOOauth2LoginReply{
		Url:   url,
		State: state,
	}, nil

}

func (c *DashboardSSOLoginService) OAuth2Callback() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = c.suc.WithDashboardSSOClient(ctx)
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

		oauth2Setting, err := c.suc.DashboardOAuth2Setting(ctx)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error get settings: %v", err))
			return
		}

		config, enablePKCE, err := c.suc.DashboardOAuth2Config(ctx)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error oauth2 config: %v", err))
			return
		}

		oauth2Token, err := pkce.ExchangeOauth2OrOidcToken(ctx, config, enablePKCE, c.redis.NewCache(), "dashboard_oauth2_pkce:"+state, code, state)
		if err != nil {
			w.Write(fmt.Appendf(nil, "error exchange token: %v", err))
			return
		}
		// Never log the raw refresh_token — only its presence. The token is a
		// long-lived bearer secret that lets anyone holding it impersonate
		// the user against the IdP until revocation.
		c.logger.Info("OAuth2 token exchanged", "refresh_token_present", oauth2Token.RefreshToken != "")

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

		systemUserSetting, err := c.suc.GetSystemUserSetting(ctx)
		if err != nil {
			w.Write([]byte("error get system user setting"))
			return
		}

		userResult, err := c.uc.SSOLoginWithEmail(ctx, userInfo.Email, systemUserSetting.IsAllowRegister)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		authSettings, err := c.suc.GetAuthentication(ctx, false)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		// Persist the IdP-issued OAuth2 refresh token (encrypted) for
		// downstream identity forwarding (MCP). See console-sso OAuth2Callback.
		persistSSORefreshToken(
			ctx, c.logger, c.ssoRepo, c.suc,
			userResult.User.ID, oauth2Token.RefreshToken,
		)

		sessionTTL := authSettings.DashboardSettings.GetSessionTimeout()
		sessionID, err := c.sessionStore.CreateSession(ctx, userResult.User.ID, auth.LoginMethodSSOOAuth2, sessionTTL)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		token, err := c.muc.GetLoginTokenByMFAStatus(ctx, userResult.User.ID, sessionID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		mfaRequired, err := c.muc.IsMFAEnabled(ctx, userResult.User.ID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		mfaSetup, err := c.muc.IsIndividualMFASetup(ctx, userResult.User.ID)
		if err != nil {
			p := fmt.Sprintf("%s?message=%s", c.suc.EnterpriseUrl, err)
			http.Redirect(w, r, p, http.StatusMovedPermanently)
			return
		}

		c.cu.SetCookie(r, w, token, "", Dashboard)
		c.cu.SetCsrfToken(ctx, r, w, Dashboard, userResult.User.ID)
		p := fmt.Sprintf("%s?mfa_required=%t&mfa_setup=%t",
			c.suc.EnterpriseUrl,
			mfaRequired,
			mfaSetup,
		)

		http.Redirect(w, r, p, http.StatusMovedPermanently)

		ipAddress := auditevents.GetClientIP(r)
		err = c.emitDashboardSSOLoginEvent(userResult, ipAddress)
		if err != nil {
			c.logger.Error("failed to emit dashboard sso login event", "error", err)
		}

	})
}

func (c *DashboardSSOLoginService) emitDashboardSSOLoginEvent(result *biz.SSOLoginWithEmailResult, ipAddress string) error {
	// mask sensitive data
	userCopy := *result.User
	userCopy.Password = ""
	userCopy.Salt = ""

	loginData := map[string]any{
		"user": userCopy,
	}

	rawResult, err := json.Marshal(loginData)
	if err != nil {
		return err
	}

	if result.IsUserNew {
		// emit new user event
		err := c.auditEmitter.Emit(&auditevents.AuditEntryV1{
			Method:     "POST",
			Path:       "/dashboard_sso_new_user",
			Response:   rawResult,
			UserId:     result.User.ID,
			ClientIP:   ipAddress,
			Timestamp:  time.Now().Unix(),
			StatusCode: 200,
		})
		if err != nil {
			return err
		}
	}

	// emit login event
	err = c.auditEmitter.Emit(&auditevents.AuditEntryV1{
		Method:     "POST",
		Path:       "/dashboard_sso_login",
		Response:   rawResult,
		UserId:     result.User.ID,
		ClientIP:   ipAddress,
		Timestamp:  time.Now().Unix(),
		StatusCode: 200,
	})
	if err != nil {
		return err
	}
	return nil
}
