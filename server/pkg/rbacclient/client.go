package rbacclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/google/wire"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
)

const (
	HeaderInnerAPIKey    = "Enterprise-Api-Secret-Key"
	HeaderInnerTenantID  = "X-Inner-Tenant-Id"
	HeaderInnerAccountID = "X-Inner-Account-Id"

	envEnterpriseRBACAPIURL = "ENTERPRISE_RBAC_API_URL"
	envRBACInnerBaseURL     = "RBAC_INNER_BASE_URL"
	envRBACEnabled          = "RBAC_ENABLED"

	defaultTimeout = 10 * time.Second

	defaultMaxIdleConns        = 100
	defaultMaxIdleConnsPerHost = 100
	defaultIdleConnTimeout     = 90 * time.Second

	maxAccountRoleTenantsPerBatch = 1000
	maxResponseBodyBytes          = 4 << 20
	maxErrorBodySnippetBytes      = 1024
)

var ProviderSet = wire.NewSet(
	NewFromConfig,
	wire.Bind(new(WorkspaceOwnerClient), new(*Client)),
	wire.Bind(new(MemberRoleClient), new(*Client)),
	wire.Bind(new(PermissionChecker), new(*Client)),
)

// WorkspaceOwnerClient is the semantic surface for owner-role operations; all
// owner role_tag knowledge lives behind it, not in callers.
type WorkspaceOwnerClient interface {
	BootstrapAndBindWorkspaceOwner(ctx context.Context, tenantID, accountID string) error
	TransferOwner(ctx context.Context, tenantID, oldOwnerID, newOwnerID string) error
	IsOwnerRole(ctx context.Context, tenantID, roleID string) (bool, error)
	IsWorkspaceOwner(ctx context.Context, tenantID, accountID string) (bool, error)
}

type MemberRoleClient interface {
	ListRoles(ctx context.Context, tenantID, actorAccountID string) ([]*Role, error)
	ListMemberRoles(ctx context.Context, tenantID, actorAccountID, targetAccountID string) ([]*Role, error)
	BatchListMemberRoles(ctx context.Context, tenantID, actorAccountID string, targetAccountIDs []string) (map[string][]*Role, error)
	ListAccountRolesByTenants(ctx context.Context, actorAccountID, targetAccountID string, tenantIDs []string, language string) (map[string][]*Role, error)
	ReplaceMemberRoles(ctx context.Context, tenantID, actorAccountID, targetAccountID string, roleIDs []string) ([]*Role, error)
	DeleteMemberBindings(ctx context.Context, tenantID, actorAccountID, targetAccountID string) error
}

type PermissionChecker interface {
	CheckPermission(ctx context.Context, req CheckPermissionRequest) (*CheckPermissionResponse, error)
}

