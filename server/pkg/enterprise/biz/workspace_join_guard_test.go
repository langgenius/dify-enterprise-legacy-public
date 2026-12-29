package biz

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/auth"
	"github.com/langgenius/dify-enterprise/pkg/auth/jwtctx"
	enterpriseerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/rbacclient"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceUsecase_Join_LegacyOwnerRejected(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)

	err := fixture.usecase.Join(context.Background(), WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		Role:        account.WorkspaceMemberRoleOwner.String(),
		WorkspaceID: fixture.tenantID.String(),
	})
	require.ErrorIs(t, err, enterpriseerrors.ErrorCannotJoinAsOwner)
}

func TestWorkspaceUsecase_Join_RBACOwnerRejected(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)
	ownerRoleID := uuid.New().String()
	fixture.fakeRBAC.roles = []*rbacclient.Role{{Id: ownerRoleID, RoleTag: "owner"}}
	ctx := jwtctx.NewContext(context.Background(), &auth.EnterpriseClaims{UserID: uuid.New().String()})

	err := fixture.usecase.Join(ctx, WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		RbacRole:    ownerRoleID,
		WorkspaceID: fixture.tenantID.String(),
	})
	require.ErrorIs(t, err, enterpriseerrors.ErrorCannotJoinAsOwner)
}

func TestWorkspaceUsecase_Join_PreservesExistingOwner(t *testing.T) {
	for _, role := range []string{"editor", "admin"} {
		t.Run(role, func(t *testing.T) {
			fixture := newWorkspaceJoinFixture(t)
			ctx := jwtctx.NewContext(t.Context(), &auth.EnterpriseClaims{UserID: uuid.NewString()})
			workspaceID := fixture.tenantID.String()
			require.NoError(t, fixture.usecase.repo.Join(ctx, fixture.memberID, account.AccountInWorkspace{
				TenantID: workspaceID,
				Role:     account.WorkspaceMemberRoleOwner.String(),
			}))
			roleID := uuid.NewString()
			fixture.fakeRBAC.roles = []*rbacclient.Role{{Id: roleID, RoleTag: role}}

			err := fixture.usecase.Join(ctx, WorkspaceJoinReq{
				Email:       fixture.memberEmail,
				RbacRole:    roleID,
				WorkspaceID: strings.ToUpper(workspaceID),
			})

			require.ErrorIs(t, err, enterpriseerrors.ErrorWorkspaceOwnerTransferRequired)
			require.Empty(t, fixture.fakeDify.joinCalls)
			require.Empty(t, fixture.fakeRBAC.replaceTargetID)
			owner, err := fixture.usecase.repo.GetTenantOwnerByTenantID(ctx, workspaceID)
			require.NoError(t, err)
			require.NotNil(t, owner)
			require.Equal(t, fixture.memberID, owner.ID)
		})
	}
}

func TestWorkspaceUsecase_Join_ArchivedWorkspaceUsesDownstreamError(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)
	ctx := jwtctx.NewContext(t.Context(), &auth.EnterpriseClaims{UserID: uuid.NewString()})
	workspaceID := fixture.tenantID.String()
	require.NoError(t, fixture.usecase.repo.Join(ctx, fixture.memberID, account.AccountInWorkspace{
		TenantID: workspaceID,
		Role:     account.WorkspaceMemberRoleOwner.String(),
	}))
	require.NoError(t, fixture.usecase.repo.Update(ctx, &workspace.Workspace{
		ID:     workspaceID,
		Name:   "Archived workspace",
		Status: workspace.WorkspaceStatusArchive.String(),
	}))
	fixture.fakeDify.joinErr = enterpriseerrors.ErrorWorkspaceNotFound

	for _, rbacRole := range []string{"", uuid.NewString()} {
		err := fixture.usecase.Join(ctx, WorkspaceJoinReq{
			Email:       fixture.memberEmail,
			WorkspaceID: workspaceID,
			Role:        account.WorkspaceMemberRoleEditor.String(),
			RbacRole:    rbacRole,
		})
		require.ErrorIs(t, err, fixture.fakeDify.joinErr)
	}
	require.Len(t, fixture.fakeDify.joinCalls, 2)
	require.Empty(t, fixture.fakeRBAC.replaceTargetID)
}

func TestWorkspaceUsecase_Join_RBACUnknownRoleAllowed(t *testing.T) {
	fixture := newWorkspaceJoinFixture(t)
	fixture.fakeRBAC.roles = nil // ListRoles returns empty; unknown id is fail-open
	ctx := jwtctx.NewContext(context.Background(), &auth.EnterpriseClaims{UserID: uuid.New().String()})

	err := fixture.usecase.Join(ctx, WorkspaceJoinReq{
		Email:       fixture.memberEmail,
		RbacRole:    uuid.New().String(),
		WorkspaceID: fixture.tenantID.String(),
	})
	require.NoError(t, err)
}
