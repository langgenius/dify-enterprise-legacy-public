package biz

import (
	"context"
	stdErrors "errors"
	"io"
	"log/slog"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/account"
	pkgdata "github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/predicate"
	"github.com/langgenius/dify-enterprise/pkg/difyclient"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/gen"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/humaninput"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/ptr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func workspaceMemberKey(workspaceID, memberID string) string {
	return workspaceID + "::" + memberID
}

type mockAdminWorkspaceMemberRepo struct {
	members map[string]*AdminWorkspaceMember
	tx      pkgdata.Transaction

	transferOwnershipFn func(_ context.Context, workspaceID, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error)
	state               *mockAdminWorkspaceMemberRepoState
}

type transferOwnershipCall struct {
	workspaceID string
	fromID      string
	toID        string
	fromNewRole string
}

type mockAdminWorkspaceMemberRepoState struct {
	transferOwnershipCalls []transferOwnershipCall
}

type noopTx struct{}

func (n *noopTx) Commit() error {
	return nil
}

func (n *noopTx) Rollback() error {
	return nil
}

func (m *mockAdminWorkspaceMemberRepo) Begin(_ context.Context) (pkgdata.TransactionalRepository[AdminWorkspaceMemberRepo], error) {
	state := m.ensureState()
	return &mockAdminWorkspaceMemberRepo{
		members:             m.members,
		tx:                  &noopTx{},
		transferOwnershipFn: m.transferOwnershipFn,
		state:               state,
	}, nil
}

func (m *mockAdminWorkspaceMemberRepo) GetTx() pkgdata.Transaction {
	return m.tx
}

func (m *mockAdminWorkspaceMemberRepo) Unwrap() AdminWorkspaceMemberRepo {
	return m
}

func (m *mockAdminWorkspaceMemberRepo) ensureState() *mockAdminWorkspaceMemberRepoState {
	if m.state == nil {
		m.state = &mockAdminWorkspaceMemberRepoState{}
	}
	return m.state
}

func (m *mockAdminWorkspaceMemberRepo) transferOwnershipCallCount() int {
	return len(m.ensureState().transferOwnershipCalls)
}

func (m *mockAdminWorkspaceMemberRepo) transferOwnershipLastCall() (transferOwnershipCall, bool) {
	calls := m.ensureState().transferOwnershipCalls
	if len(calls) == 0 {
		return transferOwnershipCall{}, false
	}
	return calls[len(calls)-1], true
}

func (m *mockAdminWorkspaceMemberRepo) FindByID(_ context.Context, req *AdminWorkspaceMember) (*AdminWorkspaceMember, error) {
	return m.FindByWorkspaceIDAndMemberID(context.Background(), req.WorkspaceID, req.MemberID)
}

func (m *mockAdminWorkspaceMemberRepo) FindByWorkspaceIDAndMemberID(_ context.Context, workspaceID string, memberID string) (*AdminWorkspaceMember, error) {
	member, ok := m.members[workspaceMemberKey(workspaceID, memberID)]
	if !ok {
		return nil, eerrors.ErrorWorkspaceMemberNotFound
	}
	copied := *member
	return &copied, nil
}

func (m *mockAdminWorkspaceMemberRepo) ListAll(_ context.Context, _ ListOption) (*AdminWorkspaceMemberList, error) {
	return &AdminWorkspaceMemberList{}, nil
}

func (m *mockAdminWorkspaceMemberRepo) UpdateRole(_ context.Context, req *AdminWorkspaceMember, role string) (*AdminWorkspaceMember, error) {
	key := workspaceMemberKey(req.WorkspaceID, req.MemberID)
	current := m.members[key]
	if current == nil || current.JoinID != req.JoinID || current.WorkspaceRole != req.WorkspaceRole {
		return nil, eerrors.ErrorWorkspaceMemberRoleConflict
	}
	updated := *current
	updated.WorkspaceRole = role
	m.members[key] = &updated
	result := updated
	return &result, nil
}

func (m *mockAdminWorkspaceMemberRepo) TransferOwnership(ctx context.Context, workspaceID, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error) {
	state := m.ensureState()
	state.transferOwnershipCalls = append(state.transferOwnershipCalls, transferOwnershipCall{
		workspaceID: workspaceID,
		fromID:      fromMemberID,
		toID:        toMemberID,
		fromNewRole: fromNewRole,
	})
	if m.transferOwnershipFn != nil {
		return m.transferOwnershipFn(ctx, workspaceID, fromMemberID, toMemberID, fromNewRole)
	}
	return nil, stdErrors.New("transfer ownership mock behavior not configured")
}

func (m *mockAdminWorkspaceMemberRepo) Delete(_ context.Context, _ *AdminWorkspaceMember) error {
	return nil
}

func (m *mockAdminWorkspaceMemberRepo) DeleteNonOwner(_ context.Context, _, _ string) error {
	return nil
}

func (m *mockAdminWorkspaceMemberRepo) Add(_ context.Context, req *AdminWorkspaceMember) (*AdminWorkspaceMember, error) {
	copied := *req
	m.members[workspaceMemberKey(req.WorkspaceID, req.MemberID)] = &copied
	return &copied, nil
}

func (m *mockAdminWorkspaceMemberRepo) DeleteByWorkspaceID(_ context.Context, _ string) error {
	return nil
}

func (m *mockAdminWorkspaceMemberRepo) DeleteByMemberID(_ context.Context, _ string) error {
	return nil
}

func (m *mockAdminWorkspaceMemberRepo) ListByWorkspaceID(_ context.Context, workspaceID string) ([]*AdminWorkspaceMember, error) {
	var items []*AdminWorkspaceMember
	for _, member := range m.members {
		if member.WorkspaceID == workspaceID {
			copied := *member
			items = append(items, &copied)
		}
	}
	return items, nil
}

func (m *mockAdminWorkspaceMemberRepo) ListByMemberID(_ context.Context, memberID string) ([]*AdminWorkspaceMember, error) {
	var items []*AdminWorkspaceMember
	for _, member := range m.members {
		if member.MemberID == memberID {
			copied := *member
			items = append(items, &copied)
		}
	}
	return items, nil
}

func (m *mockAdminWorkspaceMemberRepo) CountMemberByWorkspaceID(_ context.Context, workspaceID string) (int, error) {
	count := 0
	for _, member := range m.members {
		if member.WorkspaceID == workspaceID {
			count++
		}
	}
	return count, nil
}

type mockAdminWorkspaceRepo struct {
	workspaceExists map[string]bool
}

func (m *mockAdminWorkspaceRepo) FindByID(_ context.Context, id string) (*AdminWorkspace, error) {
	if !m.workspaceExists[id] {
		return nil, eerrors.ErrorWorkspaceNotFound
	}
	return &AdminWorkspace{ID: id, Name: "ws"}, nil
}

func (m *mockAdminWorkspaceRepo) FindByName(_ context.Context, _ string) (*AdminWorkspace, error) {
	return nil, eerrors.ErrorWorkspaceNotFound
}

func (m *mockAdminWorkspaceRepo) ListAll(_ context.Context, _ ListOption) ([]*AdminWorkspace, int32, error) {
	return nil, 0, nil
}

func (m *mockAdminWorkspaceRepo) Update(_ context.Context, w *AdminWorkspace) (*AdminWorkspace, error) {
	return w, nil
}

func (m *mockAdminWorkspaceRepo) Delete(_ context.Context, _ string) error {
	return nil
}

func (m *mockAdminWorkspaceRepo) CountAll(_ context.Context) (int, error) {
	return 0, nil
}

type mockAdminMemberRepo struct {
	members map[string]*AdminMember
}

func (m *mockAdminMemberRepo) FindByID(_ context.Context, id string) (*AdminMember, error) {
	member, ok := m.members[id]
	if !ok {
		return nil, eerrors.ErrorMemberNotFound
	}
	copied := *member
	return &copied, nil
}

func (m *mockAdminMemberRepo) ListAll(_ context.Context, _ ListOption) (items []*AdminMember, total int32, err error) {
	return nil, 0, nil
}

func (m *mockAdminMemberRepo) ListFilter(_ context.Context, _ []predicate.DifyAccount, _, _ int) ([]*AdminMember, int, error) {
	return nil, 0, nil
}

func (m *mockAdminMemberRepo) Update(_ context.Context, a *AdminMember) (*AdminMember, error) {
	return a, nil
}

func (m *mockAdminMemberRepo) Delete(_ context.Context, _ string) error {
	return nil
}

func (m *mockAdminMemberRepo) Create(_ context.Context, ac *AdminMember) (*AdminMember, error) {
	return ac, nil
}

func (m *mockAdminMemberRepo) Exist(_ context.Context, _ string) (bool, *AdminMember, error) {
	return false, nil, nil
}

func (m *mockAdminMemberRepo) EmailTakenByOther(_ context.Context, _, _ string) (bool, error) {
	return false, nil
}

func (m *mockAdminMemberRepo) FindBySameEmail(_ context.Context, _ string) (*AdminMember, error) {
	return nil, eerrors.ErrorMemberNotFound
}

func (m *mockAdminMemberRepo) CountAll(_ context.Context) (int, error) {
	return 0, nil
}

func (m *mockAdminMemberRepo) IsOwnerOfAnyWorkspace(_ context.Context, _ string) (bool, error) {
	return false, nil
}

type fakeAdminWorkspaceDifyClient struct {
	workspace *fakeAdminWorkspaceDifyWorkspace
}

func (f *fakeAdminWorkspaceDifyClient) APIV1() apiv1.Interface { return f }
func (f *fakeAdminWorkspaceDifyClient) Workspace() apiv1.Workspace {
	return f.workspace
}
func (f *fakeAdminWorkspaceDifyClient) Mail() apiv1.Mail     { return nil }
func (f *fakeAdminWorkspaceDifyClient) AppDSL() apiv1.AppDSL { return nil }
func (f *fakeAdminWorkspaceDifyClient) Apps() apiv1.Apps     { return nil }
func (f *fakeAdminWorkspaceDifyClient) RuntimeCredentials() apiv1.RuntimeCredentials {
	return nil
}
func (f *fakeAdminWorkspaceDifyClient) FileGrants() apiv1.FileGrants        { return nil }
func (f *fakeAdminWorkspaceDifyClient) HumanInput() humaninput.ControlPlane { return nil }

type fakeAdminWorkspaceDifyWorkspace struct {
	joinCalls []gen.WorkspaceMemberPayload
}

func (f *fakeAdminWorkspaceDifyWorkspace) Create(context.Context, gen.WorkspaceCreatePayload) (*gen.WorkspaceResponse, error) {
	return nil, nil
}

func (f *fakeAdminWorkspaceDifyWorkspace) JoinMember(_ context.Context, req gen.WorkspaceMemberPayload) error {
	f.joinCalls = append(f.joinCalls, req)
	return nil
}

func (f *fakeAdminWorkspaceDifyWorkspace) CreateToolCredential(context.Context, *apiv1.CreateToolCredentialRequest) (*apiv1.CreateToolCredentialResponse, error) {
	return nil, nil
}

func (f *fakeAdminWorkspaceDifyWorkspace) UpdateToolCredential(context.Context, *apiv1.UpdateToolCredentialRequest) (*apiv1.UpdateToolCredentialResponse, error) {
	return nil, nil
}

var (
	_ difyclient.DifyInterface = (*fakeAdminWorkspaceDifyClient)(nil)
	_ apiv1.Interface          = (*fakeAdminWorkspaceDifyClient)(nil)
	_ apiv1.Workspace          = (*fakeAdminWorkspaceDifyWorkspace)(nil)
)

func newUpdateUsecase(members map[string]*AdminWorkspaceMember) *AdminWorkspaceMemberUsecase {
	return &AdminWorkspaceMemberUsecase{
		workspaceMemberRepo: &mockAdminWorkspaceMemberRepo{
			members: members,
		},
	}
}

func TestAdminWorkspaceMemberAdd_UsesDifyJoinMemberForNewMember(t *testing.T) {
	ctx := context.Background()
	const (
		workspaceID = "ws-1"
		memberID    = "member-1"
		email       = "member@example.com"
	)
	workspaceMemberRepo := &mockAdminWorkspaceMemberRepo{members: map[string]*AdminWorkspaceMember{}}
	difyWorkspace := &fakeAdminWorkspaceDifyWorkspace{}
	fakeRBAC := &fakeMemberRoleClient{
		roles: []*rbacclient.Role{{Id: "normal-role-id", RoleTag: account.WorkspaceMemberRoleNormal.String()}},
	}
	uc := &AdminWorkspaceMemberUsecase{
		workspaceMemberRepo: workspaceMemberRepo,
		workspaceRepo:       &mockAdminWorkspaceRepo{workspaceExists: map[string]bool{workspaceID: true}},
		memberRepo:          &mockAdminMemberRepo{members: map[string]*AdminMember{memberID: {ID: memberID, Email: email, Status: account.MemberStatusActive.String()}}},
		rbacMemberRole:      fakeRBAC,
		difyRedis:           newMemberRoleTestRedis(t),
		difyClient:          &fakeAdminWorkspaceDifyClient{workspace: difyWorkspace},
	}

	member, err := uc.Add(ctx, workspaceID, memberID, account.WorkspaceMemberRoleNormal.String())

	require.NoError(t, err)
	require.NotNil(t, member)
	assert.Equal(t, workspaceID, member.WorkspaceID)
	assert.Equal(t, memberID, member.MemberID)
	assert.Equal(t, account.WorkspaceMemberRoleNormal.String(), member.WorkspaceRole)
	require.Len(t, difyWorkspace.joinCalls, 1)
	assert.Equal(t, workspaceID, difyWorkspace.joinCalls[0].WorkspaceId)
	assert.Equal(t, memberID, difyWorkspace.joinCalls[0].AccountId)
	assert.Equal(t, email, difyWorkspace.joinCalls[0].Email)
	assert.Equal(t, account.WorkspaceMemberRoleNormal.String(), ptr.Deref(difyWorkspace.joinCalls[0].Role))
	assert.Equal(t, workspaceID, fakeRBAC.replaceTenantID)
	assert.Empty(t, fakeRBAC.replaceActorID)
	assert.Equal(t, memberID, fakeRBAC.replaceTargetID)
	assert.Equal(t, []string{"normal-role-id"}, fakeRBAC.replaceRoleIDs)
	assert.Empty(t, workspaceMemberRepo.members)
}

func TestAdminWorkspaceMemberAdd_PreservesExistingOwner(t *testing.T) {
	const workspaceID, ownerID = "ws-1", "owner-1"
	key := workspaceMemberKey(workspaceID, ownerID)
	uc := newUpdateUsecase(map[string]*AdminWorkspaceMember{
		key: {WorkspaceID: workspaceID, MemberID: ownerID, WorkspaceRole: "owner"},
	})
	uc.workspaceRepo = &mockAdminWorkspaceRepo{workspaceExists: map[string]bool{workspaceID: true}}
	uc.memberRepo = &mockAdminMemberRepo{members: map[string]*AdminMember{ownerID: {ID: ownerID}}}
	fakeRBAC := &fakeMemberRoleClient{roles: []*rbacclient.Role{{Id: "admin-role", RoleTag: "admin"}}}
	uc.rbacMemberRole = fakeRBAC
	uc.difyRedis = newMemberRoleTestRedis(t)

	_, err := uc.Add(t.Context(), workspaceID, ownerID, "admin")

	require.ErrorIs(t, err, eerrors.ErrorWorkspaceOwnerTransferRequired)
	require.Empty(t, fakeRBAC.replaceTargetID)
	member, err := uc.Get(t.Context(), workspaceID, ownerID)
	require.NoError(t, err)
	require.Equal(t, "owner", member.WorkspaceRole)
}

func TestUpdateWorkspaceMember(t *testing.T) {
	ctx := context.Background()
	const workspaceID = "ws-1"

	tests := []struct {
		name            string
		memberID        string
		targetRole      string
		members         map[string]*AdminWorkspaceMember
		wantErr         error
		wantUpdatedRole string
	}{
		{
			name:       "rejects_demoting_current_owner",
			memberID:   "owner-1",
			targetRole: "normal",
			members: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, "owner-1"): {
					WorkspaceID:   workspaceID,
					MemberID:      "owner-1",
					WorkspaceRole: "owner",
				},
				workspaceMemberKey(workspaceID, "admin-1"): {
					WorkspaceID:   workspaceID,
					MemberID:      "admin-1",
					WorkspaceRole: "admin",
				},
			},
			wantErr: eerrors.ErrorWorkspaceOwnerTransferRequired,
		},
		{
			name:       "rejects_promoting_when_owner_already_exists",
			memberID:   "admin-1",
			targetRole: "owner",
			members: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, "owner-1"): {
					WorkspaceID:   workspaceID,
					MemberID:      "owner-1",
					WorkspaceRole: "owner",
				},
				workspaceMemberKey(workspaceID, "admin-1"): {
					WorkspaceID:   workspaceID,
					MemberID:      "admin-1",
					WorkspaceRole: "admin",
				},
			},
			wantErr: eerrors.ErrorWorkspaceOwnerTransferRequired,
		},
		{
			name:       "allows_non_owner_role_change",
			memberID:   "member-1",
			targetRole: "normal",
			members: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, "member-1"): {
					WorkspaceID:   workspaceID,
					MemberID:      "member-1",
					WorkspaceRole: "editor",
				},
			},
			wantUpdatedRole: "normal",
		},
		{
			name:       "allows_owner_repair_when_workspace_has_no_owner",
			memberID:   "member-1",
			targetRole: "owner",
			members: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, "member-1"): {
					WorkspaceID:   workspaceID,
					MemberID:      "member-1",
					WorkspaceRole: "editor",
				},
				workspaceMemberKey(workspaceID, "member-2"): {
					WorkspaceID:   workspaceID,
					MemberID:      "member-2",
					WorkspaceRole: "normal",
				},
			},
			wantUpdatedRole: "owner",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc := newUpdateUsecase(cloneWorkspaceMembers(tt.members))
			updated, err := uc.Update(ctx, workspaceID, tt.memberID, tt.targetRole)

			if tt.wantErr != nil {
				require.Error(t, err)
				assert.True(t, tt.wantErr.(interface{ Is(error) bool }).Is(err))
				assert.Nil(t, updated)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, updated)
			assert.Equal(t, tt.wantUpdatedRole, updated.WorkspaceRole)
		})
	}
}

