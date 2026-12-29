package biz

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"

	"github.com/langgenius/dify-enterprise/pkg/auth"
	errors2 "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

// KeyPairLoader returns the deployment-wide RSA key pair used to encrypt and
// decrypt at-rest secrets. Typically backed by
// SysConfigUsecase.GetGlobalTenantKeyPair.
type KeyPairLoader func(ctx context.Context) (sysconf.KeyPair, error)

// SSOTokenManager mints fresh IdP-issued tokens for a given user, scoped to a
// downstream audience (e.g. an MCP service). It:
//
//   - Reads the encrypted refresh_token from the repo.
//   - Refreshes against the IdP (audience only keys the cache; see SSOTokenClient).
//   - Persists the rotated refresh_token if the IdP returned a new one.
//   - Caches the issued token in SSOTokenCache until just before expiry.
//   - Coalesces concurrent calls for the same user+audience via single-flight
//     to avoid rapid refresh_token reuse (which can trip "theft detection" at
//     the IdP).
//
// The kind of token returned depends on the SSO protocol — OIDC IdPs return
// an id_token (preferred for JWKS-verifying MCP servers), OAuth2 IdPs return
// only an access_token. Either is stored as IssuedSSOToken.Token; consumers
// don't need to care which.
type SSOTokenManager interface {
	IssueForUser(ctx context.Context, userID, audience string) (*auth.IssuedSSOToken, error)
	// IssueForWebappUser mints a forwarded token for a published-webapp end-user,
	// keyed by (tenant, app, end-user) and refreshed against the stored idp_ref.
	IssueForWebappUser(ctx context.Context, tenantID, appID, endUserID, audience string) (*auth.IssuedSSOToken, error)
}

// IdPResolver returns the SSO token client to use for the current call. It is
// invoked per refresh so workspace SSO settings configured at runtime (via the
// admin UI) take effect without restarting the enterprise binary. Returning
// ErrSSODisabled tells the manager the caller is on a deployment with no
// refresh-capable SSO configured (SAML, unset, or unreadable config) — the
// manager surfaces it as ErrSSODisabled without burning a refresh token.
type IdPResolver func(ctx context.Context) (auth.SSOTokenClient, error)

// WebappIdPResolver resolves the IdP token client for a webapp refresh, keyed by
// the stored idp_ref ("workspace" = internal webapp SSO uses the WorkspaceSettings
// IdP; "web" = external webapp SSO uses the WebSettings IdP).
type WebappIdPResolver func(ctx context.Context, idpRef string) (auth.SSOTokenClient, error)

// SSOTokenManagerConfig wires the manager's collaborators.
type SSOTokenManagerConfig struct {
	Repo SSOUserTokenRepo
	// IdP resolves the IdP token client for each refresh. Wrap a static client
	// in a closure for tests; production builds re-read sysconf so the token
	// endpoint + client credentials track live admin-UI changes.
	IdP IdPResolver
	// WebappRepo stores per-(tenant,app,end-user) refresh tokens for published webapps.
	WebappRepo WebAppSSOUserTokenRepo
	// WebappIdP resolves the IdP token client for a webapp refresh given its idp_ref.
	WebappIdP WebappIdPResolver
	Cache     auth.SSOTokenCache
	KeyPair   KeyPairLoader
	// SkewBeforeExpiry treats a cached token as expired this far before its
	// real exp to avoid issuing a token that's about to die mid-MCP-call.
	SkewBeforeExpiry time.Duration
	Logger           *slog.Logger
}

type ssoTokenManager struct {
	cfg SSOTokenManagerConfig
	sf  singleflight.Group
}

