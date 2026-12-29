package data

import (
	"context"
	stdErrors "errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	entgo "entgo.io/ent"
	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	enterprisebiz "github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type transferOwnershipFixture struct {
	repo         *adminWorkspaceMemberRepo
	repoData     *Data
	workspaceID  uuid.UUID
	fromMemberID uuid.UUID
	toMemberID   uuid.UUID
}

func TestAdminWorkspaceMemberRepo_TransferOwnership_Success(t *testing.T) {
	ctx := context.Background()
	fixture := newTransferOwnershipFixture(t, ctx)

	transfer, err := fixture.repo.TransferOwnership(
		ctx,
		fixture.workspaceID.String(),
		fixture.fromMemberID.String(),
		fixture.toMemberID.String(),
		account.WorkspaceMemberRoleAdmin.String(),
	)
	require.NoError(t, err)
	require.NotNil(t, transfer)

	assert.Equal(t, fixture.workspaceID.String(), transfer.PreviousOwner.WorkspaceID)
	assert.Equal(t, fixture.fromMemberID.String(), transfer.PreviousOwner.MemberID)
	assert.Equal(t, account.WorkspaceMemberRoleAdmin.String(), transfer.PreviousOwner.WorkspaceRole)
	assert.Equal(t, fixture.workspaceID.String(), transfer.NewOwner.WorkspaceID)
	assert.Equal(t, fixture.toMemberID.String(), transfer.NewOwner.MemberID)
	assert.Equal(t, account.WorkspaceMemberRoleOwner.String(), transfer.NewOwner.WorkspaceRole)

	assertWorkspaceMemberRole(t, ctx, fixture.repoData, fixture.workspaceID, fixture.fromMemberID, account.WorkspaceMemberRoleAdmin.String())
	assertWorkspaceMemberRole(t, ctx, fixture.repoData, fixture.workspaceID, fixture.toMemberID, account.WorkspaceMemberRoleOwner.String())
}

func TestAdminWorkspaceMemberRepo_TransferOwnership_FromNotOwner(t *testing.T) {
	ctx := context.Background()
	fixture := newTransferOwnershipFixture(t, ctx)

	_, err := fixture.repoData.difyClient.TenantAccountJoin.Update().
		Where(
			tenantaccountjoin.TenantID(fixture.workspaceID),
			tenantaccountjoin.AccountID(fixture.fromMemberID),
		).
		SetRole(account.WorkspaceMemberRoleNormal.String()).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	require.NoError(t, err)

	_, err = fixture.repo.TransferOwnership(
		ctx,
		fixture.workspaceID.String(),
		fixture.fromMemberID.String(),
		fixture.toMemberID.String(),
		account.WorkspaceMemberRoleAdmin.String(),
	)
	require.Error(t, err)
	assert.True(t, eerrors.ErrorWorkspaceOwnerTransferInvalid.Is(err))
}

func TestAdminWorkspaceMemberRepo_TransferOwnership_TargetNotFound(t *testing.T) {
	ctx := context.Background()
	fixture := newTransferOwnershipFixture(t, ctx)

	_, err := fixture.repo.TransferOwnership(
		ctx,
		fixture.workspaceID.String(),
		fixture.fromMemberID.String(),
		uuid.NewString(),
		account.WorkspaceMemberRoleAdmin.String(),
	)
	require.Error(t, err)
	assert.True(t, eerrors.ErrorWorkspaceOwnerTransferInvalid.Is(err))
}

