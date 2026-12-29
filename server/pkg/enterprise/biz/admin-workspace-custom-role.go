package biz

import (
	"context"
	stderrors "errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
)

// AddWithCustomRole enrolls a new workspace member and binds an existing
// workspace-local custom role. The membership ID marks rows created by this
// enrollment, so a retry can finish a missing binding without overwriting a
// role assigned through another path.
func (w *AdminWorkspaceMemberUsecase) AddWithCustomRole(ctx context.Context, workspaceID, memberID, name string) (*AdminWorkspaceMember, error) {
	return w.withCustomRole(ctx, workspaceID, memberID, name, w.addCustomRoleMember)
}

// UpdateWithCustomRole explicitly replaces the roles of an existing member.
// It never enrolls a missing member or transfers workspace ownership.
func (w *AdminWorkspaceMemberUsecase) UpdateWithCustomRole(ctx context.Context, workspaceID, memberID, name string) (*AdminWorkspaceMember, error) {
	return w.withCustomRole(ctx, workspaceID, memberID, name, w.updateCustomRoleMember)
}

func (w *AdminWorkspaceMemberUsecase) lockMemberRole(ctx context.Context, workspaceID, memberID string) (func(), error) {
	if rbacclient.IsNil(w.rbacMemberRole) {
		return func() {}, nil
	}
	if w.difyRedis == nil {
		return nil, errors.ErrorWorkspaceMemberBindingPending
	}
	// POST and PUT must serialize even when the same UUID is spelled differently.
	if id, err := uuid.Parse(workspaceID); err == nil {
		workspaceID = id.String()
	}
	if id, err := uuid.Parse(memberID); err == nil {
		memberID = id.String()
	}
	lock := w.difyRedis.NewDistributedLock("admin:workspace-role:"+workspaceID+":"+memberID, time.Minute)
	if err := lock.Lock(ctx); err != nil {
		return nil, errors.ErrorWorkspaceMemberBindingPending
	}
	return func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = lock.Unlock(release)
	}, nil
}

func (w *AdminWorkspaceMemberUsecase) withCustomRole(ctx context.Context, workspaceID, memberID, name string,
	assign func(context.Context, string, string, *rbacclient.Role) (*AdminWorkspaceMember, error),
) (*AdminWorkspaceMember, error) {
	if rbacclient.IsNil(w.rbacMemberRole) {
		return nil, errors.ErrorWorkspaceRBACDisabled
	}
	workspace, err := w.workspaceRepo.FindByID(ctx, workspaceID)
	if data.IsNotFound(err) {
		return nil, errors.ErrorWorkspaceNotFound
	}
	if err != nil {
		return nil, err
	}
	if workspace.Status != "normal" {
		return nil, errors.ErrorWorkspaceNotFound
	}
	member, err := w.memberRepo.FindByID(ctx, memberID)
	if err != nil {
		return nil, err
	}
	if member.Status != account.MemberStatusActive.String() && member.Status != account.MemberStatusPending.String() {
		return nil, errors.ErrorInvalidMemberStatus
	}

	workspaceID, memberID = workspace.ID, member.ID
	unlock, err := w.lockMemberRole(ctx, workspaceID, memberID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	roles, err := w.rbacMemberRole.ListRoles(ctx, workspaceID, "")
	if err != nil {
		return nil, errors.ErrorWorkspaceMemberBindingPending
	}
	role, err := findWorkspaceCustomRole(roles, workspaceID, name)
	if err != nil {
		return nil, err
	}

	membership, err := assign(ctx, workspaceID, memberID, role)
	if err != nil {
		return nil, err
	}
	membership.RBACRoleID, membership.RBACRoleName = role.Id, role.Name
	w.logger.InfoContext(ctx, "assigned custom workspace member role",
		"workspace_id", workspaceID, "member_id", memberID, "rbac_role_id", role.Id)
	return membership, nil
}

func (w *AdminWorkspaceMemberUsecase) addCustomRoleMember(ctx context.Context, workspaceID, memberID string, role *rbacclient.Role) (*AdminWorkspaceMember, error) {
	// A strict insert (and the workspace/account unique constraint) prevents
	// enrollment from changing an existing core membership.
	joinID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(strings.Join([]string{
		"dify-enterprise-admin-custom-role", workspaceID, memberID, role.Id,
	}, "\x00"))).String()

	created := false
	membership, err := w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, workspaceID, memberID)
	if stderrors.Is(err, errors.ErrorWorkspaceMemberNotFound) {
		// Check for an existing RBAC binding even if the core membership is absent.
		bindings, listErr := w.rbacMemberRole.ListMemberRoles(ctx, workspaceID, "", memberID)
		if listErr != nil {
			return nil, errors.ErrorWorkspaceMemberBindingPending
		}
		if len(bindings) != 0 && !isOnlyWorkspaceRole(bindings, role.Id) {
			return nil, errors.ErrorWorkspaceMemberRoleConflict
		}
		membership, err = w.workspaceMemberRepo.Add(ctx, &AdminWorkspaceMember{
			WorkspaceID: workspaceID, MemberID: memberID, JoinID: joinID,
			WorkspaceRole: account.WorkspaceMemberRoleNormal.String(),
		})
		created = err == nil
		if stderrors.Is(err, errors.ErrorWorkspaceMemberAlreadyExists) {
			membership, err = w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, workspaceID, memberID)
		}
	}
	if err != nil {
		return nil, err
	}
	if membership.WorkspaceRole != account.WorkspaceMemberRoleNormal.String() {
		return nil, errors.ErrorWorkspaceMemberRoleConflict
	}

	bindings, err := w.rbacMemberRole.ListMemberRoles(ctx, workspaceID, "", memberID)
	if err != nil {
		if created {
			w.removeUnconfirmedCustomMember(ctx, membership, joinID)
		}
		return nil, errors.ErrorWorkspaceMemberBindingPending
	}
	if !isOnlyWorkspaceRole(bindings, role.Id) {
		if membership.JoinID != joinID || len(bindings) != 0 {
			return nil, errors.ErrorWorkspaceMemberRoleConflict
		}
		bindings, err = w.rbacMemberRole.ReplaceMemberRoles(ctx, workspaceID, "", memberID, []string{role.Id})
		if err != nil || !isOnlyWorkspaceRole(bindings, role.Id) {
			if created {
				w.removeUnconfirmedCustomMember(ctx, membership, joinID)
			}
			return nil, errors.ErrorWorkspaceMemberBindingPending
		}
	}
	return membership, nil
}