// NewSSOTokenManager constructs an SSOTokenManager.
func NewSSOTokenManager(cfg SSOTokenManagerConfig) SSOTokenManager {
	if cfg.Cache == nil {
		cfg.Cache = auth.NewInMemorySSOTokenCache()
	}
	if cfg.SkewBeforeExpiry <= 0 {
		cfg.SkewBeforeExpiry = 10 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &ssoTokenManager{cfg: cfg}
}

// Sentinel errors. Callers should use IsNoRefreshToken / IsRefreshFailed /
// IsSSODisabled to distinguish operator-action cases from user-action cases
// from infra problems. ErrSSODisabled needs a separate sentinel because the
// remedy (admin configures SSO) is different from "user re-authenticates".
var (
	ErrNoRefreshToken = errors.New("sso_no_refresh_token")
	ErrRefreshFailed  = errors.New("sso_refresh_failed")
	ErrSSODisabled    = errors.New("sso_disabled")
)

// IsNoRefreshToken: no stored refresh_token for the user (never SSO'd, row
// cleared, or IdP didn't grant offline_access). Remedy: user re-SSOs.
func IsNoRefreshToken(err error) bool {
	return err != nil && (errors.Is(err, ErrNoRefreshToken) ||
		errors.Is(err, errors2.ErrorSSOUserTokenNotFound))
}

// IsRefreshFailed: IdP rejected the refresh (invalid_grant, expired, revoked).
// Remedy: user re-SSOs.
func IsRefreshFailed(err error) bool {
	return err != nil && (errors.Is(err, ErrRefreshFailed) || auth.IsInvalidGrant(err))
}

// IsSSODisabled: SSO not configured at enterprise startup. Remedy: admin
// configures SSO + restarts. Re-authenticating doesn't help.
func IsSSODisabled(err error) bool {
	return err != nil && errors.Is(err, ErrSSODisabled)
}

func (m *ssoTokenManager) IssueForUser(ctx context.Context, userID, audience string) (*auth.IssuedSSOToken, error) {
	if cached := m.cfg.Cache.Get(ctx, userID, audience); cached != nil &&
		time.Until(cached.ExpiresAt) > m.cfg.SkewBeforeExpiry {
		return cached, nil
	}

	// '\x00' is a NUL-byte separator. Using '|' would collide if userID or
	// audience legitimately contained it; NUL cannot appear in a URL or UUID.
	key := userID + "\x00" + audience
	v, err, _ := m.sf.Do(key, func() (any, error) {
		// Detach from the caller's ctx for the IdP refresh and the post-refresh
		// persistence: if the first caller's HTTP client disconnects after the
		// IdP burns the old refresh_token but before UpdateRefreshToken
		// persists the rotated one, the next refresh would replay the dead
		// token and the IdP would revoke the chain as suspected theft.
		// Bounded to refreshTimeout so a hung IdP can't pin a goroutine.
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
		defer cancel()

		// Re-check the cache after acquiring single-flight to absorb the
		// stampede that built up behind us.
		if cached := m.cfg.Cache.Get(refreshCtx, userID, audience); cached != nil &&
			time.Until(cached.ExpiresAt) > m.cfg.SkewBeforeExpiry {
			return cached, nil
		}
		return m.refreshAndCache(refreshCtx, userID, audience)
	})
	if err != nil {
		return nil, err
	}
	return v.(*auth.IssuedSSOToken), nil
}

// refreshTimeout caps the detached refresh-and-persist phase. Long enough to
// tolerate slow IdPs (e.g. Okta cold start) but short enough that a hung IdP
// can't pin a goroutine forever.
const refreshTimeout = 30 * time.Second

func (m *ssoTokenManager) refreshAndCache(ctx context.Context, userID, audience string) (*auth.IssuedSSOToken, error) {
	row, err := m.cfg.Repo.GetByUser(ctx, userID)
	if err != nil {
		if errors.Is(err, errors2.ErrorSSOUserTokenNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrNoRefreshToken, err)
		}
		return nil, fmt.Errorf("sso repo read: %w", err)
	}

	keyPair, err := m.cfg.KeyPair(ctx)
	if err != nil {
		return nil, fmt.Errorf("sso key pair load: %w", err)
	}

	refreshTok, err := sysconf.DecryptWithKeyPair(row.EncryptedRefreshToken, keyPair)
	if err != nil {
		return nil, fmt.Errorf("sso refresh token decrypt: %w", err)
	}

	idp, err := m.cfg.IdP(ctx)
	if err != nil {
		// Surface ErrSSODisabled as-is — wrapping under ErrRefreshFailed would
		// tell the end-user to re-SSO, but the actual remedy is "admin
		// configures SSO." Other resolver errors (DB read failure, etc) fall
		// through as refresh failures.
		if errors.Is(err, ErrSSODisabled) {
			return nil, err
		}
		return nil, fmt.Errorf("sso idp resolve: %w", err)
	}

	resp, err := idp.Refresh(ctx, refreshTok, auth.RefreshOptions{
		Scopes: []string{"openid", "email"},
	})
	if err != nil {
		// %w: %w wraps both — preserves the IdP-side oidcErr chain so callers
		// can distinguish invalid_grant (auth.IsInvalidGrant) from other
		// failures while still matching ErrRefreshFailed at the boundary.
		return nil, fmt.Errorf("%w: %w", ErrRefreshFailed, err)
	}

	// Persist a rotated refresh_token if the IdP returned a new one. Without
	// this, the next refresh attempt would re-present the dead token and the
	// IdP might revoke the chain as a suspected theft.
	if resp.RefreshToken != "" && resp.RefreshToken != refreshTok {
		newCipher, encErr := sysconf.EncryptWithKeyPair(resp.RefreshToken, keyPair)
		if encErr != nil {
			m.cfg.Logger.Warn("sso token manager: failed to encrypt rotated refresh_token; subsequent refreshes will fail",
				"user_id", userID, "error", encErr)
		} else if updErr := m.cfg.Repo.UpdateRefreshToken(ctx, row.ID, newCipher); updErr != nil {
			m.cfg.Logger.Warn("sso token manager: failed to persist rotated refresh_token",
				"user_id", userID, "error", updErr)
		}
	}

	// Prefer the id_token when the IdP issued one — MCP servers verifying
	// against JWKS expect a signed JWT with identity claims. OAuth2 IdPs
	// typically return only access_token; forward that instead and let the
	// MCP server validate via introspection.
	issued := forwardedToken(resp)
	ttl := time.Until(issued.ExpiresAt) - m.cfg.SkewBeforeExpiry
	if ttl > 0 {
		m.cfg.Cache.Set(ctx, userID, audience, issued, ttl)
	}
	return issued, nil
}

