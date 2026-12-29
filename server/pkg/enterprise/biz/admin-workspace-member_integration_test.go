package biz_test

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
	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/dify/ent/tenantaccountjoin"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	enterprisedata "github.com/langgenius/dify-enterprise/pkg/enterprise/data"
	eerrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type transferOwnershipIntegrationFixture struct {
	uc           *biz.AdminWorkspaceMemberUsecase
	difyClient   *dify_ent.Client
	workspaceID  uuid.UUID
	fromMemberID uuid.UUID
	toMemberID   uuid.UUID
}

func TestAdminWorkspaceMemberUsecase_TransferOwnership_IntegrationSuccess(t *testing.T) {
	ctx := context.Background()
	fixture := newTransferOwnershipIntegrationFixture(t, ctx)

	transfer, err := fixture.uc.TransferOwnership(
		ctx,
		fixture.workspaceID.String(),
		fixture.fromMemberID.String(),
		fixture.toMemberID.String(),
		"",
	)
	require.NoError(t, err)
	require.NotNil(t, transfer)

	assert.Equal(t, fixture.workspaceID.String(), transfer.PreviousOwner.WorkspaceID)
	assert.Equal(t, fixture.fromMemberID.String(), transfer.PreviousOwner.MemberID)
	assert.Equal(t, account.WorkspaceMemberRoleNormal.String(), transfer.PreviousOwner.WorkspaceRole)
	assert.Equal(t, fixture.workspaceID.String(), transfer.NewOwner.WorkspaceID)
	assert.Equal(t, fixture.toMemberID.String(), transfer.NewOwner.MemberID)
	assert.Equal(t, account.WorkspaceMemberRoleOwner.String(), transfer.NewOwner.WorkspaceRole)

	assertWorkspaceRole(t, ctx, fixture.difyClient, fixture.workspaceID, fixture.fromMemberID, account.WorkspaceMemberRoleNormal.String())
	assertWorkspaceRole(t, ctx, fixture.difyClient, fixture.workspaceID, fixture.toMemberID, account.WorkspaceMemberRoleOwner.String())
}

func TestAdminWorkspaceMemberUsecase_TransferOwnership_IntegrationRollbackOnSecondUpdateFailure(t *testing.T) {
	ctx := context.Background()
	fixture := newTransferOwnershipIntegrationFixture(t, ctx)

	// Usecase-level integration check:
	// verifies tx rollback semantics and error mapping at biz boundary.
	injectedErr := stdErrors.New("injected second update failure")
	var updateCount int32

	fixture.difyClient.Use(func(next entgo.Mutator) entgo.Mutator {
		return entgo.MutateFunc(func(ctx context.Context, m entgo.Mutation) (entgo.Value, error) {
			if m.Type() == dify_ent.TypeTenantAccountJoin && m.Op().Is(entgo.OpUpdate|entgo.OpUpdateOne) {
				if atomic.AddInt32(&updateCount, 1) == 2 {
					return nil, injectedErr
				}
			}
			return next.Mutate(ctx, m)
		})
	})

	_, err := fixture.uc.TransferOwnership(
		ctx,
		fixture.workspaceID.String(),
		fixture.fromMemberID.String(),
		fixture.toMemberID.String(),
		account.WorkspaceMemberRoleAdmin.String(),
	)
	require.Error(t, err)
	assert.True(t, eerrors.ErrorInternal.Is(err))
	assert.EqualValues(t, 2, atomic.LoadInt32(&updateCount))

	assertWorkspaceRole(t, ctx, fixture.difyClient, fixture.workspaceID, fixture.fromMemberID, account.WorkspaceMemberRoleOwner.String())
	assertWorkspaceRole(t, ctx, fixture.difyClient, fixture.workspaceID, fixture.toMemberID, account.WorkspaceMemberRoleEditor.String())
}

func newTransferOwnershipIntegrationFixture(t *testing.T, ctx context.Context) *transferOwnershipIntegrationFixture {
	t.Helper()

	ds := testdb.NewTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	difyEntClient := (*dify_ent.Client)(difyClient)

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := enterprisedata.NewData(enterpriseClient, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)

	workspaceMemberRepo := enterprisedata.NewAdminWorkspaceMemberRepo(repoData, logger)
	workspaceRepo := enterprisedata.NewAdminWorkspaceRepo(repoData, logger)
	memberRepo := enterprisedata.NewAdminMemberRepo(repoData, logger)
	serverConf := &conf.Server{
		Dify: &conf.Server_Dify{
			Endpoint: "http://localhost",
			ApiKey:   "test-api-key",
		},
	}
	uc := biz.NewAdminWorkspaceMemberUsecase(
		workspaceMemberRepo,
		workspaceRepo,
		memberRepo,
		nil,
		nil,
		logger,
		serverConf,
		nil,
	)

	now := time.Now().UTC()
	workspaceID := createIntegrationWorkspace(t, ctx, difyEntClient, now)
	fromMemberID := createIntegrationDifyAccount(t, ctx, difyEntClient, now, "owner")
	toMemberID := createIntegrationDifyAccount(t, ctx, difyEntClient, now, "member")

	_, err = difyEntClient.TenantAccountJoin.Create().
		SetTenantID(workspaceID).
		SetAccountID(fromMemberID).
		SetRole(account.WorkspaceMemberRoleOwner.String()).
		SetInvitedBy(uuid.Nil).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetCurrent(true).
		Save(ctx)
	require.NoError(t, err)

	_, err = difyEntClient.TenantAccountJoin.Create().
		SetTenantID(workspaceID).
		SetAccountID(toMemberID).
		SetRole(account.WorkspaceMemberRoleEditor.String()).
		SetInvitedBy(uuid.Nil).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetCurrent(false).
		Save(ctx)
	require.NoError(t, err)

	return &transferOwnershipIntegrationFixture{
		uc:           uc,
		difyClient:   difyEntClient,
		workspaceID:  workspaceID,
		fromMemberID: fromMemberID,
		toMemberID:   toMemberID,
	}
}

// --- test helpers ---
// Keep test setup helpers local to this file to avoid helper-file sprawl.
func createIntegrationWorkspace(t require.TestingT, ctx context.Context, client *dify_ent.Client, now time.Time) uuid.UUID {
	workspace, err := client.Tenant.Create().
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

func createIntegrationDifyAccount(t require.TestingT, ctx context.Context, client *dify_ent.Client, now time.Time, prefix string) uuid.UUID {
	accountRecord, err := client.DifyAccount.Create().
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

func assertWorkspaceRole(t require.TestingT, ctx context.Context, client *dify_ent.Client, workspaceID, memberID uuid.UUID, expectedRole string) {
	join, err := client.TenantAccountJoin.Query().
		Where(tenantaccountjoin.TenantID(workspaceID), tenantaccountjoin.AccountID(memberID)).
		First(ctx)
	require.NoError(t, err)
	assert.Equal(t, expectedRole, join.Role)
}
