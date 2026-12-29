package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
)

type TargetSite int

const (
	Console TargetSite = iota
	WebApp
	Dashboard
)

type CookieUsecase struct {
	sysConfigUsecase *biz.SysConfigUsecase
	logger           *slog.Logger
	accessTokenTTL   time.Duration
	secretKey        string
	config           *conf.Server
}

func NewCookieUsecase(sysConfigUsecase *biz.SysConfigUsecase, config *conf.Server, logger *slog.Logger) *CookieUsecase {
	return &CookieUsecase{
		sysConfigUsecase: sysConfigUsecase,
		logger:           logger,
		accessTokenTTL:   time.Duration(config.Enterprise.TokenPeriod) * time.Minute,
		secretKey:        config.Enterprise.JwtToken,
		config:           config,
	}
}

func (c *CookieUsecase) realCookieName(name string) string {
	if c.IsSecure() {
		return fmt.Sprintf("__Host-%s", name)
	}
	return name
}

// server is behind a reverse proxy, so we need to check the enterprise url
func (c *CookieUsecase) IsSecure() bool {
	return strings.HasPrefix(c.config.Enterprise.EnterpriseUrl, "https://")
}

func (c *CookieUsecase) getSessionTimeout(ctx context.Context, targetSite TargetSite) (time.Duration, error) {
	authSettings, err := c.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return 0, err
	}
	switch targetSite {
	case Console:
		return authSettings.WorkspaceSettings.GetSessionTimeout(), nil
	case WebApp:
		return authSettings.WebSettings.GetSessionTimeout(), nil
	case Dashboard:
		return authSettings.DashboardSettings.GetSessionTimeout(), nil
	default:
		return 0, fmt.Errorf("invalid target site")
	}
}

func (c *CookieUsecase) getSameSite(targetSite TargetSite) http.SameSite {
	switch targetSite {
	case WebApp:
		if c.IsSecure() {
			return http.SameSiteNoneMode
		}
		return http.SameSiteLaxMode
	default:
		return http.SameSiteLaxMode
	}
}

func (c *CookieUsecase) getAccessTokenExpiry(ctx context.Context, targetSite TargetSite) (time.Duration, error) {
	authSettings, err := c.sysConfigUsecase.GetAuthentication(ctx, false)
	if err != nil {
		return 0, err
	}
	switch targetSite {
	case Console:
		// console has refresh mechanism, so we simply fix this
		return c.accessTokenTTL, nil
	// for webapp and dashboard, session ttl is access token ttl without token refresh
	case WebApp:
		return authSettings.WebSettings.GetSessionTimeout(), nil
	case Dashboard:
		return authSettings.DashboardSettings.GetSessionTimeout(), nil
	default:
		return 0, fmt.Errorf("invalid target site")
	}
}

func (c *CookieUsecase) SetCookie(r *http.Request, w http.ResponseWriter, accessToken string, refreshToken string, targetSite TargetSite) {
	sessionTimeout, err := c.getSessionTimeout(r.Context(), targetSite)
	if err != nil {
		c.logger.Error("get session timeout error, will use default value 24 hours", "error", err)
		sessionTimeout = time.Hour * 24
	}
	accessTokenExpiry, err := c.getAccessTokenExpiry(r.Context(), targetSite)
	if err != nil {
		c.logger.Error("get access token expiry error, will use default value 1 hour", "error", err)
		accessTokenExpiry = time.Hour
	}

	var baseAccessTokenCookieName string
	switch targetSite {
	case WebApp:
		baseAccessTokenCookieName = auth.CookieWebAccessToken
	default:
		baseAccessTokenCookieName = auth.CookieAccessToken
	}

	http.SetCookie(w, &http.Cookie{
		Name:     c.realCookieName(baseAccessTokenCookieName),
		Value:    accessToken,
		HttpOnly: true,
		Secure:   c.IsSecure(),
		SameSite: c.getSameSite(targetSite),
		Path:     "/",
		// access token TTL is fixed to 1 Hour
		MaxAge: int(accessTokenExpiry.Seconds()),
	})
	if refreshToken != "" {
		// refresh token is equivalent to session ttl
		http.SetCookie(w, &http.Cookie{
			Name:     c.realCookieName(auth.CookieRefreshToken),
			Value:    refreshToken,
			HttpOnly: true,
			Secure:   c.IsSecure(),
			SameSite: c.getSameSite(targetSite),
			Path:     "/",
			MaxAge:   int(sessionTimeout.Seconds()),
		})
	}
}

func (c *CookieUsecase) DeleteTokens(r *http.Request, w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     c.realCookieName(auth.CookieAccessToken),
		Value:    "",
		HttpOnly: true,
		Secure:   c.IsSecure(),
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(-time.Hour * 24),
		Path:     "/",
	})
	http.SetCookie(w, &http.Cookie{
		Name:     c.realCookieName(auth.CookieRefreshToken),
		Value:    "",
		HttpOnly: true,
		Secure:   c.IsSecure(),
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Now().Add(-time.Hour * 24),
		Path:     "/",
	})
	http.SetCookie(w, &http.Cookie{
		Name:     c.realCookieName(auth.CookieCsrfToken),
		Value:    "",
		HttpOnly: false,
		Secure:   c.IsSecure(),
		SameSite: http.SameSiteLaxMode,
		Path:     "/",
	})
}

func (c *CookieUsecase) SetCsrfToken(ctx context.Context, r *http.Request, w http.ResponseWriter, targetSite TargetSite, userID string) {
	ttl, err := c.getAccessTokenExpiry(r.Context(), targetSite)
	if err != nil {
		c.logger.Error("get access token expiry error, will use default value 1 hour", "error", err)
		ttl = time.Hour
	}
	csrfToken, err := auth.GenerateCsrfToken(c.secretKey, ttl, userID)
	if err == nil {
		http.SetCookie(w, &http.Cookie{
			Name:     c.realCookieName(auth.CookieCsrfToken),
			Value:    csrfToken,
			HttpOnly: false,
			Secure:   c.IsSecure(),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(ttl.Seconds()),
			Path:     "/",
		})
	} else {
		c.logger.Error("generate csrf token error", "error", err)
	}
}