// IssueForWebappUser mints a forwarded token for a published-webapp end-user,
// keyed by (tenant, app, end-user). Mirrors IssueForUser but reads the webapp
// token store and refreshes against the stored idp_ref.
func (m *ssoTokenManager) IssueForWebappUser(ctx context.Context, tenantID, appID, endUserID, audience string) (*auth.IssuedSSOToken, error) {
	cacheKey := "webapp:" + tenantID + ":" + appID + ":" + endUserID
	if cached := m.cfg.Cache.Get(ctx, cacheKey, audience); cached != nil &&
		time.Until(cached.ExpiresAt) > m.cfg.SkewBeforeExpiry {
		return cached, nil
	}
	key := cacheKey + "\x00" + audience
	v, err, _ := m.sf.Do(key, func() (any, error) {
		refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
		defer cancel()
		if cached := m.cfg.Cache.Get(refreshCtx, cacheKey, audience); cached != nil &&
			time.Until(cached.ExpiresAt) > m.cfg.SkewBeforeExpiry {
			return cached, nil
		}
		return m.refreshAndCacheWebapp(refreshCtx, cacheKey, tenantID, appID, endUserID, audience)
	})
	if err != nil {
		return nil, err
	}
	return v.(*auth.IssuedSSOToken), nil
}

func (m *ssoTokenManager) refreshAndCacheWebapp(ctx context.Context, cacheKey, tenantID, appID, endUserID, audience string) (*auth.IssuedSSOToken, error) {
	if m.cfg.WebappRepo == nil || m.cfg.WebappIdP == nil {
		return nil, fmt.Errorf("%w: webapp forwarding not configured", ErrSSODisabled)
	}
	row, err := m.cfg.WebappRepo.GetByEndUser(ctx, tenantID, appID, endUserID)
	if err != nil {
		if errors.Is(err, errors2.ErrorWebAppSSOUserTokenNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrNoRefreshToken, err)
		}
		return nil, fmt.Errorf("webapp sso repo read: %w", err)
	}

	keyPair, err := m.cfg.KeyPair(ctx)
	if err != nil {
		return nil, fmt.Errorf("sso key pair load: %w", err)
	}

	refreshTok, err := sysconf.DecryptWithKeyPair(row.EncryptedRefreshToken, keyPair)
	if err != nil {
		return nil, fmt.Errorf("webapp sso refresh token decrypt: %w", err)
	}

	idp, err := m.cfg.WebappIdP(ctx, row.IdPRef)
	if err != nil {
		if errors.Is(err, ErrSSODisabled) {
			return nil, err
		}
		return nil, fmt.Errorf("webapp sso idp resolve: %w", err)
	}

	resp, err := idp.Refresh(ctx, refreshTok, auth.RefreshOptions{
		Scopes: []string{"openid", "email"},
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRefreshFailed, err)
	}

	if resp.RefreshToken != "" && resp.RefreshToken != refreshTok {
		if newCipher, encErr := sysconf.EncryptWithKeyPair(resp.RefreshToken, keyPair); encErr != nil {
			m.cfg.Logger.Warn("webapp sso token manager: failed to encrypt rotated refresh_token",
				"end_user_id", endUserID, "error", encErr)
		} else if updErr := m.cfg.WebappRepo.UpdateRefreshToken(ctx, row.ID, newCipher); updErr != nil {
			m.cfg.Logger.Warn("webapp sso token manager: failed to persist rotated refresh_token",
				"end_user_id", endUserID, "error", updErr)
		}
	}

	issued := forwardedToken(resp)
	ttl := time.Until(issued.ExpiresAt) - m.cfg.SkewBeforeExpiry
	if ttl > 0 {
		m.cfg.Cache.Set(ctx, cacheKey, audience, issued, ttl)
	}
	return issued, nil
}