// Revoke only the membership created by this enrollment. If the RBAC write
// committed before its reply failed, the next request can reuse that binding.
func (w *AdminWorkspaceMemberUsecase) removeUnconfirmedCustomMember(ctx context.Context, member *AdminWorkspaceMember, joinID string) {
	if member.JoinID != joinID {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := w.workspaceMemberRepo.Delete(cleanup, member); err != nil {
		w.logger.WarnContext(ctx, "could not remove unconfirmed custom workspace membership",
			"workspace_id", member.WorkspaceID, "member_id", member.MemberID)
	}
}

func (w *AdminWorkspaceMemberUsecase) updateCustomRoleMember(ctx context.Context, workspaceID, memberID string, role *rbacclient.Role) (*AdminWorkspaceMember, error) {
	current, err := w.workspaceMemberRepo.FindByWorkspaceIDAndMemberID(ctx, workspaceID, memberID)
	if err != nil {
		return nil, err
	}
	if current.WorkspaceRole == account.WorkspaceMemberRoleOwner.String() {
		return nil, errors.ErrorWorkspaceOwnerTransferRequired
	}
	before, err := w.rbacMemberRole.ListMemberRoles(ctx, workspaceID, "", memberID)
	if err != nil {
		return nil, errors.ErrorWorkspaceMemberBindingPending
	}
	for _, binding := range before {
		if binding != nil && strings.EqualFold(binding.RoleTag, account.WorkspaceMemberRoleOwner.String()) {
			return nil, errors.ErrorWorkspaceOwnerTransferRequired
		}
	}

	// Remove legacy admin/editor privileges before granting the custom role.
	member := current
	normal := account.WorkspaceMemberRoleNormal.String()
	if current.WorkspaceRole != normal {
		member, err = w.workspaceMemberRepo.UpdateRole(ctx, current, normal)
		if err != nil {
			return nil, err
		}
	}
	if isOnlyWorkspaceRole(before, role.Id) {
		return member, nil
	}
	bound, err := w.rbacMemberRole.ReplaceMemberRoles(ctx, workspaceID, "", memberID, []string{role.Id})
	if err == nil && isOnlyWorkspaceRole(bound, role.Id) {
		return member, nil
	}

	// A lost response does not imply a failed write. Only restore an elevated
	// base role when the original bindings are still confirmed and unchanged.
	check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	after, err := w.rbacMemberRole.ListMemberRoles(check, workspaceID, "", memberID)
	if err == nil && isOnlyWorkspaceRole(after, role.Id) {
		return member, nil
	}
	if err == nil && current.WorkspaceRole != normal && slices.EqualFunc(before, after, func(a, b *rbacclient.Role) bool {
		return a != nil && b != nil && a.Id != "" && a.Id == b.Id
	}) {
		if _, restoreErr := w.workspaceMemberRepo.UpdateRole(check, member, current.WorkspaceRole); restoreErr != nil {
			w.logger.WarnContext(check, "could not restore workspace member base role", "workspace_id", workspaceID, "member_id", memberID)
		}
	}
	return nil, errors.ErrorWorkspaceMemberBindingPending
}

func findWorkspaceCustomRole(roles []*rbacclient.Role, workspaceID, name string) (*rbacclient.Role, error) {
	var match *rbacclient.Role
	for _, role := range roles {
		if role != nil && (role.TenantID == "" || role.TenantID == workspaceID) &&
			role.RoleTag == "" && !role.IsBuiltin && role.Id != "" && role.Name == name {
			if match != nil {
				return nil, errors.ErrorWorkspaceCustomRoleAmbiguous
			}
			match = role
		}
	}
	if match == nil {
		return nil, errors.ErrorWorkspaceCustomRoleNotFound
	}
	return match, nil
}

func isOnlyWorkspaceRole(roles []*rbacclient.Role, id string) bool {
	return len(roles) == 1 && roles[0] != nil && roles[0].Id == id
}
