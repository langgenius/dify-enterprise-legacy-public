package biz

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/account"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
)

type customRoleWorkspaceRepo struct{ mockAdminWorkspaceRepo }

func (r *customRoleWorkspaceRepo) FindByID(ctx context.Context, id string) (*AdminWorkspace, error) {
	ws, err := r.mockAdminWorkspaceRepo.FindByID(ctx, id)
	if err == nil {
		ws.Status = "normal"
	}
	return ws, err
}

type customRoleMembershipRepo struct{ mockAdminWorkspaceMemberRepo }

func (r *customRoleMembershipRepo) Delete(ctx context.Context, member *AdminWorkspaceMember) error {
	key := workspaceMemberKey(member.WorkspaceID, member.MemberID)
	if current := r.members[key]; current != nil && current.JoinID == member.JoinID {
		delete(r.members, key)
	}
	return nil
}

type customRoleRBACClient struct {
	fakeMemberRoleClient
	bindings    []*rbacclient.Role
	failedReply bool
	readbackErr error
	listErr     error
	replaceErr  error
	calls       int
}

func (r *customRoleRBACClient) ListMemberRoles(context.Context, string, string, string) ([]*rbacclient.Role, error) {
	if r.calls > 0 && r.readbackErr != nil {
		return nil, r.readbackErr
	}
	return r.bindings, r.listErr
}

func (r *customRoleRBACClient) ReplaceMemberRoles(ctx context.Context, wid, aid, mid string, roles []string) ([]*rbacclient.Role, error) {
	r.calls++
	if r.replaceErr != nil {
		return nil, r.replaceErr
	}
	bound, err := r.fakeMemberRoleClient.ReplaceMemberRoles(ctx, wid, aid, mid, roles)
	r.bindings = bound
	if r.failedReply {
		return nil, errors.New("RBAC response lost")
	}
	return bound, err
}

func newMemberRoleTestRedis(t *testing.T) *redisutil.DifyRedis {
	t.Helper()
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	return redisutil.NewDifyRedis(redisClient)
}

func newCustomRoleFixture(t *testing.T, workspaceID, memberID, base string) (*AdminWorkspaceMemberUsecase, *customRoleMembershipRepo, *customRoleRBACClient) {
	t.Helper()
	members := &customRoleMembershipRepo{mockAdminWorkspaceMemberRepo{members: map[string]*AdminWorkspaceMember{}}}
	if base != "" {
		members.members[workspaceMemberKey(workspaceID, memberID)] = &AdminWorkspaceMember{
			WorkspaceID: workspaceID, MemberID: memberID, WorkspaceRole: base, JoinID: uuid.NewString(),
		}
	}
	rbac := &customRoleRBACClient{fakeMemberRoleClient: fakeMemberRoleClient{roles: []*rbacclient.Role{
		{Id: uuid.NewString(), Name: "Student", TenantID: workspaceID},
		{Id: "normal-id", Name: "Normal", RoleTag: "normal", IsBuiltin: true},
		{Id: "admin-id", Name: "Admin", RoleTag: "admin", IsBuiltin: true},
	}}}
	usecase := &AdminWorkspaceMemberUsecase{
		workspaceMemberRepo: members,
		workspaceRepo:       &customRoleWorkspaceRepo{mockAdminWorkspaceRepo{workspaceExists: map[string]bool{workspaceID: true}}},
		memberRepo: &mockAdminMemberRepo{members: map[string]*AdminMember{
			memberID: {ID: memberID, Status: account.MemberStatusActive.String()},
		}},
		rbacMemberRole: rbac,
		difyRedis:      newMemberRoleTestRedis(t),
		logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return usecase, members, rbac
}

func TestAddWithCustomRole_ReplaysLostReplyWithoutGrantingFallback(t *testing.T) {
	workspaceID, memberID := uuid.NewString(), uuid.NewString()
	usecase, members, rbac := newCustomRoleFixture(t, workspaceID, memberID, "")
	role := rbac.roles[0]
	rbac.failedReply = true
	_, err := usecase.AddWithCustomRole(t.Context(), workspaceID, memberID, role.Name)
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	require.Empty(t, members.members)
	require.Equal(t, 1, rbac.calls)

	assigned, err := usecase.AddWithCustomRole(t.Context(), workspaceID, memberID, role.Name)
	require.NoError(t, err)
	require.Equal(t, role.Id, assigned.RBACRoleID)
	require.Equal(t, "normal", assigned.WorkspaceRole)
	require.Len(t, members.members, 1)
	require.Equal(t, 1, rbac.calls)

	other := &rbacclient.Role{Id: uuid.NewString(), Name: "Teacher"}
	rbac.roles = append(rbac.roles, other)
	_, err = usecase.AddWithCustomRole(t.Context(), workspaceID, memberID, other.Name)
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberRoleConflict)
	require.Equal(t, 1, rbac.calls)
}