func cloneWorkspaceMembers(input map[string]*AdminWorkspaceMember) map[string]*AdminWorkspaceMember {
	out := make(map[string]*AdminWorkspaceMember, len(input))
	for k, v := range input {
		copied := *v
		out[k] = &copied
	}
	return out
}

func cloneAdminMembers(input map[string]*AdminMember) map[string]*AdminMember {
	out := make(map[string]*AdminMember, len(input))
	for k, v := range input {
		copied := *v
		out[k] = &copied
	}
	return out
}

func TestTransferOwnership(t *testing.T) {
	ctx := context.Background()
	const (
		workspaceID = "ws-1"
		fromID      = "owner-1"
		toID        = "member-1"
	)

	baseWorkspaceMembers := map[string]*AdminWorkspaceMember{
		workspaceMemberKey(workspaceID, fromID): {
			WorkspaceID:   workspaceID,
			MemberID:      fromID,
			WorkspaceRole: "owner",
		},
		workspaceMemberKey(workspaceID, toID): {
			WorkspaceID:   workspaceID,
			MemberID:      toID,
			WorkspaceRole: "editor",
		},
	}
	baseAdminMembers := map[string]*AdminMember{
		toID: {
			ID:     toID,
			Status: "active",
		},
	}

	defaultTransferFn := func(_ context.Context, workspaceID, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error) {
		return &AdminWorkspaceOwnershipTransfer{
			PreviousOwner: &AdminWorkspaceMember{
				WorkspaceID:   workspaceID,
				MemberID:      fromMemberID,
				WorkspaceRole: fromNewRole,
			},
			NewOwner: &AdminWorkspaceMember{
				WorkspaceID:   workspaceID,
				MemberID:      toMemberID,
				WorkspaceRole: "owner",
			},
		}, nil
	}

	tests := []struct {
		name               string
		fromMemberID       string
		toMemberID         string
		fromNewRole        string
		workspaceMembers   map[string]*AdminWorkspaceMember
		adminMembers       map[string]*AdminMember
		transferFn         func(context.Context, string, string, string, string) (*AdminWorkspaceOwnershipTransfer, error)
		wantErr            error
		wantTransfer       *AdminWorkspaceOwnershipTransfer
		wantTransferCalled bool
		wantCalledFromRole string
	}{
		{
			name:         "success_normalizes_empty_from_role",
			fromMemberID: fromID,
			toMemberID:   toID,
			fromNewRole:  "",
			wantTransfer: &AdminWorkspaceOwnershipTransfer{
				PreviousOwner: &AdminWorkspaceMember{
					WorkspaceID:   workspaceID,
					MemberID:      fromID,
					WorkspaceRole: "normal",
				},
				NewOwner: &AdminWorkspaceMember{
					WorkspaceID:   workspaceID,
					MemberID:      toID,
					WorkspaceRole: "owner",
				},
			},
			wantTransferCalled: true,
			wantCalledFromRole: "normal",
		},
		{
			name:               "rejects_same_member",
			fromMemberID:       fromID,
			toMemberID:         fromID,
			fromNewRole:        "",
			wantErr:            eerrors.ErrorWorkspaceOwnerTransferSameMember,
			wantTransferCalled: false,
		},
		{
			name:               "rejects_invalid_from_new_role",
			fromMemberID:       fromID,
			toMemberID:         toID,
			fromNewRole:        "owner",
			wantErr:            eerrors.ErrorWorkspaceOwnerTransferInvalid,
			wantTransferCalled: false,
		},
		{
			name:         "rejects_inactive_target_member",
			fromMemberID: fromID,
			toMemberID:   toID,
			fromNewRole:  "admin",
			adminMembers: map[string]*AdminMember{
				toID: {ID: toID, Status: "banned"},
			},
			wantErr:            eerrors.ErrorWorkspaceOwnerTransferTargetInactive,
			wantTransferCalled: false,
		},
		{
			name:         "rejects_target_not_found_in_workspace",
			fromMemberID: fromID,
			toMemberID:   "missing-member",
			fromNewRole:  "admin",
			workspaceMembers: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, fromID): {
					WorkspaceID:   workspaceID,
					MemberID:      fromID,
					WorkspaceRole: "owner",
				},
			},
			wantErr:            eerrors.ErrorWorkspaceOwnerTransferTargetNotFound,
			wantTransferCalled: false,
		},
		{
			name:         "rejects_from_member_not_owner",
			fromMemberID: fromID,
			toMemberID:   toID,
			fromNewRole:  "admin",
			workspaceMembers: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, fromID): {
					WorkspaceID:   workspaceID,
					MemberID:      fromID,
					WorkspaceRole: "admin",
				},
				workspaceMemberKey(workspaceID, toID): {
					WorkspaceID:   workspaceID,
					MemberID:      toID,
					WorkspaceRole: "normal",
				},
			},
			wantErr:            eerrors.ErrorWorkspaceOwnerTransferFromNotOwner,
			wantTransferCalled: false,
		},
		{
			name:         "replay_without_overlay_evidence_reports_unchanged_owner",
			fromMemberID: fromID,
			toMemberID:   toID,
			fromNewRole:  "normal",
			workspaceMembers: map[string]*AdminWorkspaceMember{
				workspaceMemberKey(workspaceID, fromID): {
					WorkspaceID:   workspaceID,
					MemberID:      fromID,
					WorkspaceRole: "admin",
				},
				workspaceMemberKey(workspaceID, toID): {
					WorkspaceID:   workspaceID,
					MemberID:      toID,
					WorkspaceRole: "owner",
				},
			},
			wantTransfer: &AdminWorkspaceOwnershipTransfer{
				PreviousOwner: &AdminWorkspaceMember{
					WorkspaceID:   workspaceID,
					MemberID:      toID,
					WorkspaceRole: "owner",
				},
				NewOwner: &AdminWorkspaceMember{
					WorkspaceID:   workspaceID,
					MemberID:      toID,
					WorkspaceRole: "owner",
				},
			},
			wantTransferCalled: false,
		},
		{
			name:         "propagates_repo_invalid_transfer_error",
			fromMemberID: fromID,
			toMemberID:   toID,
			fromNewRole:  "admin",
			transferFn: func(_ context.Context, _, _, _, _ string) (*AdminWorkspaceOwnershipTransfer, error) {
				return nil, eerrors.ErrorWorkspaceOwnerTransferInvalid
			},
			wantErr:            eerrors.ErrorWorkspaceOwnerTransferInvalid,
			wantTransferCalled: true,
			wantCalledFromRole: "admin",
		},
		{
			name:         "wraps_unexpected_repo_error_as_internal",
			fromMemberID: fromID,
			toMemberID:   toID,
			fromNewRole:  "admin",
			transferFn: func(_ context.Context, _, _, _, _ string) (*AdminWorkspaceOwnershipTransfer, error) {
				return nil, stdErrors.New("database timeout")
			},
			wantErr:            eerrors.ErrorInternal,
			wantTransferCalled: true,
			wantCalledFromRole: "admin",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			workspaceMembers := tt.workspaceMembers
			if workspaceMembers == nil {
				workspaceMembers = cloneWorkspaceMembers(baseWorkspaceMembers)
			} else {
				workspaceMembers = cloneWorkspaceMembers(workspaceMembers)
			}

			adminMembers := tt.adminMembers
			if adminMembers == nil {
				adminMembers = cloneAdminMembers(baseAdminMembers)
			} else {
				adminMembers = cloneAdminMembers(adminMembers)
			}

			transferFn := tt.transferFn
			if transferFn == nil {
				if tt.wantTransferCalled {
					transferFn = defaultTransferFn
				} else {
					transferFn = func(_ context.Context, _, _, _, _ string) (*AdminWorkspaceOwnershipTransfer, error) {
						return nil, stdErrors.New("unexpected transfer ownership call")
					}
				}
			}

			workspaceMemberRepo := &mockAdminWorkspaceMemberRepo{
				members:             workspaceMembers,
				transferOwnershipFn: transferFn,
			}
			workspaceRepo := &mockAdminWorkspaceRepo{
				workspaceExists: map[string]bool{workspaceID: true},
			}
			memberRepo := &mockAdminMemberRepo{
				members: adminMembers,
			}
			uc := &AdminWorkspaceMemberUsecase{
				workspaceMemberRepo: workspaceMemberRepo,
				workspaceRepo:       workspaceRepo,
				memberRepo:          memberRepo,
			}

			transfer, err := uc.TransferOwnership(ctx, workspaceID, tt.fromMemberID, tt.toMemberID, tt.fromNewRole)

			if tt.wantErr != nil {
				require.Error(t, err)
				matcher, ok := tt.wantErr.(interface{ Is(error) bool })
				require.Truef(t, ok, "invalid wantErr matcher type: %T", tt.wantErr)
				assert.True(t, matcher.Is(err), "expected error %v, got: %v", tt.wantErr, err)
			} else {
				require.NoError(t, err)
			}

			if tt.wantTransferCalled {
				require.Equal(t, 1, workspaceMemberRepo.transferOwnershipCallCount())
				call, ok := workspaceMemberRepo.transferOwnershipLastCall()
				require.True(t, ok, "expected transfer repo call record")
				assert.Equal(t, workspaceID, call.workspaceID)
				assert.Equal(t, tt.fromMemberID, call.fromID)
				assert.Equal(t, tt.toMemberID, call.toID)
				if tt.wantCalledFromRole != "" {
					assert.Equal(t, tt.wantCalledFromRole, call.fromNewRole)
				}
			} else {
				assert.Equal(t, 0, workspaceMemberRepo.transferOwnershipCallCount())
			}

			if tt.wantTransfer != nil {
				require.NotNil(t, transfer)
				assert.Equal(t, tt.wantTransfer.PreviousOwner.WorkspaceID, transfer.PreviousOwner.WorkspaceID)
				assert.Equal(t, tt.wantTransfer.PreviousOwner.MemberID, transfer.PreviousOwner.MemberID)
				assert.Equal(t, tt.wantTransfer.PreviousOwner.WorkspaceRole, transfer.PreviousOwner.WorkspaceRole)
				assert.Equal(t, tt.wantTransfer.NewOwner.WorkspaceID, transfer.NewOwner.WorkspaceID)
				assert.Equal(t, tt.wantTransfer.NewOwner.MemberID, transfer.NewOwner.MemberID)
				assert.Equal(t, tt.wantTransfer.NewOwner.WorkspaceRole, transfer.NewOwner.WorkspaceRole)
			}
		})
	}
}

