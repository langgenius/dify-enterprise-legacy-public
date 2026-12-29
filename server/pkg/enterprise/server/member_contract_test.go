package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	jwtctx "github.com/go-kratos/kratos/contrib/middleware/jwt/v3"
	"github.com/go-kratos/kratos/v3/middleware/validate"
	khttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	commonpb "github.com/langgenius/dify-enterprise/pkg/apis/pagination"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/service"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

type memberContractRouteSpy struct {
	v1.UnimplementedEnterpriseMemberServer
	getMemberCalled            bool
	lastGetMemberID            string
	listOptionsCalled          bool
	lastListOptionsReq         *v1.ListMemberOptionsReq
	listMemberWorkspacesCalled bool
	lastListWorkspacesReq      *v1.ListMemberWorkspacesReq
}

func (s *memberContractRouteSpy) reset() {
	s.getMemberCalled = false
	s.lastGetMemberID = ""
	s.listOptionsCalled = false
	s.lastListOptionsReq = nil
	s.listMemberWorkspacesCalled = false
	s.lastListWorkspacesReq = nil
}

func (s *memberContractRouteSpy) GetMember(_ context.Context, req *v1.GetMemberReq) (*v1.GetMemberReply, error) {
	s.getMemberCalled = true
	s.lastGetMemberID = req.GetId()
	return &v1.GetMemberReply{
		Account: &v1.AccountDetail{
			Account: &v1.Account{Id: req.GetId()},
		},
	}, nil
}

func (s *memberContractRouteSpy) ListMemberOptions(_ context.Context, req *v1.ListMemberOptionsReq) (*v1.ListMemberOptionsReply, error) {
	s.listOptionsCalled = true
	s.lastListOptionsReq = req
	return &v1.ListMemberOptionsReply{
		Data:       []*v1.Account{},
		Pagination: &commonpb.Pagination{CurrentPage: req.GetPageNumber(), PerPage: req.GetResultsPerPage()},
	}, nil
}

func (s *memberContractRouteSpy) ListMemberWorkspaces(_ context.Context, req *v1.ListMemberWorkspacesReq) (*v1.ListMemberWorkspacesReply, error) {
	s.listMemberWorkspacesCalled = true
	s.lastListWorkspacesReq = req
	return &v1.ListMemberWorkspacesReply{
		AccountId:  req.GetId(),
		Workspaces: []*v1.MemberWorkspace{},
	}, nil
}

func TestMemberContractSelectors(t *testing.T) {
	ctx := context.Background()
	ops := []string{
		v1.OperationEnterpriseMemberListMemberOptions,
		v1.OperationEnterpriseMemberListMemberWorkspaces,
	}

	whiteList := NewWhiteListMatcher()
	mfaAuth := NewMFACompletedAuthRouterList()
	licenseRouter := NewLicenseRouterList()
	overLimit := NewOverLimitRouterList()
	innerRouter := NewInnerRouterList()
	adminAPIRouter := NewAdminApiRouterList()
	difyUserRouter := NewDifyUserRouterList()
	scimBlock := NewSCIMBlockRouterList()

	for _, op := range ops {
		t.Run(op, func(t *testing.T) {
			require.True(t, whiteList(ctx, op), "must require dashboard JWT/session auth")
			require.True(t, mfaAuth(ctx, op), "must require completed MFA")
			require.True(t, licenseRouter(ctx, op), "must enforce license middleware")
			require.False(t, overLimit(ctx, op), "must remain allowed under over-limit via memberPrefix")
			require.False(t, innerRouter(ctx, op), "must not match inner router auth")
			require.False(t, adminAPIRouter(ctx, op), "must not match admin-api auth")
			require.False(t, difyUserRouter(ctx, op), "must not match dify-user auth")
			require.False(t, scimBlock(ctx, op), "read-only member endpoints must not be blocked by SCIM")
		})
	}
}