type Role struct {
	Id          string   `json:"id,omitempty"`
	TenantID    string   `json:"tenant_id,omitempty"`
	IsBuiltin   bool     `json:"is_builtin,omitempty"`
	RoleTag     string   `json:"role_tag,omitempty"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
}

type CheckPermissionRequest struct {
	AccountID    string `json:"account_id"`
	TenantID     string `json:"tenant_id,omitempty"`
	Scene        string `json:"scene"`
	ResourceType string `json:"resource_type,omitempty"`
	ResourceID   string `json:"resource_id,omitempty"`
}

type CheckPermissionResponse struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

type Config struct {
	Endpoint string
	APIKey   string
	Client   *http.Client
}

type Client struct {
	endpoint string
	apiKey   string
	client   *http.Client
}

// IsNil reports whether an optional RBAC client is absent, including a nil
// *Client wrapped in one of the client interfaces.
func IsNil(client any) bool {
	if client == nil {
		return true
	}
	c, ok := client.(*Client)
	return ok && c == nil
}

func NewFromConfig(c *conf.Server) (*Client, error) {
	if !isRBACEnabled() {
		return nil, nil
	}
	endpoint := strings.TrimSpace(os.Getenv(envEnterpriseRBACAPIURL))
	if endpoint == "" {
		endpoint = strings.TrimSpace(os.Getenv(envRBACInnerBaseURL))
	}
	return New(Config{
		Endpoint: endpoint,
		APIKey:   c.GetEnterprise().GetApiSecretKey(),
	})
}

func New(c Config) (*Client, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(c.Endpoint), "/")
	if endpoint == "" {
		return nil, fmt.Errorf("%s or %s is required", envEnterpriseRBACAPIURL, envRBACInnerBaseURL)
	}
	apiKey := strings.TrimSpace(c.APIKey)
	if apiKey == "" {
		return nil, fmt.Errorf("enterprise api secret key is required")
	}
	httpClient := c.Client
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout:   defaultTimeout,
			Transport: newDefaultTransport(),
			// Internal secret headers must never follow an upstream redirect.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return &Client{
		endpoint: endpoint,
		apiKey:   apiKey,
		client:   httpClient,
	}, nil
}

func newDefaultTransport() *http.Transport {
	var transport *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok && base != nil {
		transport = base.Clone()
	} else {
		transport = &http.Transport{}
	}
	transport.MaxIdleConns = defaultMaxIdleConns
	transport.MaxIdleConnsPerHost = defaultMaxIdleConnsPerHost
	transport.IdleConnTimeout = defaultIdleConnTimeout
	return transport
}

func (c *Client) BootstrapAndBindWorkspaceOwner(ctx context.Context, tenantID, accountID string) error {
	var out map[string]string
	return c.do(ctx, http.MethodPost, "/inner/api/rbac/workspaces/bootstrap-owner", tenantID, accountID, nil, &out)
}

func (c *Client) ListRoles(ctx context.Context, tenantID, actorAccountID string) ([]*Role, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/inner/api/rbac/roles", tenantID, actorAccountID, nil, &raw); err != nil {
		return nil, err
	}
	return decodeRoles(raw)
}

func (c *Client) ListMemberRoles(ctx context.Context, tenantID, actorAccountID, targetAccountID string) ([]*Role, error) {
	var out memberRolesResponse
	path := "/inner/api/rbac/members/rbac-roles?account_id=" + url.QueryEscape(strings.TrimSpace(targetAccountID))
	if err := c.do(ctx, http.MethodGet, path, tenantID, actorAccountID, nil, &out); err != nil {
		return nil, err
	}
	return out.Roles, nil
}

func (c *Client) BatchListMemberRoles(ctx context.Context, tenantID, actorAccountID string, targetAccountIDs []string) (map[string][]*Role, error) {
	var out batchMemberRolesResponse
	body := batchMemberRolesRequest{MemberIDs: targetAccountIDs}
	if err := c.do(ctx, http.MethodPost, "/inner/api/rbac/members/rbac-roles/batch", tenantID, actorAccountID, body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) ListAccountRolesByTenants(ctx context.Context, actorAccountID, targetAccountID string, tenantIDs []string, language string) (map[string][]*Role, error) {
	if len(tenantIDs) == 0 {
		return map[string][]*Role{}, nil
	}

	parsedTarget, err := uuid.Parse(strings.TrimSpace(targetAccountID))
	if err != nil || parsedTarget == uuid.Nil {
		return nil, fmt.Errorf("invalid target account id %q", targetAccountID)
	}
	canonicalTarget := parsedTarget.String()

	uniqueTenants := make([]string, 0, len(tenantIDs))
	seenTenants := make(map[string]struct{}, len(tenantIDs))
	for _, rawTenantID := range tenantIDs {
		parsedTenant, parseErr := uuid.Parse(strings.TrimSpace(rawTenantID))
		if parseErr != nil || parsedTenant == uuid.Nil {
			return nil, fmt.Errorf("invalid tenant id %q", rawTenantID)
		}
		canonicalTenant := parsedTenant.String()
		if _, exists := seenTenants[canonicalTenant]; exists {
			continue
		}
		seenTenants[canonicalTenant] = struct{}{}
		uniqueTenants = append(uniqueTenants, canonicalTenant)
	}

	path := "/inner/api/rbac/accounts/rbac-roles"
	if lang := strings.TrimSpace(language); lang != "" {
		path += "?language=" + url.QueryEscape(lang)
	}

	merged := make(map[string][]*Role, len(uniqueTenants))
	for chunk := range slices.Chunk(uniqueTenants, maxAccountRoleTenantsPerBatch) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var out accountRolesByTenantsResponse
		reqBody := accountRolesByTenantsRequest{
			AccountID: canonicalTarget,
			TenantIDs: chunk,
		}
		if err := c.doSecretOnly(ctx, http.MethodPost, path, actorAccountID, reqBody, &out); err != nil {
			return nil, err
		}
		if strings.ToLower(strings.TrimSpace(out.AccountID)) != canonicalTarget {
			return nil, fmt.Errorf("rbac inner api account_id mismatch: got %q, want %q", out.AccountID, canonicalTarget)
		}
		if out.RolesByTenant == nil {
			return nil, fmt.Errorf("rbac inner api response missing roles_by_tenant")
		}
		for _, tenantID := range chunk {
			rawRoles, ok := out.RolesByTenant[tenantID]
			if !ok {
				return nil, fmt.Errorf("rbac inner api response missing tenant_id %q", tenantID)
			}
			trimmed := bytes.TrimSpace(rawRoles)
			if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
				return nil, fmt.Errorf("rbac inner api response has null roles for tenant_id %q", tenantID)
			}
			var roles []*Role
			if err := json.Unmarshal(trimmed, &roles); err != nil {
				return nil, fmt.Errorf("decode rbac roles for tenant_id %q: %w", tenantID, err)
			}
			if roles == nil {
				return nil, fmt.Errorf("rbac inner api response has null roles for tenant_id %q", tenantID)
			}
			for _, role := range roles {
				if role == nil || strings.TrimSpace(role.Id) == "" || strings.TrimSpace(role.Name) == "" {
					return nil, fmt.Errorf("rbac inner api returned invalid role for tenant_id %q", tenantID)
				}
				if role.TenantID != "" && strings.ToLower(strings.TrimSpace(role.TenantID)) != tenantID {
					return nil, fmt.Errorf("rbac inner api role tenant_id mismatch for %q: got %q", tenantID, role.TenantID)
				}
			}
			merged[tenantID] = roles
		}
	}

	return merged, nil
}

func (c *Client) ReplaceMemberRoles(ctx context.Context, tenantID, actorAccountID, targetAccountID string, roleIDs []string) ([]*Role, error) {
	var out memberRolesResponse
	path := "/inner/api/rbac/members/rbac-roles?account_id=" + url.QueryEscape(strings.TrimSpace(targetAccountID))
	body := updateMemberRolesRequest{RoleIDs: roleIDs}
	if err := c.do(ctx, http.MethodPut, path, tenantID, actorAccountID, body, &out); err != nil {
		return nil, err
	}
	return out.Roles, nil
}

func (c *Client) DeleteMemberBindings(ctx context.Context, tenantID, actorAccountID, targetAccountID string) error {
	path := "/inner/api/rbac/members/rbac-bindings?account_id=" + url.QueryEscape(strings.TrimSpace(targetAccountID))
	return c.do(ctx, http.MethodDelete, path, tenantID, actorAccountID, nil, nil)
}

func (c *Client) CheckPermission(ctx context.Context, req CheckPermissionRequest) (*CheckPermissionResponse, error) {
	var out CheckPermissionResponse
	if err := c.do(ctx, http.MethodPost, "/inner/api/rbac/check-access", req.TenantID, "", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type updateMemberRolesRequest struct {
	RoleIDs []string `json:"role_ids"`
}

type rolesResponse struct {
	Roles []*Role `json:"roles"`
	Data  []*Role `json:"data"`
}

type batchMemberRolesRequest struct {
	MemberIDs []string `json:"member_ids"`
}

type memberRolesResponse struct {
	AccountID string  `json:"account_id"`
	Roles     []*Role `json:"roles"`
}

type batchMemberRolesResponse map[string][]*Role

type accountRolesByTenantsRequest struct {
	AccountID string   `json:"account_id"`
	TenantIDs []string `json:"tenant_ids"`
}

type accountRolesByTenantsResponse struct {
	AccountID     string                     `json:"account_id"`
	RolesByTenant map[string]json.RawMessage `json:"roles_by_tenant"`
}

func decodeRoles(raw json.RawMessage) ([]*Role, error) {
	var roles []*Role
	if err := json.Unmarshal(raw, &roles); err == nil {
		return roles, nil
	}

	var out rolesResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode rbac roles response: %w", err)
	}
	if out.Roles != nil {
		return out.Roles, nil
	}
	return out.Data, nil
}

func (c *Client) do(ctx context.Context, method, path, tenantID, accountID string, body any, out any) error {
	tenantID = strings.TrimSpace(tenantID)
	if tenantID == "" {
		return fmt.Errorf("rbac inner tenant id is required")
	}
	return c.doRequest(ctx, method, path, tenantID, accountID, false, body, out)
}

func (c *Client) doSecretOnly(ctx context.Context, method, path, accountID string, body any, out any) error {
	return c.doRequest(ctx, method, path, "", accountID, true, body, out)
}

func (c *Client) doRequest(ctx context.Context, method, path, tenantID, accountID string, requireOK bool, body any, out any) error {
	var reader io.Reader
	if body != nil {
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(HeaderInnerAPIKey, c.apiKey)
	if tenantID != "" {
		req.Header.Set(HeaderInnerTenantID, tenantID)
	}
	if strings.TrimSpace(accountID) != "" {
		req.Header.Set(HeaderInnerAccountID, strings.TrimSpace(accountID))
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	badStatus := resp.StatusCode >= http.StatusBadRequest
	if requireOK {
		badStatus = resp.StatusCode != http.StatusOK
	}
	if badStatus {
		snippet, readErr := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySnippetBytes))
		if readErr != nil {
			return fmt.Errorf("rbac inner api %s %s returned %d (read error: %w)", method, path, resp.StatusCode, readErr)
		}
		return fmt.Errorf("rbac inner api %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(snippet)))
	}

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes+1))
	if err != nil {
		return err
	}
	if len(respBody) > maxResponseBodyBytes {
		return fmt.Errorf("rbac inner api %s %s response exceeds %d bytes limit", method, path, maxResponseBodyBytes)
	}
	if out == nil || len(respBody) == 0 {
		return nil
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decode rbac inner api response: %w", err)
	}
	return nil
}

func isRBACEnabled() bool {
	enabled, err := strconv.ParseBool(os.Getenv(envRBACEnabled))
	return err == nil && enabled
}
