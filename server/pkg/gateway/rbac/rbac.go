package rbac

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/caddyserver/caddy/v2"
	"github.com/caddyserver/caddy/v2/caddyconfig/caddyfile"
	"github.com/caddyserver/caddy/v2/caddyconfig/httpcaddyfile"
	"github.com/caddyserver/caddy/v2/modules/caddyhttp"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/utils"
	"github.com/langgenius/dify-enterprise/pkg/gateway/logging"
)

const (
	defaultHTTPTimeout = 10 * time.Second

	envRBACInnerCheckURL = "RBAC_INNER_CHECK_URL"
	envRBACInnerAPIKey   = "RBAC_INNER_API_SECRET"

	headerInnerAPIKey = "Enterprise-Api-Secret-Key"
)

func init() {
	caddy.RegisterModule(Middleware{})
	httpcaddyfile.RegisterHandlerDirective("dify_rbac", parseCaddyfile)
}

type innerCheckRequest struct {
	AccountID    string `json:"account_id"`
	TenantID     string `json:"tenant_id,omitempty"`
	Scene        string `json:"scene"`
	ResourceType string `json:"resource_type,omitempty"`
	ResourceID   string `json:"resource_id,omitempty"`
}

type innerCheckResponse struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

type identity struct {
	AccountID string
	TenantID  string
}

type checker interface {
	Check(context.Context, innerCheckRequest) (*innerCheckResponse, int, error)
}

type Middleware struct {
	Action       string         `json:"action,omitempty"`
	ResourceType string         `json:"resource_type,omitempty"`
	ResourceID   string         `json:"resource_id,omitempty"`
	Timeout      caddy.Duration `json:"timeout,omitempty"`

	checker checker
}

func (Middleware) CaddyModule() caddy.ModuleInfo {
	return caddy.ModuleInfo{
		ID:  "http.handlers.dify_rbac",
		New: func() caddy.Module { return new(Middleware) },
	}
}

func (m *Middleware) Provision(caddy.Context) error {
	if strings.TrimSpace(m.Action) == "" {
		return fmt.Errorf("rbac action is required")
	}
	if m.Timeout == 0 {
		m.Timeout = caddy.Duration(defaultHTTPTimeout)
	}
	if m.checker != nil {
		return nil
	}

	checkURL := strings.TrimSpace(os.Getenv(envRBACInnerCheckURL))
	if checkURL == "" {
		return fmt.Errorf("%s is required", envRBACInnerCheckURL)
	}
	apiSecret := strings.TrimSpace(os.Getenv(envRBACInnerAPIKey))
	if apiSecret == "" {
		return fmt.Errorf("%s is required", envRBACInnerAPIKey)
	}

	m.checker = &httpChecker{
		url:       checkURL,
		apiSecret: apiSecret,
		client: &http.Client{
			Timeout: time.Duration(m.Timeout),
		},
	}
	return nil
}

func (m *Middleware) ServeHTTP(w http.ResponseWriter, r *http.Request, next caddyhttp.Handler) error {
	id, err := extractIdentity(r)
	if err != nil {
		return writeRBACError(w, http.StatusUnauthorized, err.Error())
	}

	checkReq := innerCheckRequest{
		AccountID:    id.AccountID,
		TenantID:     id.TenantID,
		Scene:        m.Action,
		ResourceType: strings.TrimSpace(m.ResourceType),
		ResourceID:   strings.TrimSpace(m.ResourceID),
	}

	resp, status, err := m.checker.Check(r.Context(), checkReq)
	if err != nil {
		logging.Logger.Error("rbac inner check failed", "path", r.URL.Path, "error", err)
		return writeRBACError(w, http.StatusServiceUnavailable, "rbac check unavailable")
	}
	if status == http.StatusUnauthorized {
		return writeRBACError(w, http.StatusUnauthorized, "rbac inner authentication failed")
	}
	if status >= http.StatusBadRequest {
		reason := "rbac check failed"
		if resp != nil && strings.TrimSpace(resp.Reason) != "" {
			reason = resp.Reason
		}
		return writeRBACError(w, http.StatusServiceUnavailable, reason)
	}
	if resp == nil || !resp.Allowed {
		reason := "permission denied"
		if resp != nil && strings.TrimSpace(resp.Reason) != "" {
			reason = resp.Reason
		}
		return writeRBACError(w, http.StatusForbidden, reason)
	}

	return next.ServeHTTP(w, r)
}

func (m *Middleware) UnmarshalCaddyfile(d *caddyfile.Dispenser) error {
	for d.Next() {
		args := d.RemainingArgs()
		if len(args) < 1 || len(args) > 3 {
			return d.ArgErr()
		}
		m.Action = args[0]
		if len(args) > 1 {
			m.ResourceType = args[1]
		}
		if len(args) > 2 {
			m.ResourceID = args[2]
		}
	}
	return nil
}

func parseCaddyfile(h httpcaddyfile.Helper) (caddyhttp.MiddlewareHandler, error) {
	m := new(Middleware)
	err := m.UnmarshalCaddyfile(h.Dispenser)
	return m, err
}

type httpChecker struct {
	client    *http.Client
	url       string
	apiSecret string
}

func (h *httpChecker) Check(ctx context.Context, req innerCheckRequest) (*innerCheckResponse, int, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, 0, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, h.url, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set(headerInnerAPIKey, h.apiSecret)

	httpResp, err := h.client.Do(httpReq)
	if err != nil {
		return nil, 0, err
	}
	defer httpResp.Body.Close()

	respBody, err := io.ReadAll(httpResp.Body)
	if err != nil {
		return nil, httpResp.StatusCode, err
	}
	if len(respBody) == 0 {
		return nil, httpResp.StatusCode, nil
	}

	var resp innerCheckResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		if httpResp.StatusCode >= http.StatusBadRequest {
			return &innerCheckResponse{Reason: strings.TrimSpace(string(respBody))}, httpResp.StatusCode, nil
		}
		return nil, httpResp.StatusCode, err
	}
	return &resp, httpResp.StatusCode, nil
}

func extractIdentity(r *http.Request) (identity, error) {
	token := extractAccessToken(r)
	if strings.TrimSpace(token) == "" {
		return identity{}, errors.New("missing access token")
	}

	userID, err := parseUserID(token)
	if err != nil {
		return identity{}, err
	}
	return identity{
		AccountID: userID,
		TenantID:  strings.TrimSpace(r.Header.Get("X-Workspace-Id")),
	}, nil
}

func extractAccessToken(r *http.Request) string {
	// Try __Host-access_token first (secure cookie)
	if cookie, err := r.Cookie("__Host-access_token"); err == nil {
		return cookie.Value
	}
	// Fall back to access_token (non-secure cookie)
	if cookie, err := r.Cookie("access_token"); err == nil {
		return cookie.Value
	}
	// Fall back to Authorization header for backward compatibility
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" {
		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token != authHeader {
			return token
		}
	}
	return ""
}

func parseUserID(token string) (string, error) {
	difyJWT, err := utils.ParseDifyJWTToken(token)
	if err != nil {
		return "", err
	}
	userID := strings.TrimSpace(difyJWT.UserID)
	if userID == "" {
		return "", errors.New("user_id claim not found")
	}
	return userID, nil
}

func writeRBACError(w http.ResponseWriter, status int, message string) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(map[string]string{"error": message})
}

var (
	_ caddy.Provisioner           = (*Middleware)(nil)
	_ caddyhttp.MiddlewareHandler = (*Middleware)(nil)
	_ caddyfile.Unmarshaler       = (*Middleware)(nil)
)