func TestMemberContractRoutesAndValidation(t *testing.T) {
	const (
		validMemberID    = "00000000-0000-0000-0000-000000000001"
		validWorkspaceID = "00000000-0000-0000-0000-000000000002"
	)

	spy := &memberContractRouteSpy{}
	srv := khttp.NewServer(khttp.Middleware(validate.Validator()))
	v1.RegisterEnterpriseMemberHTTPServer(srv, spy)

	t.Run("ListMemberOptions binds camelCase and snake_case parameters cleanly", func(t *testing.T) {
		validCases := []struct {
			name               string
			path               string
			wantEmail          string
			wantStatus         string
			wantWorkspaceID    string
			wantPageNumber     int32
			wantResultsPerPage int32
		}{
			{
				name:               "snake_case minimal",
				path:               "/v1/dashboard/api/member-options?page_number=1&results_per_page=10",
				wantPageNumber:     1,
				wantResultsPerPage: 10,
			},
			{
				name:               "camelCase query parameters with all filters",
				path:               "/v1/dashboard/api/member-options?email=alice@example.com&status=active&workspaceId=" + validWorkspaceID + "&pageNumber=2&resultsPerPage=20",
				wantEmail:          "alice@example.com",
				wantStatus:         "active",
				wantWorkspaceID:    validWorkspaceID,
				wantPageNumber:     2,
				wantResultsPerPage: 20,
			},
			{
				name:               "camelCase lower bound resultsPerPage=1",
				path:               "/v1/dashboard/api/member-options?pageNumber=1&resultsPerPage=1",
				wantPageNumber:     1,
				wantResultsPerPage: 1,
			},
			{
				name:               "status empty",
				path:               "/v1/dashboard/api/member-options?status=&page_number=1&results_per_page=10",
				wantStatus:         "",
				wantPageNumber:     1,
				wantResultsPerPage: 10,
			},
			{
				name:               "status active",
				path:               "/v1/dashboard/api/member-options?status=active&page_number=1&results_per_page=10",
				wantStatus:         "active",
				wantPageNumber:     1,
				wantResultsPerPage: 10,
			},
			{
				name:               "status banned",
				path:               "/v1/dashboard/api/member-options?status=banned&page_number=1&results_per_page=10",
				wantStatus:         "banned",
				wantPageNumber:     1,
				wantResultsPerPage: 10,
			},
			{
				name:               "status pending",
				path:               "/v1/dashboard/api/member-options?status=pending&page_number=1&results_per_page=10",
				wantStatus:         "pending",
				wantPageNumber:     1,
				wantResultsPerPage: 10,
			},
			{
				name:               "max page_number and results_per_page",
				path:               "/v1/dashboard/api/member-options?page_number=100000&results_per_page=100",
				wantPageNumber:     100000,
				wantResultsPerPage: 100,
			},
		}

		for _, tc := range validCases {
			t.Run(tc.name, func(t *testing.T) {
				spy.reset()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, tc.path, nil)
				srv.ServeHTTP(rec, req)

				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.False(t, spy.getMemberCalled, "must not route to GetMember")
				require.True(t, spy.listOptionsCalled)
				require.NotNil(t, spy.lastListOptionsReq)
				require.Equal(t, tc.wantEmail, spy.lastListOptionsReq.GetEmail())
				require.Equal(t, tc.wantStatus, spy.lastListOptionsReq.GetStatus())
				require.Equal(t, tc.wantWorkspaceID, spy.lastListOptionsReq.GetWorkspaceId())
				require.Equal(t, tc.wantPageNumber, spy.lastListOptionsReq.GetPageNumber())
				require.Equal(t, tc.wantResultsPerPage, spy.lastListOptionsReq.GetResultsPerPage())
			})
		}
	})

	t.Run("ListMemberOptions rejects invalid parameters individually", func(t *testing.T) {
		invalidCases := []struct {
			name string
			path string
		}{
			{
				name: "invalid snake_case workspace_id",
				path: "/v1/dashboard/api/member-options?workspace_id=not-a-uuid&page_number=1&results_per_page=10",
			},
			{
				name: "invalid camelCase workspaceId",
				path: "/v1/dashboard/api/member-options?workspaceId=invalid&pageNumber=1&resultsPerPage=10",
			},
			{
				name: "invalid status",
				path: "/v1/dashboard/api/member-options?status=unknown&page_number=1&results_per_page=10",
			},
			{
				name: "page_number below 1",
				path: "/v1/dashboard/api/member-options?page_number=0&results_per_page=10",
			},
			{
				name: "page_number above 100000",
				path: "/v1/dashboard/api/member-options?page_number=100001&results_per_page=10",
			},
			{
				name: "results_per_page below 1",
				path: "/v1/dashboard/api/member-options?page_number=1&results_per_page=0",
			},
			{
				name: "results_per_page above 100",
				path: "/v1/dashboard/api/member-options?page_number=1&results_per_page=101",
			},
		}

		for _, tc := range invalidCases {
			t.Run(tc.name, func(t *testing.T) {
				spy.reset()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, tc.path, nil)
				srv.ServeHTTP(rec, req)

				require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
				require.False(t, spy.listOptionsCalled)
			})
		}
	})

	t.Run("ListMemberWorkspaces binds valid language values", func(t *testing.T) {
		validLanguages := []struct {
			name     string
			query    string
			wantLang string
		}{
			{name: "omitted language", query: "", wantLang: ""},
			{name: "empty language", query: "?language=", wantLang: ""},
			{name: "en", query: "?language=en", wantLang: "en"},
			{name: "ja", query: "?language=ja", wantLang: "ja"},
			{name: "zh", query: "?language=zh", wantLang: "zh"},
		}

		for _, tc := range validLanguages {
			t.Run(tc.name, func(t *testing.T) {
				spy.reset()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/members/"+validMemberID+"/workspaces"+tc.query, nil)
				srv.ServeHTTP(rec, req)

				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.False(t, spy.getMemberCalled, "must not route to GetMember")
				require.True(t, spy.listMemberWorkspacesCalled)
				require.Equal(t, validMemberID, spy.lastListWorkspacesReq.GetId())
				require.Equal(t, tc.wantLang, spy.lastListWorkspacesReq.GetLanguage())
			})
		}
	})

	t.Run("ListMemberWorkspaces rejects invalid parameters individually", func(t *testing.T) {
		invalidCases := []struct {
			name string
			path string
		}{
			{
				name: "invalid member id uuid",
				path: "/v1/dashboard/api/members/not-a-uuid/workspaces",
			},
			{
				name: "invalid language en-US",
				path: "/v1/dashboard/api/members/" + validMemberID + "/workspaces?language=en-US",
			},
			{
				name: "invalid language unknown",
				path: "/v1/dashboard/api/members/" + validMemberID + "/workspaces?language=fr",
			},
		}

		for _, tc := range invalidCases {
			t.Run(tc.name, func(t *testing.T) {
				spy.reset()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, tc.path, nil)
				srv.ServeHTTP(rec, req)

				require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
				require.False(t, spy.listMemberWorkspacesCalled)
			})
		}
	})

	t.Run("GetMember route does not conflict with new routes", func(t *testing.T) {
		spy.reset()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/members/"+validMemberID, nil)
		srv.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.True(t, spy.getMemberCalled)
		require.Equal(t, validMemberID, spy.lastGetMemberID)
	})
}

