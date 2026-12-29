package biz

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/account"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/stretchr/testify/require"
)

type mockMemberListRepo struct {
	account.MemberRepo
	listAllFn  func(account.ListOption) ([]*account.Account, *account.Pagination, error)
	findByIDFn func(string) (*account.Account, error)
	isOwnerFn  func(string) (bool, error)
}

func (m *mockMemberListRepo) ListAll(_ context.Context, op account.ListOption) ([]*account.Account, *account.Pagination, error) {
	return m.listAllFn(op)
}

func (m *mockMemberListRepo) FindByID(_ context.Context, id string) (*account.Account, error) {
	return m.findByIDFn(id)
}

func (m *mockMemberListRepo) IsOwnerOfAnyWorkspace(_ context.Context, id string) (bool, error) {
	return m.isOwnerFn(id)
}

type mockMemberListWorkspaceRepo struct {
	workspace.WorkspaceRepo
	findByAccountIDFn  func(string) ([]*account.AccountInWorkspace, error)
	findByAccountIDsFn func([]string) (map[string]*workspace.AccountWorkspacesSummary, error)
	singleCalls        atomic.Int32
	batchCalls         atomic.Int32
}

func (m *mockMemberListWorkspaceRepo) FindByAccountID(_ context.Context, id string) ([]*account.AccountInWorkspace, error) {
	m.singleCalls.Add(1)
	return m.findByAccountIDFn(id)
}

func (m *mockMemberListWorkspaceRepo) FindByAccountIDs(_ context.Context, ids []string) (map[string]*workspace.AccountWorkspacesSummary, error) {
	m.batchCalls.Add(1)
	return m.findByAccountIDsFn(ids)
}

type mockBatchGroupJoinRepo struct {
	MemberGroupJoinRepo
	findAllByMemberIDsFn func([]string) (map[string][]*MemberGroup, error)
	batchCalls           atomic.Int32
}

func (m *mockBatchGroupJoinRepo) FindAllByMemberIDs(_ context.Context, memberIDs []string) (map[string][]*MemberGroup, error) {
	m.batchCalls.Add(1)
	return m.findAllByMemberIDsFn(memberIDs)
}

func newTestMemberUsecaseForList(memberRepo account.MemberRepo, wsRepo workspace.WorkspaceRepo) *MemberUsecase {
	logger := slog.New(slog.DiscardHandler)
	return NewMemberUsecase(nil, nil, memberRepo, wsRepo, nil, logger,
		&conf.Server{Dify: &conf.Server_Dify{Endpoint: "http://127.0.0.1:1"}, Enterprise: &conf.Server_Enterprise{}}, nil, nil, nil, nil)
}

func TestMemberUsecase_List_UsesSingleBatchWorkspaceQuery(t *testing.T) {
	memberRepo := &mockMemberListRepo{
		listAllFn: func(op account.ListOption) ([]*account.Account, *account.Pagination, error) {
			return []*account.Account{
				{ID: "acc-1", Email: "a@example.com"},
				{ID: "acc-2", Email: "b@example.com"},
			}, &account.Pagination{TotalCount: 2, PerPage: 10, CurrentPage: 1, TotalPages: 1}, nil
		},
	}
	wsRepo := &mockMemberListWorkspaceRepo{
		findByAccountIDsFn: func(ids []string) (map[string]*workspace.AccountWorkspacesSummary, error) {
			require.Equal(t, []string{"acc-1", "acc-2"}, ids)
			return map[string]*workspace.AccountWorkspacesSummary{
				"acc-1": {
					OwnsAnyWorkspace: true,
					Workspaces: []*account.AccountInWorkspace{
						{TenantID: "ws-1", TenantName: "Alpha", Role: "normal"},
					},
				},
				"acc-2": {
					OwnsAnyWorkspace: false,
					Workspaces:       []*account.AccountInWorkspace{},
				},
			}, nil
		},
	}

	uc := newTestMemberUsecaseForList(memberRepo, wsRepo)
	list, page, err := uc.List(context.Background(), account.NewListOption(pagination.PageOption{PageNumber: 1, ResultPerPage: 10}, nil))
	require.NoError(t, err)
	require.Equal(t, int32(2), page.TotalCount)
	require.Equal(t, int32(1), wsRepo.batchCalls.Load())
	require.Zero(t, wsRepo.singleCalls.Load())
	require.True(t, list.Items[0].OwnsAnyWorkspace)
	require.Len(t, list.Items[0].Workspaces, 1)
	require.False(t, list.Items[1].OwnsAnyWorkspace)
	require.Empty(t, list.Items[1].Workspaces)
}