func TestFindWorkspaceCustomRole_ExcludesBuiltinsAndRejectsAmbiguity(t *testing.T) {
	roles := []*rbacclient.Role{
		{Id: "normal", Name: "Student", IsBuiltin: true},
		{Id: "owner", Name: "Student", RoleTag: "owner"},
		{Id: "other", Name: "Student", TenantID: "another-workspace"},
	}
	_, err := findWorkspaceCustomRole(roles, "workspace", "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceCustomRoleNotFound)
	roles = append(roles, &rbacclient.Role{Id: uuid.NewString(), Name: "Student"}, &rbacclient.Role{Id: uuid.NewString(), Name: "Student"})
	_, err = findWorkspaceCustomRole(roles, "workspace", "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceCustomRoleAmbiguous)
}

func TestAdminWorkspaceMemberAdd_PreservesManualBindings(t *testing.T) {
	for _, tc := range []struct {
		name     string
		role     string
		bindings []*rbacclient.Role
		wantErr  error
	}{
		{"same base with custom role", "normal", []*rbacclient.Role{{Id: "student", Name: "Student"}}, nil},
		{"same base with multiple roles", "normal", []*rbacclient.Role{{Id: "student"}, {Id: "teacher"}}, nil},
		{"same base with restricted role", "normal", []*rbacclient.Role{{Id: "restricted", RoleTag: "no_access", IsBuiltin: true}}, nil},
		{"different base with custom role", "admin", []*rbacclient.Role{{Id: "student", Name: "Student"}}, eerrors.ErrorWorkspaceMemberRoleConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const wid, mid = "workspace", "member"
			uc, _, client := newCustomRoleFixture(t, wid, mid, "normal")
			client.bindings = tc.bindings
			_, err := uc.Add(t.Context(), wid, mid, tc.role)
			require.ErrorIs(t, err, tc.wantErr)
			require.Zero(t, client.calls)
			require.Equal(t, tc.bindings, client.bindings)
			current, err := uc.Get(t.Context(), wid, mid)
			require.NoError(t, err)
			require.Equal(t, "normal", current.WorkspaceRole)
		})
	}
}

func TestUpdateWithCustomRole_ReplacesBindingsAndPreservesMembership(t *testing.T) {
	for _, base := range []string{"normal", "editor", "admin"} {
		t.Run(base, func(t *testing.T) {
			wid, mid := uuid.NewString(), uuid.NewString()
			uc, repo, client := newCustomRoleFixture(t, wid, mid, base)
			originalID := repo.members[workspaceMemberKey(wid, mid)].JoinID
			client.bindings = []*rbacclient.Role{{Id: "teacher"}, {Id: "reviewer"}}
			target := client.roles[0]

			for range 2 {
				updated, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, target.Name)
				require.NoError(t, err)
				require.Equal(t, "normal", updated.WorkspaceRole)
				require.Equal(t, target.Id, updated.RBACRoleID)
				require.Equal(t, target.Name, updated.RBACRoleName)
				require.Equal(t, originalID, updated.JoinID)
			}
			require.Equal(t, 1, client.calls)
			require.Equal(t, wid, client.replaceTenantID)
			require.Equal(t, mid, client.replaceTargetID)
			require.Equal(t, []string{target.Id}, client.replaceRoleIDs)
			require.Len(t, repo.members, 1)
			require.Equal(t, "normal", repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)

			// A retried POST preserves the custom role. Explicit PUT may reset it.
			_, err := uc.Add(t.Context(), wid, mid, "normal")
			require.NoError(t, err)
			require.Equal(t, 1, client.calls)
			_, err = uc.Update(t.Context(), wid, mid, "normal")
			require.NoError(t, err)
			require.Equal(t, []string{"normal-id"}, client.replaceRoleIDs)
			require.Equal(t, 2, client.calls)
		})
	}
}

