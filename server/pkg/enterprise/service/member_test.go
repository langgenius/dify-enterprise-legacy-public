package service

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	jwtctx "github.com/go-kratos/kratos/contrib/middleware/jwt/v3"
	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	eeerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/stretchr/testify/require"
)

type stubMemberRepo struct {
	account.MemberRepo
	listAllFn       func(account.ListOption) ([]*account.Account, *account.Pagination, error)
	findByIDFn      func(string) (*account.Account, error)
	isOwnerOfAnyFn  func(string) (bool, error)
	listAllCalls    atomic.Int32
	isOwnerAnyCalls atomic.Int32
}

func (r *stubMemberRepo) ListAll(_ context.Context, op account.ListOption) ([]*account.Account, *account.Pagination, error) {
	r.listAllCalls.Add(1)
	return r.listAllFn(op)
}

func (r *stubMemberRepo) FindByID(_ context.Context, id string) (*account.Account, error) {
	return r.findByIDFn(id)
}

func (r *stubMemberRepo) IsOwnerOfAnyWorkspace(_ context.Context, id string) (bool, error) {
	r.isOwnerAnyCalls.Add(1)
	if r.isOwnerOfAnyFn != nil {
		return r.isOwnerOfAnyFn(id)
	}
	return false, nil
}

type stubWorkspaceRepo struct {
	workspace.WorkspaceRepo
	findByAccountIDFn  func(string) ([]*account.AccountInWorkspace, error)
	findByAccountIDsFn func([]string) (map[string]*workspace.AccountWorkspacesSummary, error)
	singleCalls        atomic.Int32
	batchCalls         atomic.Int32
}

func (r *stubWorkspaceRepo) FindByAccountID(_ context.Context, accountID string) ([]*account.AccountInWorkspace, error) {
	r.singleCalls.Add(1)
	return r.findByAccountIDFn(accountID)
}

func (r *stubWorkspaceRepo) FindByAccountIDs(_ context.Context, accountIDs []string) (map[string]*workspace.AccountWorkspacesSummary, error) {
	r.batchCalls.Add(1)
	return r.findByAccountIDsFn(accountIDs)
}

type stubGroupJoinRepo struct {
	biz.MemberGroupJoinRepo
	findAllByMemberIDsFn func([]string) (map[string][]*biz.MemberGroup, error)
	batchCalls           atomic.Int32
	listCalls            atomic.Int32
}

func (r *stubGroupJoinRepo) List(context.Context, *biz.MemberGroupJoinSelector, int, int) ([]*biz.MemberGroupJoin, error) {
	r.listCalls.Add(1)
	return nil, errors.New("unexpected N+1 group List call")
}

func (r *stubGroupJoinRepo) FindAllByMemberIDs(_ context.Context, memberIDs []string) (map[string][]*biz.MemberGroup, error) {
	r.batchCalls.Add(1)
	return r.findAllByMemberIDsFn(memberIDs)
}

type stubHumanInput struct {
	humaninput.ControlPlane
	batchGetFn func([]string) (*humaninput.MemberIMContactsResponse, error)
	calls      atomic.Int32
}

func (s *stubHumanInput) BatchGetMemberIMContacts(_ context.Context, accountIDs []string) (*humaninput.MemberIMContactsResponse, error) {
	s.calls.Add(1)
	return s.batchGetFn(accountIDs)
}

type stubRBACClient struct {
	rbacclient.MemberRoleClient
	listAccountRolesFn func(actorID, targetID string, tenantIDs []string, language string) (map[string][]*rbacclient.Role, error)
	batchCalls         atomic.Int32
	accountRoleCalls   atomic.Int32
}

func (c *stubRBACClient) BatchListMemberRoles(context.Context, string, string, []string) (map[string][]*rbacclient.Role, error) {
	c.batchCalls.Add(1)
	return nil, errors.New("unexpected BatchListMemberRoles fan-out call")
}

func (c *stubRBACClient) ListAccountRolesByTenants(_ context.Context, actorID, targetID string, tenantIDs []string, language string) (map[string][]*rbacclient.Role, error) {
	c.accountRoleCalls.Add(1)
	return c.listAccountRolesFn(actorID, targetID, tenantIDs, language)
}