type contractMemberRepo struct {
	account.MemberRepo
	accounts map[string]*account.Account
	listFn   func(account.ListOption) ([]*account.Account, *account.Pagination, error)
}

func (r contractMemberRepo) FindByID(_ context.Context, id string) (*account.Account, error) {
	if acc, ok := r.accounts[id]; ok {
		return acc, nil
	}
	return nil, eeerrors.ErrorMemberNotFound
}

func (r contractMemberRepo) IsOwnerOfAnyWorkspace(context.Context, string) (bool, error) {
	return false, nil
}

func (r contractMemberRepo) ListAll(_ context.Context, op account.ListOption) ([]*account.Account, *account.Pagination, error) {
	return r.listFn(op)
}

type contractWorkspaceRepo struct {
	workspace.WorkspaceRepo
	byAccount map[string][]*account.AccountInWorkspace
}

func (r contractWorkspaceRepo) FindByAccountID(_ context.Context, id string) ([]*account.AccountInWorkspace, error) {
	return r.byAccount[id], nil
}

type contractRBACClient struct {
	rbacclient.MemberRoleClient
	listAccountRoles func(ctx context.Context, actorAccountID, targetAccountID string, tenantIDs []string, language string) (map[string][]*rbacclient.Role, error)
}

func (c contractRBACClient) ListAccountRolesByTenants(ctx context.Context, actorAccountID, targetAccountID string, tenantIDs []string, language string) (map[string][]*rbacclient.Role, error) {
	return c.listAccountRoles(ctx, actorAccountID, targetAccountID, tenantIDs, language)
}

