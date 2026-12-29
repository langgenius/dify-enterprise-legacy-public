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
	"github.com/stretchr/testify/require"
)

func TestSortAccountWorkspaces_DeterministicNameAndIDAsc(t *testing.T) {
	items := []*account.AccountInWorkspace{
		{TenantID: "22222222-2222-2222-2222-222222222222", TenantName: "Beta"},
		{TenantID: "33333333-3333-3333-3333-333333333333", TenantName: "Alpha"},
		{TenantID: "11111111-1111-1111-1111-111111111111", TenantName: "Alpha"},
	}
	sortAccountWorkspaces(items)

	require.Equal(t, []string{
		"11111111-1111-1111-1111-111111111111",
		"33333333-3333-3333-3333-333333333333",
		"22222222-2222-2222-2222-222222222222",
	}, []string{items[0].TenantID, items[1].TenantID, items[2].TenantID})
}

func TestWorkspaceRepo_FindByAccountIDs_BatchOwnershipAndDeterministicSort(t *testing.T) {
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

	createAccount := func(email string) uuid.UUID {
		acc, createErr := difyClient.DifyAccount.Create().
			SetEmail(email).
			SetName(email).
			SetStatus("active").
			SetPassword("pw").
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
		require.NoError(t, createErr)
		return acc.ID
	}

	createTenant := func(id uuid.UUID, name, status string) {
		_, createErr := difyClient.Tenant.Create().
			SetID(id).
			SetName(name).
			SetStatus(status).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			SetPlan("basic").
			SetEncryptPublicKey("pk").
			SetCustomConfig("{}").
			Save(ctx)
		require.NoError(t, createErr)
	}

	accArchivedOwner := createAccount("archived-owner@example.com")
	accNormalMember := createAccount("normal-member@example.com")
	accNoWorkspaces := createAccount("lonely@example.com")

	wsAlphaLow := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	wsAlphaHigh := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	wsBeta := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	wsArchived := uuid.MustParse("44444444-4444-4444-4444-444444444444")

	createTenant(wsBeta, "Beta", "normal")
	createTenant(wsAlphaHigh, "Alpha", "normal")
	createTenant(wsAlphaLow, "Alpha", "normal")
	createTenant(wsArchived, "Archived WS", "archive")

	// accArchivedOwner owns only an archived workspace, plus is normal member in Beta & both Alphas
	require.NoError(t, repo.Join(ctx, accArchivedOwner.String(), account.AccountInWorkspace{TenantID: wsArchived.String(), Role: "owner"}))
	require.NoError(t, repo.Join(ctx, accArchivedOwner.String(), account.AccountInWorkspace{TenantID: wsBeta.String(), Role: "normal"}))
	require.NoError(t, repo.Join(ctx, accArchivedOwner.String(), account.AccountInWorkspace{TenantID: wsAlphaHigh.String(), Role: "editor"}))
	require.NoError(t, repo.Join(ctx, accArchivedOwner.String(), account.AccountInWorkspace{TenantID: wsAlphaLow.String(), Role: "admin"}))

	// accNormalMember is only an admin in Beta
	require.NoError(t, repo.Join(ctx, accNormalMember.String(), account.AccountInWorkspace{TenantID: wsBeta.String(), Role: "admin"}))

	summaries, err := repo.FindByAccountIDs(ctx, []string{
		accArchivedOwner.String(),
		accNormalMember.String(),
		accNoWorkspaces.String(),
	})
	require.NoError(t, err)
	require.Len(t, summaries, 3)

	// Archived owner still gets OwnsAnyWorkspace=true while Workspaces lists only normal workspaces sorted deterministically
	s1 := summaries[accArchivedOwner.String()]
	require.NotNil(t, s1)
	require.True(t, s1.OwnsAnyWorkspace)
	require.Len(t, s1.Workspaces, 3)
	require.Equal(t, []string{wsAlphaLow.String(), wsAlphaHigh.String(), wsBeta.String()}, []string{
		s1.Workspaces[0].TenantID,
		s1.Workspaces[1].TenantID,
		s1.Workspaces[2].TenantID,
	})

	// FindByAccountID must match the exact same deterministic order
	single, err := repo.FindByAccountID(ctx, accArchivedOwner.String())
	require.NoError(t, err)
	require.Len(t, single, 3)
	require.Equal(t, []string{wsAlphaLow.String(), wsAlphaHigh.String(), wsBeta.String()}, []string{
		single[0].TenantID,
		single[1].TenantID,
		single[2].TenantID,
	})

	s2 := summaries[accNormalMember.String()]
	require.NotNil(t, s2)
	require.False(t, s2.OwnsAnyWorkspace)
	require.Len(t, s2.Workspaces, 1)
	require.Equal(t, wsBeta.String(), s2.Workspaces[0].TenantID)

	s3 := summaries[accNoWorkspaces.String()]
	require.NotNil(t, s3)
	require.False(t, s3.OwnsAnyWorkspace)
	require.Empty(t, s3.Workspaces)
}

func TestWorkspaceRepo_FindByAccountIDs_ChunksOverBatchLimit(t *testing.T) {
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

	acc, err := difyClient.DifyAccount.Create().
		SetEmail("many-workspaces@example.com").
		SetName("Many Workspaces").
		SetStatus("active").
		SetPassword("pw").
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

	totalNormal := tenantLookupBatchSize + 5
	for i := range totalNormal {
		tid := uuid.New()
		_, createErr := difyClient.Tenant.Create().
			SetID(tid).
			SetName("WS-" + tid.String()[:8]).
			SetStatus("normal").
			SetCreatedAt(now).
			SetUpdatedAt(now).
			SetPlan("basic").
			SetEncryptPublicKey("pk").
			SetCustomConfig("{}").
			Save(ctx)
		require.NoError(t, createErr)
		role := "normal"
		if i == totalNormal-1 {
			role = "owner"
		}
		require.NoError(t, repo.Join(ctx, acc.ID.String(), account.AccountInWorkspace{
			TenantID: tid.String(),
			Role:     role,
		}))
	}

	summaries, err := repo.FindByAccountIDs(ctx, []string{acc.ID.String()})
	require.NoError(t, err)
	require.True(t, summaries[acc.ID.String()].OwnsAnyWorkspace)
	require.Len(t, summaries[acc.ID.String()].Workspaces, totalNormal)

	single, err := repo.FindByAccountID(ctx, acc.ID.String())
	require.NoError(t, err)
	require.Len(t, single, totalNormal)
}
