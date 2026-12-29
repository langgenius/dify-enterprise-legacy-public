package rbacclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
)

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestNewFromConfig_RBACDisabledSkipsClientConfig(t *testing.T) {
	t.Setenv(envRBACEnabled, "false")
	t.Setenv(envEnterpriseRBACAPIURL, "")
	t.Setenv(envRBACInnerBaseURL, "")

	c, err := NewFromConfig(&conf.Server{})
	if err != nil {
		t.Fatalf("new disabled client: %v", err)
	}
	if c != nil {
		t.Fatalf("expected nil client when RBAC is disabled")
	}
}

func TestBootstrapAndBindWorkspaceOwner(t *testing.T) {
	var gotPath, gotTenant, gotAccount, gotSecret string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		gotAccount = r.Header.Get(HeaderInnerAccountID)
		gotSecret = r.Header.Get(HeaderInnerAPIKey)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"message":"success"}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	if err := c.BootstrapAndBindWorkspaceOwner(t.Context(), "tenant-1", "account-1"); err != nil {
		t.Fatalf("bootstrap owner: %v", err)
	}
	if gotPath != "/inner/api/rbac/workspaces/bootstrap-owner" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotTenant != "tenant-1" || gotAccount != "account-1" || gotSecret != "secret" {
		t.Fatalf("unexpected headers: tenant=%q account=%q secret=%q", gotTenant, gotAccount, gotSecret)
	}
}

func TestReplaceMemberRoles(t *testing.T) {
	var gotPath, gotMethod, gotTenant, gotAccount string
	var gotBody string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		gotAccount = r.Header.Get(HeaderInnerAccountID)
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"account_id":"target-1","roles":[]}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	if _, err := c.ReplaceMemberRoles(t.Context(), "tenant-1", "actor-1", "target-1", []string{"role-1"}); err != nil {
		t.Fatalf("replace member roles: %v", err)
	}
	if gotPath != "/inner/api/rbac/members/rbac-roles" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotMethod != http.MethodPut {
		t.Fatalf("unexpected method: %s", gotMethod)
	}
	if gotTenant != "tenant-1" || gotAccount != "actor-1" {
		t.Fatalf("unexpected headers: tenant=%q account=%q", gotTenant, gotAccount)
	}
	if gotBody != `{"role_ids":["role-1"]}` {
		t.Fatalf("unexpected body: %s", gotBody)
	}
}

func TestListRoles(t *testing.T) {
	var gotPath, gotMethod, gotTenant, gotAccount string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		gotAccount = r.Header.Get(HeaderInnerAccountID)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"roles":[{"id":"role-1","name":"normal"}]}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	roles, err := c.ListRoles(t.Context(), "tenant-1", "actor-1")
	if err != nil {
		t.Fatalf("list roles: %v", err)
	}
	if gotPath != "/inner/api/rbac/roles" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotMethod != http.MethodGet {
		t.Fatalf("unexpected method: %s", gotMethod)
	}
	if gotTenant != "tenant-1" || gotAccount != "actor-1" {
		t.Fatalf("unexpected headers: tenant=%q account=%q", gotTenant, gotAccount)
	}
	if len(roles) != 1 || roles[0].Id != "role-1" || roles[0].Name != "normal" {
		t.Fatalf("unexpected roles: %#v", roles)
	}
}

func TestBatchListMemberRoles(t *testing.T) {
	var gotPath, gotMethod, gotTenant, gotAccount, gotSecret string
	var gotBody string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		gotAccount = r.Header.Get(HeaderInnerAccountID)
		gotSecret = r.Header.Get(HeaderInnerAPIKey)
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"target-1":[{"id":"role-1","name":"normal"}],"target-2":[{"id":"role-2","name":"admin"}]}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	rolesByMemberID, err := c.BatchListMemberRoles(t.Context(), "tenant-1", "actor-1", []string{"target-1", "target-2"})
	if err != nil {
		t.Fatalf("batch list member roles: %v", err)
	}
	if gotPath != "/inner/api/rbac/members/rbac-roles/batch" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("unexpected method: %s", gotMethod)
	}
	if gotTenant != "tenant-1" || gotAccount != "actor-1" || gotSecret != "secret" {
		t.Fatalf("unexpected headers: tenant=%q account=%q secret=%q", gotTenant, gotAccount, gotSecret)
	}
	if gotBody != `{"member_ids":["target-1","target-2"]}` {
		t.Fatalf("unexpected body: %s", gotBody)
	}
	if rolesByMemberID["target-1"][0].Name != "normal" || rolesByMemberID["target-2"][0].Name != "admin" {
		t.Fatalf("unexpected response: %#v", rolesByMemberID)
	}
}