func TestAdminWorkspaceMemberRepo_TransferOwnership_RollsBackWhenSecondUpdateFailsWithinCallerTx(t *testing.T) {
	ctx := context.Background()
	fixture := newTransferOwnershipFixture(t, ctx)

	// Repo-level transaction check:
	// verifies atomicity when TransferOwnership runs inside caller-managed tx.
	injectedErr := stdErrors.New("injected second update failure")
	var updateCount int32

	fixture.repoData.difyClient.Use(func(next entgo.Mutator) entgo.Mutator {
		return entgo.MutateFunc(func(ctx context.Context, m entgo.Mutation) (entgo.Value, error) {
			if m.Type() == dify_ent.TypeTenantAccountJoin && m.Op().Is(entgo.OpUpdate|entgo.OpUpdateOne) {
				if atomic.AddInt32(&updateCount, 1) == 2 {
					return nil, injectedErr
				}
			}
			return next.Mutate(ctx, m)
		})
	})

	err := basedata.WithTx(ctx, fixture.repo, func(ctx context.Context, txRepo enterprisebiz.AdminWorkspaceMemberRepo) error {
		_, txErr := txRepo.TransferOwnership(
			ctx,
			fixture.workspaceID.String(),
			fixture.fromMemberID.String(),
			fixture.toMemberID.String(),
			account.WorkspaceMemberRoleAdmin.String(),
		)
		return txErr
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, injectedErr)
	assert.EqualValues(t, 2, atomic.LoadInt32(&updateCount))

	assertWorkspaceMemberRole(t, ctx, fixture.repoData, fixture.workspaceID, fixture.fromMemberID, account.WorkspaceMemberRoleOwner.String())
	assertWorkspaceMemberRole(t, ctx, fixture.repoData, fixture.workspaceID, fixture.toMemberID, account.WorkspaceMemberRoleNormal.String())
}

func newTransferOwnershipFixture(t *testing.T, ctx context.Context) *transferOwnershipFixture {
	t.Helper()

	ds := testdb.NewTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := NewData(enterpriseClient, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)
	repo := NewAdminWorkspaceMemberRepo(repoData, logger).(*adminWorkspaceMemberRepo)

	now := time.Now().UTC()
	workspaceID := createTestWorkspace(t, ctx, repoData, now)
	fromMemberID := createTestDifyAccount(t, ctx, repoData, now, "owner")
	toMemberID := createTestDifyAccount(t, ctx, repoData, now, "member")

	_, err = repoData.difyClient.TenantAccountJoin.Create().
		SetTenantID(workspaceID).
		SetAccountID(fromMemberID).
		SetRole(account.WorkspaceMemberRoleOwner.String()).
		SetInvitedBy(uuid.Nil).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetCurrent(true).
		Save(ctx)
	require.NoError(t, err)

	_, err = repoData.difyClient.TenantAccountJoin.Create().
		SetTenantID(workspaceID).
		SetAccountID(toMemberID).
		SetRole(account.WorkspaceMemberRoleNormal.String()).
		SetInvitedBy(uuid.Nil).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetCurrent(false).
		Save(ctx)
	require.NoError(t, err)

	return &transferOwnershipFixture{
		repo:         repo,
		repoData:     repoData,
		workspaceID:  workspaceID,
		fromMemberID: fromMemberID,
		toMemberID:   toMemberID,
	}
}

// --- test helpers ---
// Keep test setup helpers local to this file to avoid helper-file sprawl.
func createTestWorkspace(t require.TestingT, ctx context.Context, repoData *Data, now time.Time) uuid.UUID {
	workspace, err := repoData.difyClient.Tenant.Create().
		SetName("workspace-" + uuid.NewString()).
		SetStatus("normal").
		SetPlan("basic").
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetEncryptPublicKey("").
		SetCustomConfig("{}").
		Save(ctx)
	require.NoError(t, err)
	return workspace.ID
}

func createTestDifyAccount(t require.TestingT, ctx context.Context, repoData *Data, now time.Time, prefix string) uuid.UUID {
	accountRecord, err := repoData.difyClient.DifyAccount.Create().
		SetEmail(prefix + "-" + uuid.NewString() + "@example.com").
		SetName(prefix + "-name").
		SetStatus("active").
		SetPassword("password").
		SetPasswordSalt("salt").
		SetInterfaceLanguage("en-US").
		SetInterfaceTheme("light").
		SetTimezone("UTC").
		SetCreatedAt(now).
		SetLastActiveAt(now).
		SetUpdatedAt(now).
		SetInitializedAt(now).
		SetNillableAvatar(nil).
		Save(ctx)
	require.NoError(t, err)
	return accountRecord.ID
}

func assertWorkspaceMemberRole(t require.TestingT, ctx context.Context, repoData *Data, workspaceID, memberID uuid.UUID, expectedRole string) {
	join, err := repoData.difyClient.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(workspaceID), tenantaccountjoin.AccountID(memberID)).
		First(ctx)
	require.NoError(t, err)
	assert.Equal(t, expectedRole, join.Role)
}

func TestAdminWorkspaceMemberRepo_UpdateRoleGuardsMembershipAndOwner(t *testing.T) {
	ctx := t.Context()
	f := newTransferOwnershipFixture(t, ctx)
	current, err := f.repo.FindByWorkspaceIDAndMemberID(ctx, f.workspaceID.String(), f.toMemberID.String())
	require.NoError(t, err)
	stale := *current
	stale.JoinID = uuid.NewString()
	_, err = f.repo.UpdateRole(ctx, &stale, "admin")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberRoleConflict)

	admin, err := f.repo.UpdateRole(ctx, current, "admin")
	require.NoError(t, err)
	require.Equal(t, current.JoinID, admin.JoinID)
	_, err = f.repo.TransferOwnership(ctx, f.workspaceID.String(), f.fromMemberID.String(), f.toMemberID.String(), "normal")
	require.NoError(t, err)
	_, err = f.repo.UpdateRole(ctx, admin, "normal")
	require.ErrorIs(t, err, eerrors.ErrorWorkspaceMemberRoleConflict)
	assertWorkspaceMemberRole(t, ctx, f.repoData, f.workspaceID, f.toMemberID, "owner")
}