const (
	adminTransferWorkspaceID = "ws-rbac"
	adminTransferFromID      = "outgoing-owner"
	adminTransferToID        = "incoming-owner"
	adminTransferOwnerRole   = string(account.WorkspaceMemberRoleOwner)
	adminTransferToPrevRole  = string(account.WorkspaceMemberRoleEditor)
	adminTransferDemotedRole = string(account.WorkspaceMemberRoleNormal)
)

func newAdminTransferFixture(owner *fakeOwnerClient, fromRole, toRole string) (*AdminWorkspaceMemberUsecase, *mockAdminWorkspaceMemberRepo) {
	repo := &mockAdminWorkspaceMemberRepo{
		members: map[string]*AdminWorkspaceMember{
			workspaceMemberKey(adminTransferWorkspaceID, adminTransferFromID): {
				WorkspaceID:   adminTransferWorkspaceID,
				MemberID:      adminTransferFromID,
				WorkspaceRole: fromRole,
			},
			workspaceMemberKey(adminTransferWorkspaceID, adminTransferToID): {
				WorkspaceID:   adminTransferWorkspaceID,
				MemberID:      adminTransferToID,
				WorkspaceRole: toRole,
			},
		},
		transferOwnershipFn: func(_ context.Context, wid, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error) {
			return &AdminWorkspaceOwnershipTransfer{
				PreviousOwner: &AdminWorkspaceMember{WorkspaceID: wid, MemberID: fromMemberID, WorkspaceRole: fromNewRole},
				NewOwner:      &AdminWorkspaceMember{WorkspaceID: wid, MemberID: toMemberID, WorkspaceRole: adminTransferOwnerRole},
			}, nil
		},
	}
	uc := &AdminWorkspaceMemberUsecase{
		workspaceMemberRepo: repo,
		workspaceRepo:       &mockAdminWorkspaceRepo{workspaceExists: map[string]bool{adminTransferWorkspaceID: true}},
		memberRepo:          &mockAdminMemberRepo{members: map[string]*AdminMember{adminTransferToID: {ID: adminTransferToID, Status: account.MemberStatusActive.String()}}},
		rbacOwner:           owner,
		logger:              slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return uc, repo
}

func TestAdminTransferOwnership_RBACOverlayInvoked(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	fakeOwner := &fakeOwnerClient{}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferOwnerRole, adminTransferToPrevRole)

	_, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.NoError(t, err)
	assert.Equal(t, []transferCall{{
		tenantID: adminTransferWorkspaceID, oldID: adminTransferFromID, newID: adminTransferToID,
	}}, fakeOwner.transferCalls)
	assert.Equal(t, 1, repo.transferOwnershipCallCount())
}

