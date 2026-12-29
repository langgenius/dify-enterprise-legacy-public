package workspace

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/require"
)

// createMemberJoin creates a DifyAccount and its tenant_account_joins row
// with the given role. Shared by newTransferRepoFixture's two members so the
// account boilerplate isn't duplicated.
func createMemberJoin(t *testing.T, difyClient *dify_ent.Client, tenantID, accountID uuid.UUID, role string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()

	_, err := difyClient.DifyAccount.Create().
		SetID(accountID).
		SetEmail(accountID.String() + "@example.com").
		SetName("account-" + accountID.String()).
		SetStatus("active").
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("America/New_York").
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetInitializedAt(now).
		SetNillableAvatar(nil).
		Save(ctx)
	require.NoError(t, err)

	_, err = difyClient.TenantAccountJoin.Create().
		SetTenantID(tenantID).SetAccountID(accountID).SetRole(role).
		SetCreatedAt(now).SetUpdatedAt(now).SetInvitedBy(uuid.Nil).Save(ctx)
	require.NoError(t, err)
}

func newTransferRepoFixture(t *testing.T) (*workspaceRepo, uuid.UUID, uuid.UUID, uuid.UUID) {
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
	repo := NewWorkspaceRepo(enterpriseClient, difyClient, logger).(*workspaceRepo)

	now := time.Now().UTC()
	tenant, err := difyClient.Tenant.Create().
		SetName("t").SetStatus("normal").SetPlan("basic").
		SetCreatedAt(now).SetUpdatedAt(now).
		SetEncryptPublicKey("").SetCustomConfig("{}").Save(ctx)
	require.NoError(t, err)

	oldID, newID := uuid.New(), uuid.New()
	createMemberJoin(t, difyClient, tenant.ID, oldID, account.WorkspaceMemberRoleOwner.String())
	createMemberJoin(t, difyClient, tenant.ID, newID, account.WorkspaceMemberRoleNormal.String())
	return repo, tenant.ID, oldID, newID
}

func roleOf(t *testing.T, repo *workspaceRepo, tenant, acc uuid.UUID) string {
	t.Helper()
	j, err := repo.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(tenant), tenantaccountjoin.AccountID(acc)).First(context.Background())
	require.NoError(t, err)
	return j.Role
}

func TestTransferOwnerRole_Swaps(t *testing.T) {
	repo, tenant, oldID, newID := newTransferRepoFixture(t)

	prevRole, err := repo.TransferOwnerRole(context.Background(), TransferOwnerRoleParams{
		WorkspaceID: tenant.String(), FromOwnerID: oldID.String(), NewOwnerID: newID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), prevRole)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), roleOf(t, repo, tenant, oldID))
	require.Equal(t, account.WorkspaceMemberRoleOwner.String(), roleOf(t, repo, tenant, newID))
}

// A failed transfer is reverted by swapping back with FromNewRole set to the
// role the new owner held before, so an admin target is not silently demoted.
func TestTransferOwnerRole_RevertRestoresTargetPreviousRole(t *testing.T) {
	repo, tenant, oldID, _ := newTransferRepoFixture(t)
	adminID := uuid.New()
	createMemberJoin(t, repo.difyClient, tenant, adminID, account.WorkspaceMemberRoleAdmin.String())

	prevRole, err := repo.TransferOwnerRole(context.Background(), TransferOwnerRoleParams{
		WorkspaceID: tenant.String(), FromOwnerID: oldID.String(), NewOwnerID: adminID.String(),
	})
	require.NoError(t, err)
	require.Equal(t, account.WorkspaceMemberRoleAdmin.String(), prevRole)

	_, err = repo.TransferOwnerRole(context.Background(), TransferOwnerRoleParams{
		WorkspaceID: tenant.String(), FromOwnerID: adminID.String(), NewOwnerID: oldID.String(),
		FromNewRole: prevRole,
	})
	require.NoError(t, err)
	require.Equal(t, account.WorkspaceMemberRoleOwner.String(), roleOf(t, repo, tenant, oldID))
	require.Equal(t, account.WorkspaceMemberRoleAdmin.String(), roleOf(t, repo, tenant, adminID))
}

func TestTransferOwnerRole_WithinCallerTxCommits(t *testing.T) {
	repo, tenant, oldID, newID := newTransferRepoFixture(t)

	var prevRole string
	err := data.WithTx(context.Background(), repo, func(ctx context.Context, txRepo OwnerRoleTransferRepo) error {
		var txErr error
		prevRole, txErr = txRepo.TransferOwnerRole(ctx, TransferOwnerRoleParams{
			WorkspaceID: tenant.String(), FromOwnerID: oldID.String(), NewOwnerID: newID.String(),
		})
		return txErr
	})
	require.NoError(t, err)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), prevRole)
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), roleOf(t, repo, tenant, oldID))
	require.Equal(t, account.WorkspaceMemberRoleOwner.String(), roleOf(t, repo, tenant, newID))
}

func TestTransferOwnerRole_RollsBackWhenCallerTxFails(t *testing.T) {
	repo, tenant, oldID, newID := newTransferRepoFixture(t)

	sentinel := errors.New("caller aborted after swap")
	err := data.WithTx(context.Background(), repo, func(ctx context.Context, txRepo OwnerRoleTransferRepo) error {
		if _, txErr := txRepo.TransferOwnerRole(ctx, TransferOwnerRoleParams{
			WorkspaceID: tenant.String(), FromOwnerID: oldID.String(), NewOwnerID: newID.String(),
		}); txErr != nil {
			return txErr
		}
		return sentinel
	})
	require.ErrorIs(t, err, sentinel)
	require.Equal(t, account.WorkspaceMemberRoleOwner.String(), roleOf(t, repo, tenant, oldID))
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), roleOf(t, repo, tenant, newID))
}

func TestTransferOwnerRole_StaleOwnerRejected(t *testing.T) {
	repo, tenant, oldID, newID := newTransferRepoFixture(t)
	wrongOld := uuid.New().String() // not the current owner, has no tenant_account_joins row

	_, err := repo.TransferOwnerRole(context.Background(), TransferOwnerRoleParams{
		WorkspaceID: tenant.String(), FromOwnerID: wrongOld, NewOwnerID: newID.String(),
	})
	require.True(t, errors.Is(err, ErrOwnerChanged))

	// Rejected transfer must leave state unchanged: nothing was written.
	require.Equal(t, account.WorkspaceMemberRoleOwner.String(), roleOf(t, repo, tenant, oldID))
	require.Equal(t, account.WorkspaceMemberRoleNormal.String(), roleOf(t, repo, tenant, newID))
}
