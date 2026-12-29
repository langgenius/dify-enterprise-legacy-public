package workspace

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testFixture struct {
	repo     WorkspaceRepo
	tenantID uuid.UUID
	ownerID  uuid.UUID
}

func newTestFixture(t *testing.T) *testFixture {
	t.Helper()

	ctx := context.Background()
	testDataSource := testdb.NewUniqueTestDataSource()

	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(testDataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(testDataSource)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := NewWorkspaceRepo(enterpriseClient, difyClient, logger)
	now := time.Now().UTC()

	ownerAccount, err := difyClient.DifyAccount.Create().
		SetEmail("owner@example.com").
		SetName("Owner User").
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

	memberID := uuid.New()
	_, err = difyClient.DifyAccount.Create().
		SetID(memberID).
		SetEmail("member@example.com").
		SetName("Member User").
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

	tenant, err := difyClient.Tenant.Create().
		SetName("Test Workspace").
		SetStatus("normal").
		SetPlan("basic").
		SetCreatedAt(now).
		SetEncryptPublicKey("").
		SetCustomConfig("{}").
		SetUpdatedAt(now).
		Save(ctx)
	require.NoError(t, err)

	_, err = difyClient.TenantAccountJoin.Create().
		SetAccountID(ownerAccount.ID).
		SetTenantID(tenant.ID).
		SetRole(account.WorkspaceMemberRoleOwner.String()).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetInvitedBy(uuid.Nil).
		SetCurrent(true).
		Save(ctx)
	require.NoError(t, err)

	_, err = difyClient.TenantAccountJoin.Create().
		SetAccountID(memberID).
		SetTenantID(tenant.ID).
		SetRole("normal").
		SetCreatedAt(now).
		SetUpdatedAt(now).
		SetInvitedBy(uuid.Nil).
		SetCurrent(false).
		Save(ctx)
	require.NoError(t, err)

	return &testFixture{
		repo:     repo,
		tenantID: tenant.ID,
		ownerID:  ownerAccount.ID,
	}
}

func TestWorkspaceRepo_FindByID(t *testing.T) {
	fixture := newTestFixture(t)
	workspace, err := fixture.repo.FindByID(context.Background(), fixture.tenantID.String())
	assert.NoError(t, err)
	assert.NotNil(t, workspace)
	assert.Equal(t, fixture.tenantID.String(), workspace.ID)
	assert.Equal(t, fixture.ownerID.String(), workspace.Owner.ID)
}