func TestAdminTransferOwnership_RBACDisabled_SkipsOverlay(t *testing.T) {
	t.Setenv(envRBACEnabled, "false")
	fakeOwner := &fakeOwnerClient{}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferOwnerRole, adminTransferToPrevRole)

	_, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.NoError(t, err)
	assert.Empty(t, fakeOwner.transferCalls)
	assert.Equal(t, 1, repo.transferOwnershipCallCount())
}

func TestAdminTransferOwnership_RBACFailure_RevertsCoreAndErrors(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	rbacDown := stdErrors.New("rbac down")
	fakeOwner := &fakeOwnerClient{transferErr: rbacDown}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferOwnerRole, adminTransferToPrevRole)

	_, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.ErrorIs(t, err, rbacDown)
	require.Equal(t, 2, repo.transferOwnershipCallCount())
	revert, ok := repo.transferOwnershipLastCall()
	require.True(t, ok)
	assert.Equal(t, transferOwnershipCall{
		workspaceID: adminTransferWorkspaceID,
		fromID:      adminTransferToID,
		toID:        adminTransferFromID,
		fromNewRole: adminTransferToPrevRole,
	}, revert)
}

func TestAdminTransferOwnership_AlreadyOwner_ReconcilesStaleRBACOwner(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	fakeOwner := &fakeOwnerClient{rbacOwners: map[string]bool{adminTransferFromID: true}}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferDemotedRole, adminTransferOwnerRole)

	transfer, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.NoError(t, err)
	assert.Equal(t, []transferCall{{
		tenantID: adminTransferWorkspaceID, oldID: adminTransferFromID, newID: adminTransferToID,
	}}, fakeOwner.transferCalls)
	assert.Equal(t, 0, repo.transferOwnershipCallCount(), "core swap already done; must not run again")
	require.NotNil(t, transfer)
	assert.Equal(t, adminTransferFromID, transfer.PreviousOwner.MemberID)
}