func forwardedToken(resp *auth.RefreshResponse) *auth.IssuedSSOToken {
	issued := &auth.IssuedSSOToken{
		Token:     resp.IDToken,
		ExpiresAt: resp.ExpiresAt,
		TokenType: resp.TokenType,
	}
	if issued.Token == "" {
		issued.Token = resp.AccessToken
	} else if exp := unverifiedClaims(resp.IDToken).ExpiresAt; exp != nil && exp.Before(issued.ExpiresAt) {
		issued.ExpiresAt = exp.Time
	}
	if issued.TokenType == "" {
		issued.TokenType = "Bearer"
	}
	return issued
}

// NewSSOTokenManagerProvider is the wire provider used by cmd/enterprise.
// It constructs a fully-wired SSOTokenManager whose IdP token client is
// resolved per call against the live workspace SSO settings, so admin-UI
// changes (switching protocol, rotating client credentials, swapping the
// IdP token endpoint) take effect without restarting the binary.
func NewSSOTokenManagerProvider(
	repo SSOUserTokenRepo,
	webappRepo WebAppSSOUserTokenRepo,
	rdb redis.UniversalClient,
	sysUC *SysConfigUsecase,
	logger *slog.Logger,
) SSOTokenManager {
	cache := auth.NewRedisSSOTokenCache(rdb, "", logger)
	return NewSSOTokenManager(SSOTokenManagerConfig{
		Repo:             repo,
		WebappRepo:       webappRepo,
		IdP:              newDynamicIdPResolver(sysUC, logger),
		WebappIdP:        newWebappIdPResolver(sysUC, logger),
		Cache:            cache,
		KeyPair:          sysUC.GetGlobalTenantKeyPair,
		SkewBeforeExpiry: 10 * time.Second,
		Logger:           logger,
	})
}

// newDynamicIdPResolver returns an IdPResolver that re-reads the workspace SSO
// settings on every call. ErrSSODisabled is surfaced when the deployment has
// no refresh-capable SSO configured — SAML, unset protocol, or unreadable
// config — so the manager can route the failure to "admin action required"
// instead of telling the end-user to re-SSO.
func newDynamicIdPResolver(sysUC *SysConfigUsecase, logger *slog.Logger) IdPResolver {
	return func(ctx context.Context) (auth.SSOTokenClient, error) {
		ctx = sysUC.WithConsoleSSOClient(ctx)
		settings, err := sysUC.GetAuthentication(ctx, false)
		if err != nil || settings == nil || settings.WorkspaceSettings == nil {
			logger.Warn("sso token manager: workspace SSO settings unreadable",
				"error", err)
			return nil, fmt.Errorf("%w: workspace SSO settings unreadable", ErrSSODisabled)
		}

		protocol := settings.WorkspaceSettings.SSOIdPProvider.Protocol
		switch protocol {
		case "oidc":
			cfg, _, _, oerr := sysUC.OIDCConfig(ctx)
			if oerr != nil {
				logger.Warn("sso token manager: OIDC configured but unreadable",
					"error", oerr)
				return nil, fmt.Errorf("%w: OIDC unreadable", ErrSSODisabled)
			}
			return auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
				TokenEndpoint: cfg.Endpoint.TokenURL,
				ClientID:      cfg.ClientID,
				ClientSecret:  cfg.ClientSecret,
				HTTPClient:    sysUC.consoleSSOClient,
			}), nil
		case "oauth2":
			cfg, _, oerr := sysUC.OAuth2Config(ctx)
			if oerr != nil {
				logger.Warn("sso token manager: OAuth2 configured but unreadable",
					"error", oerr)
				return nil, fmt.Errorf("%w: OAuth2 unreadable", ErrSSODisabled)
			}
			return auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
				TokenEndpoint: cfg.Endpoint.TokenURL,
				ClientID:      cfg.ClientID,
				ClientSecret:  cfg.ClientSecret,
				HTTPClient:    sysUC.consoleSSOClient,
			}), nil
		default:
			// "saml" or unset: refresh-based identity forwarding cannot work.
			// SAML has no token endpoint or refresh tokens; unset means no SSO
			// protocol selected.
			return nil, fmt.Errorf("%w: protocol %q not refresh-capable", ErrSSODisabled, protocol)
		}
	}
}