type mockHeader http.Header

func (h mockHeader) Get(key string) string      { return http.Header(h).Get(key) }
func (h mockHeader) Set(key, value string)      { http.Header(h).Set(key, value) }
func (h mockHeader) Add(key, value string)      { http.Header(h).Add(key, value) }
func (h mockHeader) Keys() []string             { return nil }
func (h mockHeader) Values(key string) []string { return http.Header(h).Values(key) }

type mockTransporter struct {
	header http.Header
}

func (m mockTransporter) Kind() transport.Kind            { return transport.KindHTTP }
func (m mockTransporter) Endpoint() string                { return "" }
func (m mockTransporter) Operation() string               { return v1.OperationEnterpriseMemberListMemberWorkspaces }
func (m mockTransporter) RequestHeader() transport.Header { return mockHeader(m.header) }
func (m mockTransporter) ReplyHeader() transport.Header   { return mockHeader(http.Header{}) }

func newTestMemberService(memberRepo account.MemberRepo, wsRepo workspace.WorkspaceRepo, groupRepo biz.MemberGroupJoinRepo, rbac rbacclient.MemberRoleClient, hi humaninput.ControlPlane) *MemberService {
	logger := slog.New(slog.DiscardHandler)
	cfg := &conf.Server{
		Dify:       &conf.Server_Dify{Endpoint: "http://127.0.0.1:1"},
		Enterprise: &conf.Server_Enterprise{},
	}
	uc := biz.NewMemberUsecase(nil, nil, memberRepo, wsRepo, rbac, logger, cfg, nil, nil, nil, nil)
	var wuc *biz.WebAppUsecase
	if groupRepo != nil {
		wuc = biz.NewWebAppUsecase(logger, nil, nil, memberRepo, nil, nil, nil, nil, groupRepo, nil, nil)
	}
	return &MemberService{
		uc:         uc,
		wuc:        wuc,
		rbac:       rbac,
		humanInput: hi,
	}
}

func TestMemberService_ListMembers_NoRBACNoNPlusOneAndOwnsAnyWorkspace(t *testing.T) {
	t.Setenv("RBAC_ENABLED", "true")

	const (
		acc1 = "00000000-0000-0000-0000-000000000001"
		acc2 = "00000000-0000-0000-0000-000000000002"
	)

	memberRepo := &stubMemberRepo{
		listAllFn: func(op account.ListOption) ([]*account.Account, *account.Pagination, error) {
			return []*account.Account{
					{ID: acc1, Email: "owner@example.com", Name: "Owner", Status: "active", CreatedAt: time.Now()},
					{ID: acc2, Email: "member@example.com", Name: "Member", Status: "active", CreatedAt: time.Now()},
				}, &account.Pagination{
					TotalCount:  2,
					PerPage:     10,
					CurrentPage: 1,
					TotalPages:  1,
				}, nil
		},
	}
	wsRepo := &stubWorkspaceRepo{
		findByAccountIDsFn: func(ids []string) (map[string]*workspace.AccountWorkspacesSummary, error) {
			require.Equal(t, []string{acc1, acc2}, ids)
			return map[string]*workspace.AccountWorkspacesSummary{
				// acc1 owns an archived workspace (not in normal Workspaces list) -> OwnsAnyWorkspace=true
				acc1: {
					OwnsAnyWorkspace: true,
					Workspaces: []*account.AccountInWorkspace{
						{TenantID: "ws-a", TenantName: "Alpha", Role: "normal"},
						{TenantID: "ws-b", TenantName: "Beta", Role: "admin"},
					},
				},
				acc2: {
					OwnsAnyWorkspace: false,
					Workspaces: []*account.AccountInWorkspace{
						{TenantID: "ws-a", TenantName: "Alpha", Role: "normal"},
					},
				},
			}, nil
		},
	}
	groupRepo := &stubGroupJoinRepo{
		findAllByMemberIDsFn: func(ids []string) (map[string][]*biz.MemberGroup, error) {
			require.Equal(t, []string{acc1, acc2}, ids)
			return map[string][]*biz.MemberGroup{
				acc1: {{ID: "grp-1", Name: "Engineering"}},
				acc2: {},
			}, nil
		},
	}
	rbac := &stubRBACClient{}
	hi := &stubHumanInput{
		batchGetFn: func(ids []string) (*humaninput.MemberIMContactsResponse, error) {
			return &humaninput.MemberIMContactsResponse{
				ContactsByAccountID: map[string]humaninput.MemberIMContact{
					acc1: {ContactID: "c1", Bindings: []humaninput.Binding{}},
					acc2: {ContactID: "c2", Bindings: []humaninput.Binding{}},
				},
			}, nil
		},
	}

	svc := newTestMemberService(memberRepo, wsRepo, groupRepo, rbac, hi)
	reply, err := svc.ListMembers(context.Background(), &v1.ListMembersReq{
		PageNumber:     1,
		ResultsPerPage: 10,
	})
	require.NoError(t, err)
	require.Len(t, reply.GetData(), 2)

	// Zero RBAC calls, single batch workspace call, single batch group call
	require.Zero(t, rbac.batchCalls.Load())
	require.Zero(t, rbac.accountRoleCalls.Load())
	require.Zero(t, wsRepo.singleCalls.Load())
	require.Equal(t, int32(1), wsRepo.batchCalls.Load())
	require.Zero(t, groupRepo.listCalls.Load())
	require.Equal(t, int32(1), groupRepo.batchCalls.Load())

	require.True(t, reply.GetData()[0].GetOwnsAnyWorkspace())
	require.Len(t, reply.GetData()[0].GetWorkspaces(), 2)
	require.Equal(t, "Alpha", reply.GetData()[0].GetWorkspaces()[0].GetWorkspaceName())
	require.Equal(t, "Beta", reply.GetData()[0].GetWorkspaces()[1].GetWorkspaceName())
	require.Len(t, reply.GetData()[0].GetGroups(), 1)
	require.Equal(t, "Engineering", reply.GetData()[0].GetGroups()[0].GetName())

	require.False(t, reply.GetData()[1].GetOwnsAnyWorkspace())
	require.Empty(t, reply.GetData()[1].GetGroups())
}