func TestAdminTransferOwnership_AlreadyOwner_LeavesUnrelatedMemberAlone(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	fakeOwner := &fakeOwnerClient{rbacOwners: map[string]bool{adminTransferToID: true}}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferDemotedRole, adminTransferOwnerRole)

	transfer, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.NoError(t, err)
	assert.Empty(t, fakeOwner.transferCalls, "overlay already correct; must not demote an unrelated member")
	assert.Equal(t, 0, repo.transferOwnershipCallCount())
	require.NotNil(t, transfer)
	assert.Equal(t, adminTransferToID, transfer.PreviousOwner.MemberID, "from never owned the workspace; must not be reported as previous owner")
}

func TestAdminTransferOwnership_AlreadyOwner_RBACReadFailurePropagates(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	rbacDown := stdErrors.New("rbac unreachable")
	fakeOwner := &fakeOwnerClient{isOwnerErr: rbacDown}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferDemotedRole, adminTransferOwnerRole)

	_, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.ErrorIs(t, err, rbacDown)
	assert.Empty(t, fakeOwner.transferCalls)
	assert.Equal(t, 0, repo.transferOwnershipCallCount())
}

func TestAdminTransferOwnership_AlreadyOwner_RBACDisabled_ReportsNoTransfer(t *testing.T) {
	t.Setenv(envRBACEnabled, "false")
	fakeOwner := &fakeOwnerClient{rbacOwners: map[string]bool{adminTransferFromID: true}}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferDemotedRole, adminTransferOwnerRole)

	transfer, err := uc.TransferOwnership(context.Background(), adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.NoError(t, err)
	assert.Empty(t, fakeOwner.transferCalls)
	assert.Equal(t, 0, repo.transferOwnershipCallCount())
	require.NotNil(t, transfer)
	assert.Equal(t, adminTransferToID, transfer.PreviousOwner.MemberID, "no overlay evidence that from ever owned the workspace")
}