func TestMemberContractHTTPIntegration(t *testing.T) {
	const (
		memberID   = "00000000-0000-0000-0000-000000000001"
		missingID  = "00000000-0000-0000-0000-000000000099"
		workspace1 = "11111111-1111-1111-1111-111111111111"
		workspace2 = "22222222-2222-2222-2222-222222222222"
	)

	logger := slog.New(slog.DiscardHandler)
	memberRepo := contractMemberRepo{
		accounts: map[string]*account.Account{
			memberID: {ID: memberID, Email: "alice@example.com", Name: "Alice", Status: "active"},
		},
		listFn: func(op account.ListOption) ([]*account.Account, *account.Pagination, error) {
			return []*account.Account{
					{ID: memberID, Email: "alice@example.com", Name: "Alice"},
				}, &account.Pagination{
					TotalCount:  1,
					CurrentPage: op.PageNumber,
					PerPage:     op.ResultPerPage,
					TotalPages:  1,
				}, nil
		},
	}
	wsRepo := contractWorkspaceRepo{
		byAccount: map[string][]*account.AccountInWorkspace{
			memberID: {
				{TenantID: workspace1, TenantName: "Alpha", Role: "admin"},
				{TenantID: workspace2, TenantName: "Beta", Role: "normal"},
			},
		},
	}

	var gotLang string
	var rbacErr error
	rbac := contractRBACClient{
		listAccountRoles: func(_ context.Context, _, _ string, _ []string, language string) (map[string][]*rbacclient.Role, error) {
			gotLang = language
			if rbacErr != nil {
				return nil, rbacErr
			}
			return map[string][]*rbacclient.Role{
				workspace1: {{Id: "r-1", Name: "Admin"}},
				workspace2: {},
			}, nil
		},
	}

	memberUsecase := biz.NewMemberUsecase(nil, nil, memberRepo, wsRepo, rbac, logger,
		&conf.Server{Dify: &conf.Server_Dify{Endpoint: "http://127.0.0.1:1"}, Enterprise: &conf.Server_Enterprise{}}, nil, nil, nil, nil)
	memberService := service.NewMemberService(memberUsecase, nil, nil, rbac, nil)

	srv := khttp.NewServer(khttp.Middleware(validate.Validator()))
	v1.RegisterEnterpriseMemberHTTPServer(srv, memberService)

	t.Run("ListMemberOptions returns 200 with accounts and pagination", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/member-options?pageNumber=1&resultsPerPage=10", nil)
		srv.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var reply v1.ListMemberOptionsReply
		require.NoError(t, protojson.Unmarshal(rec.Body.Bytes(), &reply))
		require.Len(t, reply.GetData(), 1)
		require.Equal(t, memberID, reply.GetData()[0].GetId())
		require.Equal(t, int32(1), reply.GetPagination().GetTotalCount())
	})

	t.Run("ListMemberWorkspaces returns 404 when member missing", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/members/"+missingID+"/workspaces", nil)
		srv.ServeHTTP(rec, req)

		require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	})

	t.Run("ListMemberWorkspaces RBAC uses locale cookie fallback and returns 200", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "true")
		rbacErr = nil
		gotLang = ""

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/members/"+memberID+"/workspaces", nil)
		req.Header.Set("Cookie", "locale=ja-JP")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
		req = req.WithContext(jwtctx.NewContext(req.Context(), &auth.EnterpriseClaims{UserID: "actor-1"}))
		srv.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, "ja", gotLang)

		var reply v1.ListMemberWorkspacesReply
		require.NoError(t, protojson.Unmarshal(rec.Body.Bytes(), &reply))
		require.True(t, reply.GetRbacEnabled())
		require.Len(t, reply.GetWorkspaces(), 2)
		require.Empty(t, reply.GetWorkspaces()[0].GetRole())
		require.Len(t, reply.GetWorkspaces()[0].GetRbacRoles(), 1)
		require.Empty(t, reply.GetWorkspaces()[1].GetRbacRoles())

		// Verify unbound rbacRoles serializes as JSON array []
		var raw struct {
			Workspaces []struct {
				RbacRoles json.RawMessage `json:"rbacRoles"`
			} `json:"workspaces"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &raw))
		require.Len(t, raw.Workspaces, 2)
		require.JSONEq(t, "[]", string(raw.Workspaces[1].RbacRoles))
	})

	t.Run("ListMemberWorkspaces sanitizes RBAC upstream failure into 502", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "true")
		rbacErr = fmt.Errorf("Post http://dify-enterprise-rbac-svc:8086/inner/api/rbac/accounts/rbac-roles: context deadline exceeded (%s)", time.Second)

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/dashboard/api/members/"+memberID+"/workspaces?language=zh", nil)
		req = req.WithContext(jwtctx.NewContext(req.Context(), &auth.EnterpriseClaims{UserID: "actor-1"}))
		srv.ServeHTTP(rec, req)

		require.Equal(t, http.StatusBadGateway, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "dify-enterprise-rbac-svc")
		require.NotContains(t, rec.Body.String(), "context deadline exceeded")
	})
}