func TestMemberService_GetMember_PopulatesOwnsAnyWorkspace(t *testing.T) {
	const accID = "00000000-0000-0000-0000-000000000001"
	memberRepo := &stubMemberRepo{
		findByIDFn: func(id string) (*account.Account, error) {
			return &account.Account{ID: id, Email: "owner@example.com", Name: "Owner", Status: "active"}, nil
		},
		isOwnerOfAnyFn: func(id string) (bool, error) {
			require.Equal(t, accID, id)
			return true, nil
		},
	}
	svc := newTestMemberService(memberRepo, nil, nil, nil, nil)
	reply, err := svc.GetMember(context.Background(), &v1.GetMemberReq{Id: accID})
	require.NoError(t, err)
	require.True(t, reply.GetAccount().GetOwnsAnyWorkspace())
	require.Equal(t, int32(1), memberRepo.isOwnerAnyCalls.Load())
}

func TestMemberService_ListMemberOptions_LightweightNoFanOut(t *testing.T) {
	t.Setenv("RBAC_ENABLED", "true")
	var gotOp account.ListOption
	memberRepo := &stubMemberRepo{
		listAllFn: func(op account.ListOption) ([]*account.Account, *account.Pagination, error) {
			gotOp = op
			return []*account.Account{
					{ID: "acc-1", Email: "a@example.com", Name: "Alice"},
					{ID: "acc-2", Email: "b@example.com", Name: "Bob"},
				}, &account.Pagination{
					TotalCount:  2,
					PerPage:     20,
					CurrentPage: 1,
					TotalPages:  1,
				}, nil
		},
	}
	wsRepo := &stubWorkspaceRepo{}
	groupRepo := &stubGroupJoinRepo{}
	rbac := &stubRBACClient{}
	hi := &stubHumanInput{}

	svc := newTestMemberService(memberRepo, wsRepo, groupRepo, rbac, hi)
	reply, err := svc.ListMemberOptions(context.Background(), &v1.ListMemberOptionsReq{
		Email:          "example.com",
		Status:         "active",
		WorkspaceId:    "11111111-1111-1111-1111-111111111111",
		PageNumber:     1,
		ResultsPerPage: 20,
	})
	require.NoError(t, err)
	require.False(t, gotOp.Reverse)
	require.Equal(t, "example.com", gotOp.Selector.Email)
	require.Equal(t, "active", gotOp.Selector.Status)
	require.Equal(t, "11111111-1111-1111-1111-111111111111", gotOp.Selector.WorkspaceID)

	require.Len(t, reply.GetData(), 2)
	require.Equal(t, "acc-1", reply.GetData()[0].GetId())
	require.Equal(t, "Bob", reply.GetData()[1].GetName())
	require.Equal(t, int32(2), reply.GetPagination().GetTotalCount())

	// Zero workspace, group, IM, or RBAC calls
	require.Zero(t, wsRepo.singleCalls.Load())
	require.Zero(t, wsRepo.batchCalls.Load())
	require.Zero(t, groupRepo.listCalls.Load())
	require.Zero(t, groupRepo.batchCalls.Load())
	require.Zero(t, hi.calls.Load())
	require.Zero(t, rbac.batchCalls.Load())
	require.Zero(t, rbac.accountRoleCalls.Load())
}