func TestUpdateWithCustomRole_RejectsUnsafeChanges(t *testing.T) {
	for _, tc := range []struct {
		name, base, target string
		bindings           []*rbacclient.Role
		want               error
	}{
		{"not a member", "", "Student", nil, eerrors.ErrorWorkspaceMemberNotFound},
		{"owner", "owner", "Student", nil, eerrors.ErrorWorkspaceOwnerTransferRequired},
		{"RBAC owner", "normal", "Student", []*rbacclient.Role{{Id: "owner", RoleTag: "owner"}}, eerrors.ErrorWorkspaceOwnerTransferRequired},
		{"unknown name", "admin", "student", nil, eerrors.ErrorWorkspaceCustomRoleNotFound},
		{"builtin name", "normal", "Admin", nil, eerrors.ErrorWorkspaceCustomRoleNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wid, mid := uuid.NewString(), uuid.NewString()
			uc, repo, client := newCustomRoleFixture(t, wid, mid, tc.base)
			client.bindings = tc.bindings
			_, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, tc.target)
			require.ErrorIs(t, err, tc.want)
			require.Zero(t, client.calls)
			if tc.base == "" {
				require.Empty(t, repo.members)
			} else {
				require.Equal(t, tc.base, repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)
			}
		})
	}
}

func TestUpdateWithCustomRole_ReconcilesRBACFailure(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	uc, repo, client := newCustomRoleFixture(t, wid, mid, "admin")
	client.bindings = []*rbacclient.Role{client.roles[2]}
	client.replaceErr = errors.New("write rejected")
	_, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	require.Equal(t, "admin", repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)
	require.Equal(t, "admin-id", client.bindings[0].Id)

	client.replaceErr = nil
	client.failedReply = true
	member, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, "Student")
	require.NoError(t, err)
	require.Equal(t, client.roles[0].Id, member.RBACRoleID)
	require.Equal(t, "normal", repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)
	require.Equal(t, 2, client.calls)
}

func TestAddWithCustomRole_RetryNeverDeletesExistingMember(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	uc, repo, client := newCustomRoleFixture(t, wid, mid, "")
	created, err := uc.AddWithCustomRole(t.Context(), wid, mid, "Student")
	require.NoError(t, err)
	client.listErr = errors.New("RBAC unavailable")
	_, err = uc.AddWithCustomRole(t.Context(), wid, mid, "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	require.Len(t, repo.members, 1)
	require.Equal(t, created.JoinID, repo.members[workspaceMemberKey(wid, mid)].JoinID)
	require.Equal(t, 1, client.calls)
}

func TestAdminWorkspaceMemberAdd_UpdatesMatchingBuiltinOnly(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	uc, repo, client := newCustomRoleFixture(t, wid, mid, "normal")
	client.bindings = []*rbacclient.Role{client.roles[1]}
	client.listErr = errors.New("cannot verify existing binding")
	_, err := uc.Add(t.Context(), wid, mid, "admin")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	require.Equal(t, "normal", repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)
	require.Zero(t, client.calls)

	client.listErr = nil
	member, err := uc.Add(t.Context(), wid, mid, "admin")
	require.NoError(t, err)
	require.Equal(t, "admin", member.WorkspaceRole)
	require.Equal(t, []string{"admin-id"}, client.replaceRoleIDs)
}

func TestWorkspaceRoleLock_SerializesPostAndPut(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	uc, _, client := newCustomRoleFixture(t, wid, mid, "normal")
	unlock, err := uc.lockMemberRole(t.Context(), wid, mid)
	require.NoError(t, err)
	defer unlock()

	_, err = uc.UpdateWithCustomRole(t.Context(), wid, mid, "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	_, err = uc.Add(t.Context(), wid, mid, "admin")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	_, err = uc.Update(t.Context(), wid, mid, "admin")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	require.Zero(t, client.calls)
}

func TestUpdateWithCustomRole_UnknownResultDoesNotRestoreAdmin(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	uc, repo, client := newCustomRoleFixture(t, wid, mid, "admin")
	client.bindings = []*rbacclient.Role{client.roles[2]}
	client.failedReply = true
	client.readbackErr = errors.New("RBAC unavailable")
	_, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberBindingPending)
	require.Equal(t, "normal", repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)

	client.readbackErr = nil
	member, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, "Student")
	require.NoError(t, err)
	require.Equal(t, client.roles[0].Id, member.RBACRoleID)
	require.Equal(t, 1, client.calls)
}

func TestUpdateWithCustomRole_DisabledRBACPreservesBase(t *testing.T) {
	wid, mid := uuid.NewString(), uuid.NewString()
	uc, repo, _ := newCustomRoleFixture(t, wid, mid, "editor")
	uc.rbacMemberRole = (*rbacclient.Client)(nil)
	_, err := uc.UpdateWithCustomRole(t.Context(), wid, mid, "Student")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceRBACDisabled)
	require.Equal(t, "editor", repo.members[workspaceMemberKey(wid, mid)].WorkspaceRole)
}