// newWebappIdPResolver resolves the IdP token client for a webapp refresh by the
// stored idp_ref: "web" uses the external WebSettings IdP (per-app/external SSO),
// anything else ("workspace") uses the workspace IdP shared with console SSO.
func newWebappIdPResolver(sysUC *SysConfigUsecase, logger *slog.Logger) WebappIdPResolver {
	return func(ctx context.Context, idpRef string) (auth.SSOTokenClient, error) {
		ctx = sysUC.WithWebSSOClient(ctx)
		settings, err := sysUC.GetAuthentication(ctx, false)
		if err != nil || settings == nil {
			return nil, fmt.Errorf("%w: SSO settings unreadable", ErrSSODisabled)
		}
		if idpRef == "web" {
			if settings.WebSettings == nil {
				return nil, fmt.Errorf("%w: web SSO settings unreadable", ErrSSODisabled)
			}
			switch settings.WebSettings.SSOIdPProvider.Protocol {
			case "oidc":
				cfg, _, _, oerr := sysUC.WebOIDCExternalConfig(ctx)
				if oerr != nil {
					return nil, fmt.Errorf("%w: web OIDC unreadable", ErrSSODisabled)
				}
				return auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
					TokenEndpoint: cfg.Endpoint.TokenURL, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
					HTTPClient: sysUC.webSSOClient,
				}), nil
			case "oauth2":
				cfg, _, oerr := sysUC.WebOAuth2ExternalConfig(ctx)
				if oerr != nil {
					return nil, fmt.Errorf("%w: web OAuth2 unreadable", ErrSSODisabled)
				}
				return auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
					TokenEndpoint: cfg.Endpoint.TokenURL, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
					HTTPClient: sysUC.webSSOClient,
				}), nil
			default:
				return nil, fmt.Errorf("%w: web protocol %q not refresh-capable", ErrSSODisabled, settings.WebSettings.SSOIdPProvider.Protocol)
			}
		}
		// "workspace": internal webapp SSO uses the workspace IdP.
		if settings.WorkspaceSettings == nil {
			return nil, fmt.Errorf("%w: workspace SSO settings unreadable", ErrSSODisabled)
		}
		switch settings.WorkspaceSettings.SSOIdPProvider.Protocol {
		case "oidc":
			cfg, _, _, oerr := sysUC.OIDCConfig(ctx)
			if oerr != nil {
				return nil, fmt.Errorf("%w: OIDC unreadable", ErrSSODisabled)
			}
			return auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
				TokenEndpoint: cfg.Endpoint.TokenURL, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
				HTTPClient: sysUC.webSSOClient,
			}), nil
		case "oauth2":
			cfg, _, oerr := sysUC.OAuth2Config(ctx)
			if oerr != nil {
				return nil, fmt.Errorf("%w: OAuth2 unreadable", ErrSSODisabled)
			}
			return auth.NewSSOTokenClient(auth.SSOTokenClientConfig{
				TokenEndpoint: cfg.Endpoint.TokenURL, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
				HTTPClient: sysUC.webSSOClient,
			}), nil
		default:
			return nil, fmt.Errorf("%w: protocol %q not refresh-capable", ErrSSODisabled, settings.WorkspaceSettings.SSOIdPProvider.Protocol)
		}
	}
}