func TestMemberService_ListMemberWorkspaces(t *testing.T) {
	const (
		memberID = "00000000-0000-0000-0000-000000000001"
		actorID  = "00000000-0000-0000-0000-000000000009"
		ws1      = "11111111-1111-1111-1111-111111111111"
		ws2      = "22222222-2222-2222-2222-222222222222"
	)

	authCtx := func(headers http.Header) context.Context {
		ctx := jwtctx.NewContext(context.Background(), &auth.EnterpriseClaims{UserID: actorID})
		if headers != nil {
			ctx = transport.NewServerContext(ctx, mockTransporter{header: headers})
		}
		return ctx
	}

	t.Run("returns 404 when member does not exist", func(t *testing.T) {
		memberRepo := &stubMemberRepo{
			findByIDFn: func(string) (*account.Account, error) {
				return nil, eeerrors.ErrorMemberNotFound
			},
		}
		svc := newTestMemberService(memberRepo, &stubWorkspaceRepo{}, nil, &stubRBACClient{}, nil)
		_, err := svc.ListMemberWorkspaces(context.Background(), &v1.ListMemberWorkspacesReq{Id: memberID})
		require.Error(t, err)
		require.Equal(t, http.StatusNotFound, kratosErrors.Code(err))
	})

	t.Run("non-RBAC returns legacy roles and skips RBAC client", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "false")
		memberRepo := &stubMemberRepo{
			findByIDFn: func(id string) (*account.Account, error) {
				return &account.Account{ID: id}, nil
			},
		}
		wsRepo := &stubWorkspaceRepo{
			findByAccountIDFn: func(string) ([]*account.AccountInWorkspace, error) {
				return []*account.AccountInWorkspace{
					{TenantID: ws1, TenantName: "Alpha", Role: "owner"},
					{TenantID: ws2, TenantName: "Beta", Role: "editor"},
				}, nil
			},
		}
		rbac := &stubRBACClient{}
		svc := newTestMemberService(memberRepo, wsRepo, nil, rbac, nil)

		reply, err := svc.ListMemberWorkspaces(context.Background(), &v1.ListMemberWorkspacesReq{Id: memberID})
		require.NoError(t, err)
		require.Equal(t, memberID, reply.GetAccountId())
		require.False(t, reply.GetRbacEnabled())
		require.Len(t, reply.GetWorkspaces(), 2)
		require.Equal(t, "owner", reply.GetWorkspaces()[0].GetRole())
		require.Empty(t, reply.GetWorkspaces()[0].GetRbacRoles())
		require.Equal(t, "editor", reply.GetWorkspaces()[1].GetRole())
		require.Zero(t, rbac.accountRoleCalls.Load())
		require.Zero(t, memberRepo.isOwnerAnyCalls.Load(), "ListMemberWorkspaces must not run extra IsOwnerOfAnyWorkspace query")
	})

	t.Run("returns sanitized 500 on unexpected member lookup DB error", func(t *testing.T) {
		memberRepo := &stubMemberRepo{
			findByIDFn: func(string) (*account.Account, error) {
				return nil, errors.New("pq: password authentication failed for user dify")
			},
		}
		svc := newTestMemberService(memberRepo, &stubWorkspaceRepo{}, nil, &stubRBACClient{}, nil)
		_, err := svc.ListMemberWorkspaces(context.Background(), &v1.ListMemberWorkspacesReq{Id: memberID})
		require.Error(t, err)
		require.Equal(t, http.StatusInternalServerError, kratosErrors.Code(err))
		require.NotContains(t, err.Error(), "password authentication")
	})

	t.Run("returns sanitized 500 on unexpected workspace lookup DB error", func(t *testing.T) {
		memberRepo := &stubMemberRepo{
			findByIDFn: func(id string) (*account.Account, error) {
				return &account.Account{ID: id}, nil
			},
		}
		wsRepo := &stubWorkspaceRepo{
			findByAccountIDFn: func(string) ([]*account.AccountInWorkspace, error) {
				return nil, errors.New("sql: connection pool exhausted")
			},
		}
		svc := newTestMemberService(memberRepo, wsRepo, nil, &stubRBACClient{}, nil)
		_, err := svc.ListMemberWorkspaces(context.Background(), &v1.ListMemberWorkspacesReq{Id: memberID})
		require.Error(t, err)
		require.Equal(t, http.StatusInternalServerError, kratosErrors.Code(err))
		require.NotContains(t, err.Error(), "connection pool")
	})

	t.Run("RBAC enabled with zero workspaces skips RBAC call", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "true")
		memberRepo := &stubMemberRepo{
			findByIDFn: func(id string) (*account.Account, error) {
				return &account.Account{ID: id}, nil
			},
		}
		wsRepo := &stubWorkspaceRepo{
			findByAccountIDFn: func(string) ([]*account.AccountInWorkspace, error) {
				return []*account.AccountInWorkspace{}, nil
			},
		}
		rbac := &stubRBACClient{}
		svc := newTestMemberService(memberRepo, wsRepo, nil, rbac, nil)

		reply, err := svc.ListMemberWorkspaces(context.Background(), &v1.ListMemberWorkspacesReq{Id: memberID})
		require.NoError(t, err)
		require.True(t, reply.GetRbacEnabled())
		require.Empty(t, reply.GetWorkspaces())
		require.Zero(t, rbac.accountRoleCalls.Load())
	})

	t.Run("RBAC enabled projects multiple roles, empty bindings, and explicit language", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "true")
		memberRepo := &stubMemberRepo{
			findByIDFn: func(id string) (*account.Account, error) {
				return &account.Account{ID: id}, nil
			},
		}
		wsRepo := &stubWorkspaceRepo{
			findByAccountIDFn: func(string) ([]*account.AccountInWorkspace, error) {
				return []*account.AccountInWorkspace{
					{TenantID: ws1, TenantName: "Alpha", Role: "owner"},
					{TenantID: ws2, TenantName: "Beta", Role: "normal"},
				}, nil
			},
		}

		var gotActor, gotTarget, gotLang string
		var gotTenants []string
		rbac := &stubRBACClient{
			listAccountRolesFn: func(aID, tID string, tenantIDs []string, language string) (map[string][]*rbacclient.Role, error) {
				gotActor = aID
				gotTarget = tID
				gotTenants = tenantIDs
				gotLang = language
				return map[string][]*rbacclient.Role{
					ws1: {
						{Id: "role-1", Name: "Owner", Description: "full"},
						{Id: "role-2", Name: "Auditor"},
					},
					ws2: {},
				}, nil
			},
		}
		svc := newTestMemberService(memberRepo, wsRepo, nil, rbac, nil)

		headers := http.Header{
			"Cookie":          []string{"locale=ja-JP"},
			"Accept-Language": []string{"en-US"},
		}
		reply, err := svc.ListMemberWorkspaces(authCtx(headers), &v1.ListMemberWorkspacesReq{
			Id:       memberID,
			Language: "zh",
		})
		require.NoError(t, err)
		require.Equal(t, actorID, gotActor)
		require.Equal(t, memberID, gotTarget)
		require.Equal(t, []string{ws1, ws2}, gotTenants)
		require.Equal(t, "zh", gotLang)

		require.True(t, reply.GetRbacEnabled())
		require.Len(t, reply.GetWorkspaces(), 2)
		require.Empty(t, reply.GetWorkspaces()[0].GetRole())
		require.Equal(t, []*v1.MemberWorkspaceRole{
			{Id: "role-1", Name: "Owner"},
			{Id: "role-2", Name: "Auditor"},
		}, reply.GetWorkspaces()[0].GetRbacRoles())
		require.Empty(t, reply.GetWorkspaces()[1].GetRole())
		require.NotNil(t, reply.GetWorkspaces()[1].GetRbacRoles())
		require.Empty(t, reply.GetWorkspaces()[1].GetRbacRoles())
	})

	t.Run("RBAC language fallback from locale cookie and Accept-Language", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "true")
		cases := []struct {
			name     string
			headers  http.Header
			wantLang string
		}{
			{
				name:     "locale cookie zh-Hans wins over Accept-Language",
				headers:  http.Header{"Cookie": []string{"other=1; locale=zh-Hans"}, "Accept-Language": []string{"en-US"}},
				wantLang: "zh",
			},
			{
				name:     "Accept-Language picks highest quality supported tag",
				headers:  http.Header{"Accept-Language": []string{"fr-FR, zh-CN;q=0.9, en-US;q=0.8"}},
				wantLang: "zh",
			},
			{
				name:     "Accept-Language ignores q=0",
				headers:  http.Header{"Accept-Language": []string{"ja-JP;q=0, en-US;q=0.5"}},
				wantLang: "en",
			},
			{
				name:     "unsupported languages fall back to empty",
				headers:  http.Header{"Accept-Language": []string{"de-DE, fr-FR;q=0.8"}},
				wantLang: "",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var gotLang string
				memberRepo := &stubMemberRepo{findByIDFn: func(id string) (*account.Account, error) { return &account.Account{ID: id}, nil }}
				wsRepo := &stubWorkspaceRepo{findByAccountIDFn: func(string) ([]*account.AccountInWorkspace, error) {
					return []*account.AccountInWorkspace{{TenantID: ws1, TenantName: "Alpha"}}, nil
				}}
				rbac := &stubRBACClient{
					listAccountRolesFn: func(_, _ string, _ []string, language string) (map[string][]*rbacclient.Role, error) {
						gotLang = language
						return map[string][]*rbacclient.Role{ws1: {}}, nil
					},
				}
				svc := newTestMemberService(memberRepo, wsRepo, nil, rbac, nil)
				_, err := svc.ListMemberWorkspaces(authCtx(tc.headers), &v1.ListMemberWorkspacesReq{Id: memberID})
				require.NoError(t, err)
				require.Equal(t, tc.wantLang, gotLang)
			})
		}
	})

	t.Run("RBAC downstream error returns sanitized 502 Bad Gateway", func(t *testing.T) {
		t.Setenv("RBAC_ENABLED", "true")
		memberRepo := &stubMemberRepo{findByIDFn: func(id string) (*account.Account, error) { return &account.Account{ID: id}, nil }}
		wsRepo := &stubWorkspaceRepo{findByAccountIDFn: func(string) ([]*account.AccountInWorkspace, error) {
			return []*account.AccountInWorkspace{{TenantID: ws1, TenantName: "Alpha"}}, nil
		}}
		rbac := &stubRBACClient{
			listAccountRolesFn: func(_, _ string, _ []string, _ string) (map[string][]*rbacclient.Role, error) {
				return nil, errors.New("Post http://dify-enterprise-rbac-svc:8086/inner/api/rbac/accounts/rbac-roles: dial tcp refused")
			},
		}
		svc := newTestMemberService(memberRepo, wsRepo, nil, rbac, nil)

		_, err := svc.ListMemberWorkspaces(authCtx(nil), &v1.ListMemberWorkspacesReq{Id: memberID, Language: "en"})
		require.Error(t, err)
		require.Equal(t, http.StatusBadGateway, kratosErrors.Code(err))
		require.NotContains(t, err.Error(), "dify-enterprise-rbac-svc")
		require.NotContains(t, err.Error(), "dial tcp")
	})
}