func TestMemberUsecase_List_EmptySkipsWorkspaceQuery(t *testing.T) {
	memberRepo := &mockMemberListRepo{
		listAllFn: func(op account.ListOption) ([]*account.Account, *account.Pagination, error) {
			return []*account.Account{}, &account.Pagination{}, nil
		},
	}
	wsRepo := &mockMemberListWorkspaceRepo{}

	uc := newTestMemberUsecaseForList(memberRepo, wsRepo)
	list, _, err := uc.List(context.Background(), account.NewListOption(pagination.PageOption{PageNumber: 1, ResultPerPage: 10}, nil))
	require.NoError(t, err)
	require.Empty(t, list.Items)
	require.Zero(t, wsRepo.batchCalls.Load())
	require.Zero(t, wsRepo.singleCalls.Load())
}

func TestMemberUsecase_ListOptions_ForcesDeterministicOrderAndSkipsWorkspaces(t *testing.T) {
	var gotOp account.ListOption
	memberRepo := &mockMemberListRepo{
		listAllFn: func(op account.ListOption) ([]*account.Account, *account.Pagination, error) {
			gotOp = op
			return []*account.Account{{ID: "acc-1", Email: "a@example.com"}}, &account.Pagination{TotalCount: 1, CurrentPage: 1, PerPage: 10, TotalPages: 1}, nil
		},
	}
	wsRepo := &mockMemberListWorkspaceRepo{}

	uc := newTestMemberUsecaseForList(memberRepo, wsRepo)
	list, _, err := uc.ListOptions(context.Background(), account.NewListOption(pagination.PageOption{PageNumber: 1, ResultPerPage: 10, Reverse: true}, nil))
	require.NoError(t, err)
	require.False(t, gotOp.Reverse)
	require.Len(t, list.Items, 1)
	require.Zero(t, wsRepo.batchCalls.Load())
	require.Zero(t, wsRepo.singleCalls.Load())
}

func TestMemberUsecase_Get_PopulatesOwnsAnyWorkspace(t *testing.T) {
	memberRepo := &mockMemberListRepo{
		findByIDFn: func(id string) (*account.Account, error) {
			return &account.Account{ID: id, Email: "owner@example.com"}, nil
		},
		isOwnerFn: func(id string) (bool, error) {
			require.Equal(t, "acc-1", id)
			return true, nil
		},
	}

	uc := newTestMemberUsecaseForList(memberRepo, &mockMemberListWorkspaceRepo{})
	acc, err := uc.Get(context.Background(), "acc-1")
	require.NoError(t, err)
	require.True(t, acc.OwnsAnyWorkspace)
}

func TestWebAppUsecase_BatchGetMemberJoinedGroups(t *testing.T) {
	const upperID = "00000000-0000-0000-0000-0000000000AA"
	const lowerID = "00000000-0000-0000-0000-0000000000aa"
	groupRepo := &mockBatchGroupJoinRepo{
		findAllByMemberIDsFn: func(memberIDs []string) (map[string][]*MemberGroup, error) {
			require.Equal(t, []string{upperID, "acc-2"}, memberIDs)
			return map[string][]*MemberGroup{
				lowerID: {{ID: "g-1", Name: "Core"}},
				"acc-2": {},
			}, nil
		},
	}
	wuc := NewWebAppUsecase(slog.New(slog.DiscardHandler), nil, nil, nil, nil, nil, nil, nil, groupRepo, nil, nil)

	empty, err := wuc.BatchGetMemberJoinedGroups(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, empty)
	require.Zero(t, groupRepo.batchCalls.Load())

	groups, err := wuc.BatchGetMemberJoinedGroups(context.Background(), []string{upperID, "acc-2"})
	require.NoError(t, err)
	require.Equal(t, int32(1), groupRepo.batchCalls.Load())
	require.Len(t, groups[upperID], 1)
	require.Equal(t, "Core", groups[upperID][0].Name)
	require.Empty(t, groups["acc-2"])
}
