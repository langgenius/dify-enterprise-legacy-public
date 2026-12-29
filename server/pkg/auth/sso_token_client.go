package auth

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
)

// SSOTokenClient performs the IdP token-endpoint dance for downstream identity
// forwarding via the OAuth2 refresh_token grant.
//
// It deliberately sends no RFC 8707 resource indicator: the MCP server URL is
// not a resource registered at the IdP, so strict IdPs (e.g. Entra ID v2.0)
// reject the refresh, and the forwarded id_token's aud is the client_id
// regardless (OIDC Core §2).
type SSOTokenClient interface {
	Refresh(ctx context.Context, refreshToken string, opts RefreshOptions) (*RefreshResponse, error)
}

// SSOTokenClientConfig wires the IdP endpoint + client credentials.
type SSOTokenClientConfig struct {
	TokenEndpoint string
	ClientID      string
	ClientSecret  string
	HTTPClient    *http.Client
}

// RefreshOptions controls per-call refresh parameters.
type RefreshOptions struct {
	// Scopes the refresh request asks for (typically {"openid", "email"}).
	Scopes []string
}

// RefreshResponse holds the parsed token response.
type RefreshResponse struct {
	IDToken          string
	AccessToken      string
	RefreshToken     string
	TokenType        string
	ExpiresAt time.Time
	Raw              map[string]any
}

// oidcErr is the standard OAuth2 error response.
type oidcErr struct {
	Code        string `json:"error"`
	Description string `json:"error_description"`
}

func (e *oidcErr) Error() string {
	if e.Description == "" {
		return e.Code
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Description)
}

// IsInvalidGrant returns true when the IdP rejected the refresh as
// invalid_grant (token revoked, expired, or never issued).
func IsInvalidGrant(err error) bool {
	if err == nil {
		return false
	}
	var oe *oidcErr
	if errors.As(err, &oe) {
		return oe.Code == "invalid_grant"
	}
	return false
}

type oidcClient struct {
	cfg  SSOTokenClientConfig
	http *http.Client
}

// NewSSOTokenClient constructs an SSOTokenClient. If cfg.HTTPClient is nil a default
// client with a 10-second timeout is used.
func NewSSOTokenClient(cfg SSOTokenClientConfig) SSOTokenClient {
	h := cfg.HTTPClient
	if h == nil {
		h = &http.Client{Timeout: 10 * time.Second}
	}
	return &oidcClient{cfg: cfg, http: h}
}

func (c *oidcClient) Refresh(ctx context.Context, refreshToken string, opts RefreshOptions) (*RefreshResponse, error) {
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	form.Set("client_id", c.cfg.ClientID)
	if c.cfg.ClientSecret != "" {
		form.Set("client_secret", c.cfg.ClientSecret)
	}
	if len(opts.Scopes) > 0 {
		form.Set("scope", strings.Join(opts.Scopes, " "))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc refresh transport: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		var oe oidcErr
		if jerr := json.Unmarshal(body, &oe); jerr == nil && oe.Code != "" {
			return nil, &oe
		}
		return nil, fmt.Errorf("oidc refresh status %d: %s", resp.StatusCode, string(body))
	}

	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("oidc refresh decode: %w", err)
	}

	rr := &RefreshResponse{Raw: raw}
	if v, ok := raw["id_token"].(string); ok {
		rr.IDToken = v
	}
	if v, ok := raw["access_token"].(string); ok {
		rr.AccessToken = v
	}
	if v, ok := raw["refresh_token"].(string); ok {
		rr.RefreshToken = v
	}
	if v, ok := raw["token_type"].(string); ok {
		rr.TokenType = v
	}
	if exp, ok := raw["expires_in"].(float64); ok && exp > 0 {
		rr.ExpiresAt = time.Now().Add(time.Duration(exp) * time.Second)
	} else {
		// Some OAuth2 IdPs omit expires_in (or report 0). Without a default,
		// the manager would compute a negative cache TTL (skipping the cache
		// entirely) AND return ExpiresAt = year 0001 to the OSS api/, which
		// would treat it as already expired and re-call us in a hot loop.
		// Five minutes is conservative for a refresh-issued token.
		rr.ExpiresAt = time.Now().Add(defaultIssuedTokenLifetime)
	}
	return rr, nil
}

// defaultIssuedTokenLifetime is used when the IdP response omits expires_in.
const defaultIssuedTokenLifetime = 5 * time.Minute