func TestAdminTransferOwnership_RBACFailure_RevertsAfterCallerCancel(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rbacDown := stdErrors.New("rbac down")
	fakeOwner := &fakeOwnerClient{transferErr: rbacDown, onTransfer: cancel}
	uc, repo := newAdminTransferFixture(fakeOwner, adminTransferOwnerRole, adminTransferToPrevRole)
	liveCalls := 0
	repo.transferOwnershipFn = func(callCtx context.Context, wid, fromMemberID, toMemberID, fromNewRole string) (*AdminWorkspaceOwnershipTransfer, error) {
		if err := callCtx.Err(); err != nil {
			return nil, err
		}
		liveCalls++
		return &AdminWorkspaceOwnershipTransfer{
			PreviousOwner: &AdminWorkspaceMember{WorkspaceID: wid, MemberID: fromMemberID, WorkspaceRole: fromNewRole},
			NewOwner:      &AdminWorkspaceMember{WorkspaceID: wid, MemberID: toMemberID, WorkspaceRole: adminTransferOwnerRole},
		}, nil
	}

	_, err := uc.TransferOwnership(ctx, adminTransferWorkspaceID, adminTransferFromID, adminTransferToID, "")
	require.ErrorIs(t, err, rbacDown)
	assert.Equal(t, 2, liveCalls, "revert must run on a context detached from the caller's cancellation")
}

func (f *fakeAdminWorkspaceDifyWorkspace) CleanupResources(context.Context, string) error { return nil }