func TestCheckPermission(t *testing.T) {
	var gotPath, gotMethod, gotTenant, gotSecret string
	var gotBody string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		gotSecret = r.Header.Get(HeaderInnerAPIKey)
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"allowed":true}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	resp, err := c.CheckPermission(t.Context(), CheckPermissionRequest{
		AccountID:    "account-1",
		TenantID:     "tenant-1",
		Scene:        "app.acl.access_config",
		ResourceType: "app",
		ResourceID:   "app-1",
	})
	if err != nil {
		t.Fatalf("check permission: %v", err)
	}
	if resp == nil || !resp.Allowed {
		t.Fatalf("unexpected response: %#v", resp)
	}
	if gotPath != "/inner/api/rbac/check-access" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("unexpected method: %s", gotMethod)
	}
	if gotTenant != "tenant-1" || gotSecret != "secret" {
		t.Fatalf("unexpected headers: tenant=%q secret=%q", gotTenant, gotSecret)
	}
	wantBody := `{"account_id":"account-1","tenant_id":"tenant-1","scene":"app.acl.access_config","resource_type":"app","resource_id":"app-1"}`
	if gotBody != wantBody {
		t.Fatalf("unexpected body: %s", gotBody)
	}
}

func TestDeleteMemberBindings(t *testing.T) {
	var gotMethod, gotPath, gotAccount, gotTenant string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAccount = r.URL.Query().Get("account_id")
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"result":"success"}`)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	if err := c.DeleteMemberBindings(t.Context(), "tenant-1", "", "member-1"); err != nil {
		t.Fatalf("delete member bindings: %v", err)
	}
	if gotMethod != http.MethodDelete || gotPath != "/inner/api/rbac/members/rbac-bindings" {
		t.Fatalf("unexpected request: %s %s", gotMethod, gotPath)
	}
	if gotAccount != "member-1" {
		t.Fatalf("unexpected account_id: %s", gotAccount)
	}
	if gotTenant != "tenant-1" {
		t.Fatalf("unexpected tenant: %s", gotTenant)
	}
}

func TestNewUsesDedicatedClonedTransport(t *testing.T) {
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	tr, ok := c.client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", c.client.Transport)
	}
	if tr == http.DefaultTransport {
		t.Fatalf("expected dedicated transport, not http.DefaultTransport")
	}
	if tr.MaxIdleConns != defaultMaxIdleConns || tr.MaxIdleConnsPerHost != defaultMaxIdleConnsPerHost || tr.IdleConnTimeout != defaultIdleConnTimeout {
		t.Fatalf("unexpected transport settings: MaxIdleConns=%d MaxIdleConnsPerHost=%d IdleConnTimeout=%s",
			tr.MaxIdleConns, tr.MaxIdleConnsPerHost, tr.IdleConnTimeout)
	}
	if c.client.Timeout != 10*time.Second {
		t.Fatalf("unexpected timeout: %s", c.client.Timeout)
	}
}

func TestListAccountRolesByTenants_EmptySkipsHTTP(t *testing.T) {
	var calls atomic.Int32
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, fmt.Errorf("unexpected HTTP call")
	})

	got, err := c.ListAccountRolesByTenants(t.Context(), "actor-1", "00000000-0000-0000-0000-000000000001", nil, "zh")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty map, got %#v", got)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls, got %d", calls.Load())
	}
}

func TestListAccountRolesByTenants_HeadersLanguageAndNormalization(t *testing.T) {
	const (
		targetUpper  = "00000000-0000-0000-0000-0000000000AA"
		targetLower  = "00000000-0000-0000-0000-0000000000aa"
		tenant1Upper = "11111111-1111-1111-1111-1111111111AA"
		tenant1Lower = "11111111-1111-1111-1111-1111111111aa"
		tenant2Lower = "22222222-2222-2222-2222-2222222222bb"
	)

	var gotMethod, gotPath, gotQuery, gotSecret, gotAccount, gotTenant string
	var gotReq accountRolesByTenantsRequest
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		gotSecret = r.Header.Get(HeaderInnerAPIKey)
		gotAccount = r.Header.Get(HeaderInnerAccountID)
		gotTenant = r.Header.Get(HeaderInnerTenantID)
		if err := json.NewDecoder(r.Body).Decode(&gotReq); err != nil {
			return nil, err
		}
		respJSON := fmt.Sprintf(
			`{"account_id":%q,"roles_by_tenant":{%q:[{"id":"role-1","name":"Admin"}],%q:[]}}`,
			targetLower, tenant1Lower, tenant2Lower,
		)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(respJSON)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	got, err := c.ListAccountRolesByTenants(t.Context(), "actor-1", targetUpper, []string{tenant1Upper, tenant1Lower, tenant2Lower}, "ja")
	if err != nil {
		t.Fatalf("list account roles by tenants: %v", err)
	}
	if gotMethod != http.MethodPost || gotPath != "/inner/api/rbac/accounts/rbac-roles" || gotQuery != "language=ja" {
		t.Fatalf("unexpected request: %s %s?%s", gotMethod, gotPath, gotQuery)
	}
	if gotSecret != "secret" || gotAccount != "actor-1" || gotTenant != "" {
		t.Fatalf("unexpected headers: secret=%q account=%q tenant=%q", gotSecret, gotAccount, gotTenant)
	}
	if gotReq.AccountID != targetLower || len(gotReq.TenantIDs) != 2 || gotReq.TenantIDs[0] != tenant1Lower || gotReq.TenantIDs[1] != tenant2Lower {
		t.Fatalf("unexpected body: %#v", gotReq)
	}
	if len(got[tenant1Lower]) != 1 || got[tenant1Lower][0].Name != "Admin" {
		t.Fatalf("unexpected tenant1 roles: %#v", got[tenant1Lower])
	}
	if got[tenant2Lower] == nil || len(got[tenant2Lower]) != 0 {
		t.Fatalf("expected non-nil empty roles slice for tenant2, got %#v", got[tenant2Lower])
	}
}

func TestListAccountRolesByTenants_ChunksOver1000AndMerges(t *testing.T) {
	const targetID = "00000000-0000-0000-0000-000000000001"
	tenantIDs := make([]string, 1002)
	for i := range tenantIDs {
		tenantIDs[i] = uuid.NewString()
	}

	var chunkSizes []int
	var gotRawQueries []string
	c, err := New(Config{
		Endpoint: "http://rbac.example",
		APIKey:   "secret",
	})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get(HeaderInnerTenantID) != "" {
			t.Fatalf("expected no %s header", HeaderInnerTenantID)
		}
		gotRawQueries = append(gotRawQueries, r.URL.RawQuery)
		var req accountRolesByTenantsRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		chunkSizes = append(chunkSizes, len(req.TenantIDs))
		rolesByTenant := make(map[string][]*Role, len(req.TenantIDs))
		for _, tid := range req.TenantIDs {
			rolesByTenant[tid] = []*Role{{Id: "role-" + tid[:8], Name: "Member"}}
		}
		payload, _ := json.Marshal(map[string]any{
			"account_id":      req.AccountID,
			"roles_by_tenant": rolesByTenant,
		})
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(string(payload))),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})

	got, err := c.ListAccountRolesByTenants(t.Context(), "", targetID, tenantIDs, "")
	if err != nil {
		t.Fatalf("chunked lookup failed: %v", err)
	}
	if len(chunkSizes) != 2 || chunkSizes[0] != 1000 || chunkSizes[1] != 2 {
		t.Fatalf("unexpected chunk sizes: %#v", chunkSizes)
	}
	if gotRawQueries[0] != "" || gotRawQueries[1] != "" {
		t.Fatalf("expected empty query when language omitted, got %#v", gotRawQueries)
	}
	if len(got) != 1002 {
		t.Fatalf("expected 1002 merged entries, got %d", len(got))
	}
	for _, tid := range tenantIDs {
		if len(got[tid]) != 1 || got[tid][0].Name != "Member" {
			t.Fatalf("missing merged role for %s: %#v", tid, got[tid])
		}
	}
}

func TestListAccountRolesByTenants_Errors(t *testing.T) {
	const (
		targetID = "00000000-0000-0000-0000-000000000001"
		tenant1  = "11111111-1111-1111-1111-111111111111"
		tenant2  = "22222222-2222-2222-2222-222222222222"
	)

	cases := []struct {
		name       string
		statusCode int
		respBody   string
		wantSubstr string
	}{
		{
			name:       "account_id mismatch",
			statusCode: http.StatusOK,
			respBody:   fmt.Sprintf(`{"account_id":"99999999-9999-9999-9999-999999999999","roles_by_tenant":{%q:[],%q:[]}}`, tenant1, tenant2),
			wantSubstr: "account_id mismatch",
		},
		{
			name:       "missing roles_by_tenant",
			statusCode: http.StatusOK,
			respBody:   fmt.Sprintf(`{"account_id":%q}`, targetID),
			wantSubstr: "missing roles_by_tenant",
		},
		{
			name:       "missing requested tenant key",
			statusCode: http.StatusOK,
			respBody:   fmt.Sprintf(`{"account_id":%q,"roles_by_tenant":{%q:[]}}`, targetID, tenant1),
			wantSubstr: "missing tenant_id",
		},
		{
			name:       "null roles array",
			statusCode: http.StatusOK,
			respBody:   fmt.Sprintf(`{"account_id":%q,"roles_by_tenant":{%q:null,%q:[]}}`, targetID, tenant1, tenant2),
			wantSubstr: "null roles",
		},
		{
			name:       "role missing name",
			statusCode: http.StatusOK,
			respBody:   fmt.Sprintf(`{"account_id":%q,"roles_by_tenant":{%q:[{"id":"r1","name":""}],%q:[]}}`, targetID, tenant1, tenant2),
			wantSubstr: "invalid role",
		},
		{
			name:       "role tenant_id mismatch",
			statusCode: http.StatusOK,
			respBody:   fmt.Sprintf(`{"account_id":%q,"roles_by_tenant":{%q:[{"id":"r1","name":"Admin","tenant_id":%q}],%q:[]}}`, targetID, tenant1, tenant2, tenant2),
			wantSubstr: "role tenant_id mismatch",
		},
		{
			name:       "non-200 204 status",
			statusCode: http.StatusNoContent,
			respBody:   ``,
			wantSubstr: "returned 204",
		},
		{
			name:       "non-200 status",
			statusCode: http.StatusServiceUnavailable,
			respBody:   `{"message":"upstream down"}`,
			wantSubstr: "returned 503",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var closed atomic.Bool
			c, err := New(Config{Endpoint: "http://rbac.example", APIKey: "secret"})
			if err != nil {
				t.Fatalf("new client: %v", err)
			}
			c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: tc.statusCode,
					Body:       &trackingReadCloser{Reader: strings.NewReader(tc.respBody), closed: &closed},
					Header:     make(http.Header),
					Request:    r,
				}, nil
			})

			_, err = c.ListAccountRolesByTenants(t.Context(), "actor-1", targetID, []string{tenant1, tenant2}, "en")
			if err == nil || !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSubstr, err)
			}
			if !closed.Load() {
				t.Fatalf("expected response body to be closed")
			}
		})
	}
}

type trackingReadCloser struct {
	io.Reader
	closed *atomic.Bool
}

func (t *trackingReadCloser) Close() error {
	t.closed.Store(true)
	return nil
}

func TestListAccountRolesByTenants_RejectsNilUUIDsWithoutHTTP(t *testing.T) {
	var calls atomic.Int32
	c, err := New(Config{Endpoint: "http://rbac.example", APIKey: "secret"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, fmt.Errorf("unexpected HTTP call")
	})

	if _, err := c.ListAccountRolesByTenants(t.Context(), "actor-1", uuid.Nil.String(), []string{"11111111-1111-1111-1111-111111111111"}, "en"); err == nil {
		t.Fatalf("expected error for nil target UUID")
	}
	if _, err := c.ListAccountRolesByTenants(t.Context(), "actor-1", "00000000-0000-0000-0000-000000000001", []string{uuid.Nil.String()}, "en"); err == nil {
		t.Fatalf("expected error for nil tenant UUID")
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls, got %d", calls.Load())
	}
}

func TestListAccountRolesByTenants_DoesNotFollowRedirects(t *testing.T) {
	var redirectTargetCalls atomic.Int32
	redirectTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirectTargetCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer redirectTarget.Close()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, redirectTarget.URL+"/steal", http.StatusFound)
	}))
	defer upstream.Close()

	c, err := New(Config{Endpoint: upstream.URL, APIKey: "super-secret"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}

	_, err = c.ListAccountRolesByTenants(t.Context(), "actor-1", "00000000-0000-0000-0000-000000000001", []string{"11111111-1111-1111-1111-111111111111"}, "en")
	if err == nil || !strings.Contains(err.Error(), "returned 302") {
		t.Fatalf("expected 302 rejection error, got %v", err)
	}
	if redirectTargetCalls.Load() != 0 {
		t.Fatalf("redirect target must never be contacted, got %d calls", redirectTargetCalls.Load())
	}
}

func TestListAccountRolesByTenants_SecondChunkFailureAndContextCancellation(t *testing.T) {
	const targetID = "00000000-0000-0000-0000-000000000001"
	tenantIDs := make([]string, 1002)
	for i := range tenantIDs {
		tenantIDs[i] = uuid.NewString()
	}

	t.Run("second chunk fails", func(t *testing.T) {
		var calls atomic.Int32
		c, err := New(Config{Endpoint: "http://rbac.example", APIKey: "secret"})
		if err != nil {
			t.Fatalf("new client: %v", err)
		}
		c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			callNum := calls.Add(1)
			if callNum == 2 {
				return &http.Response{
					StatusCode: http.StatusBadGateway,
					Body:       io.NopCloser(strings.NewReader(`{"message":"chunk 2 down"}`)),
					Header:     make(http.Header),
					Request:    r,
				}, nil
			}
			var req accountRolesByTenantsRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			rolesByTenant := make(map[string][]*Role, len(req.TenantIDs))
			for _, tid := range req.TenantIDs {
				rolesByTenant[tid] = []*Role{{Id: "r1", Name: "Admin"}}
			}
			payload, _ := json.Marshal(map[string]any{"account_id": req.AccountID, "roles_by_tenant": rolesByTenant})
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(string(payload))),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		})

		_, err = c.ListAccountRolesByTenants(t.Context(), "actor-1", targetID, tenantIDs, "en")
		if err == nil || !strings.Contains(err.Error(), "returned 502") {
			t.Fatalf("expected 502 error on second chunk, got %v", err)
		}
		if calls.Load() != 2 {
			t.Fatalf("expected 2 chunk calls, got %d", calls.Load())
		}
	})

	t.Run("context canceled between chunks skips second chunk", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		var calls atomic.Int32
		c, err := New(Config{Endpoint: "http://rbac.example", APIKey: "secret"})
		if err != nil {
			t.Fatalf("new client: %v", err)
		}
		c.client.Transport = roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			var req accountRolesByTenantsRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			rolesByTenant := make(map[string][]*Role, len(req.TenantIDs))
			for _, tid := range req.TenantIDs {
				rolesByTenant[tid] = []*Role{{Id: "r1", Name: "Admin"}}
			}
			payload, _ := json.Marshal(map[string]any{"account_id": req.AccountID, "roles_by_tenant": rolesByTenant})
			cancel()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(string(payload))),
				Header:     make(http.Header),
				Request:    r,
			}, nil
		})

		_, err = c.ListAccountRolesByTenants(ctx, "actor-1", targetID, tenantIDs, "en")
		if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
			t.Fatalf("expected context canceled error, got %v", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("expected second chunk to be skipped after cancel, got %d calls", calls.Load())
		}
	})
}
