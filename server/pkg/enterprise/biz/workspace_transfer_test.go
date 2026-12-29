package biz

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	enterpriseerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/require"
)

type transferFixture struct {
	usecase   *WorkspaceUsecase
	tenantID  uuid.UUID
	oldID     string
	newID     string
	fakeOwner *fakeOwnerClient
}

func newTransferFixture(t *testing.T) *transferFixture {
	t.Helper()
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := workspace.NewWorkspaceRepo(enterpriseClient, difyClient, logger)
	memberRepo := account.NewMemberRepo(difyClient, enterpriseClient, common.EnginePostgres, logger)

	now := time.Now().UTC()
	tenant, err := difyClient.Tenant.Create().
		SetName("t").SetStatus("normal").SetPlan("basic").
		SetCreatedAt(now).SetUpdatedAt(now).SetEncryptPublicKey("").SetCustomConfig("{}").Save(ctx)
	require.NoError(t, err)

	old, new := uuid.New(), uuid.New()
	for i, a := range []struct {
		id   uuid.UUID
		role string
	}{{old, account.WorkspaceMemberRoleOwner.String()}, {new, account.WorkspaceMemberRoleNormal.String()}} {
		_, err = difyClient.DifyAccount.Create().
			SetID(a.id).SetEmail(a.id.String() + "@x.com").SetName("u").SetStatus("active").
			SetPassword("p").SetPasswordSalt("s").SetInterfaceLanguage("en-US").
			SetInterfaceTheme("light").SetTimezone("UTC").
			SetCreatedAt(now).SetLastActiveAt(now).SetUpdatedAt(now).SetInitializedAt(now).SetNillableAvatar(nil).Save(ctx)
		require.NoError(t, err)
		_, err = difyClient.TenantAccountJoin.Create().
			SetTenantID(tenant.ID).SetAccountID(a.id).SetRole(a.role).
			SetCreatedAt(now.Add(time.Duration(i) * time.Second)).SetUpdatedAt(now).SetInvitedBy(uuid.Nil).Save(ctx)
		require.NoError(t, err)
	}

	f := &fakeOwnerClient{}
	return &transferFixture{
		usecase: &WorkspaceUsecase{
			repo: repo, memberRepo: memberRepo, rbacOwner: f, logger: logger,
		},
		tenantID: tenant.ID, oldID: old.String(), newID: new.String(), fakeOwner: f,
	}
}

func (f *transferFixture) currentOwner(t *testing.T) string {
	t.Helper()
	owner, err := f.usecase.repo.GetTenantOwnerByTenantID(context.Background(), f.tenantID.String())
	require.NoError(t, err)
	return owner.ID
}

func (f *transferFixture) req() TransferOwnershipReq {
	return TransferOwnershipReq{WorkspaceID: f.tenantID.String(), FromOwnerID: f.oldID, NewOwnerID: f.newID}
}

func TestTransferOwnership_CoreSwap_RBACDisabled(t *testing.T) {
	t.Setenv(envRBACEnabled, "false")
	f := newTransferFixture(t)

	err := f.usecase.TransferOwnership(context.Background(), f.req())
	require.NoError(t, err)
	require.Empty(t, f.fakeOwner.transferCalls) // no RBAC overlay when disabled
	require.Equal(t, f.newID, f.currentOwner(t))
}

func TestTransferOwnership_RBACOverlayInvoked(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	f := newTransferFixture(t)

	err := f.usecase.TransferOwnership(context.Background(), f.req())
	require.NoError(t, err)
	require.Equal(t, []transferCall{{tenantID: f.tenantID.String(), oldID: f.oldID, newID: f.newID}}, f.fakeOwner.transferCalls)
	require.Equal(t, f.newID, f.currentOwner(t))
}

// All-or-nothing: an RBAC failure reverts the core swap and returns an error, so
// the workspace owner is left unchanged.
func TestTransferOwnership_RBACFailure_RevertsCoreAndErrors(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	f := newTransferFixture(t)
	f.fakeOwner.transferErr = errors.New("rbac down")

	err := f.usecase.TransferOwnership(context.Background(), f.req())
	require.Error(t, err)
	require.Len(t, f.fakeOwner.transferCalls, 1)
	require.Equal(t, f.oldID, f.currentOwner(t)) // core swap reverted; owner unchanged
}

// After a failed transfer the state is clean, so retrying the identical request
// succeeds.
func TestTransferOwnership_RetryAfterRBACFailure_Succeeds(t *testing.T) {
	t.Setenv(envRBACEnabled, "true")
	f := newTransferFixture(t)
	f.fakeOwner.transferErr = errors.New("rbac down")
	require.Error(t, f.usecase.TransferOwnership(context.Background(), f.req()))
	require.Equal(t, f.oldID, f.currentOwner(t))

	f.fakeOwner.transferErr = nil
	require.NoError(t, f.usecase.TransferOwnership(context.Background(), f.req()))
	require.Equal(t, f.newID, f.currentOwner(t))
}

func TestTransferOwnership_SameMemberRejected(t *testing.T) {
	f := newTransferFixture(t)
	err := f.usecase.TransferOwnership(context.Background(), TransferOwnershipReq{
		WorkspaceID: f.tenantID.String(), FromOwnerID: f.oldID, NewOwnerID: f.oldID,
	})
	require.ErrorIs(t, err, enterpriseerrors.ErrorWorkspaceOwnerTransferSameMember)
}

func TestTransferOwnership_WrongFromRejected(t *testing.T) {
	f := newTransferFixture(t)
	err := f.usecase.TransferOwnership(context.Background(), TransferOwnershipReq{
		WorkspaceID: f.tenantID.String(), FromOwnerID: uuid.New().String(), NewOwnerID: f.newID,
	})
	require.ErrorIs(t, err, enterpriseerrors.ErrorWorkspaceOwnerTransferFromNotOwner)
	require.Equal(t, f.oldID, f.currentOwner(t)) // unchanged
}

func TestTransferOwnership_NonMemberRejected(t *testing.T) {
	f := newTransferFixture(t)
	err := f.usecase.TransferOwnership(context.Background(), TransferOwnershipReq{
		WorkspaceID: f.tenantID.String(), FromOwnerID: f.oldID, NewOwnerID: uuid.New().String(),
	})
	require.ErrorIs(t, err, enterpriseerrors.ErrorWorkspaceOwnerTransferTargetNotFound)
}
