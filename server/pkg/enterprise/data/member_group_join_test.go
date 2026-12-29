package data

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/membergroupjoin"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemberGroupJoinRepo_FindAllByGroupIDWithCleanup_CleanupOrphanedJoin(t *testing.T) {
	ctx := context.Background()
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
	repo := NewMemberGroupJoinRepo(repoData, logger).(*memberGroupJoinRepo)

	group, err := repoData.enterpriseClient.MemberGroup.Create().
		SetName("g1").
		SetSortOrder(1).
		Save(ctx)
	require.NoError(t, err)

	now := time.Now().UTC()
	validAccount, err := repoData.difyClient.DifyAccount.Create().
		SetEmail("valid@example.com").
		SetName("valid").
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

	orphanAccountID := uuid.New()

	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().
		SetMemberGroupID(group.ID).
		SetAccountID(validAccount.ID).
		Save(ctx)
	require.NoError(t, err)
	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().
		SetMemberGroupID(group.ID).
		SetAccountID(orphanAccountID).
		Save(ctx)
	require.NoError(t, err)

	result, err := repo.FindAllByGroupIDWithCleanup(ctx, group.ID.String())
	require.NoError(t, err)
	require.Len(t, result, 1)
	assert.Equal(t, validAccount.ID.String(), result[0].ID)

	remaining, err := repoData.enterpriseClient.MemberGroupJoin.Query().
		Where(membergroupjoin.MemberGroupID(group.ID)).
		All(ctx)
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	assert.Equal(t, validAccount.ID, remaining[0].AccountID)
}

func TestMemberGroupJoinRepo_FindAllByGroupIDWithCleanup_EmptyGroupReturnsEmpty(t *testing.T) {
	ctx := context.Background()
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
	repo := NewMemberGroupJoinRepo(repoData, logger).(*memberGroupJoinRepo)

	group, err := repoData.enterpriseClient.MemberGroup.Create().
		SetName("empty-group").
		SetSortOrder(1).
		Save(ctx)
	require.NoError(t, err)

	result, err := repo.FindAllByGroupIDWithCleanup(ctx, group.ID.String())
	require.NoError(t, err)
	assert.Empty(t, result)
}

// SCIM can sync more groups than a single statement can bind (65535 on
// PostgreSQL and MySQL/TiDB, 32766 on SQLite).
func TestMemberGroupJoinRepo_BatchCountMembersByGroupIDs_MoreGroupsThanBindLimit(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()

	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := NewData(enterpriseClient, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)
	repo := NewMemberGroupJoinRepo(repoData, logger).(*memberGroupJoinRepo)

	groupIDs := make([]string, 70000)
	for i := range groupIDs {
		groupIDs[i] = uuid.NewString()
	}
	first, last := groupIDs[0], groupIDs[len(groupIDs)-1]
	for groupID, members := range map[string]int{first: 2, last: 1} {
		for range members {
			_, err = repoData.enterpriseClient.MemberGroupJoin.Create().
				SetMemberGroupID(uuid.MustParse(groupID)).
				SetAccountID(uuid.New()).
				Save(ctx)
			require.NoError(t, err)
		}
	}

	counts, err := repo.BatchCountMembersByGroupIDs(ctx, groupIDs)
	require.NoError(t, err)
	assert.Len(t, counts, len(groupIDs))
	assert.Equal(t, 2, counts[first])
	assert.Equal(t, 1, counts[last])
	assert.Equal(t, 0, counts[groupIDs[len(groupIDs)/2]])
}

func TestMemberGroupJoinRepo_FindAllByMemberIDs(t *testing.T) {
	ctx := context.Background()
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
	repo := NewMemberGroupJoinRepo(repoData, logger).(*memberGroupJoinRepo)

	g1, err := repoData.enterpriseClient.MemberGroup.Create().SetName("Alpha").SetSortOrder(1).Save(ctx)
	require.NoError(t, err)
	g2, err := repoData.enterpriseClient.MemberGroup.Create().SetName("Beta").SetSortOrder(2).Save(ctx)
	require.NoError(t, err)

	m1 := uuid.New()
	m2 := uuid.New()
	m3 := uuid.New()
	missingGroupID := uuid.New()
	t1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	// m1 has g1 (oldest), g2 (middle), duplicate g1 (newest), and an orphaned missing group
	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().SetMemberGroupID(g1.ID).SetAccountID(m1).SetCreatedAt(t1).Save(ctx)
	require.NoError(t, err)
	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().SetMemberGroupID(g2.ID).SetAccountID(m1).SetCreatedAt(t2).Save(ctx)
	require.NoError(t, err)
	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().SetMemberGroupID(g1.ID).SetAccountID(m1).SetCreatedAt(t3).Save(ctx)
	require.NoError(t, err)
	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().SetMemberGroupID(missingGroupID).SetAccountID(m1).SetCreatedAt(t3).Save(ctx)
	require.NoError(t, err)

	// m2 shares g2 with m1; m3 has no groups
	_, err = repoData.enterpriseClient.MemberGroupJoin.Create().SetMemberGroupID(g2.ID).SetAccountID(m2).SetCreatedAt(t2).Save(ctx)
	require.NoError(t, err)

	res, err := repo.FindAllByMemberIDs(ctx, []string{m1.String(), m2.String(), m3.String()})
	require.NoError(t, err)
	// Deduplicated in created_at DESC order: g1 (t3) first, then g2 (t2); missing group skipped.
	require.Len(t, res[m1.String()], 2)
	assert.Equal(t, g1.ID.String(), res[m1.String()][0].ID)
	assert.Equal(t, g2.ID.String(), res[m1.String()][1].ID)
	// Shared group for m2
	require.Len(t, res[m2.String()], 1)
	assert.Equal(t, g2.ID.String(), res[m2.String()][0].ID)
	// Empty for m3
	require.Empty(t, res[m3.String()])
}

func TestMemberGroupJoinRepo_FindAllByMemberIDs_ChunksOverBatchLimit(t *testing.T) {
	ctx := context.Background()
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
	repo := NewMemberGroupJoinRepo(repoData, logger).(*memberGroupJoinRepo)

	memberID := uuid.New()
	totalGroups := countMembersBatchSize + 5
	for i := range totalGroups {
		g, createErr := repoData.enterpriseClient.MemberGroup.Create().
			SetName("Group-" + uuid.NewString()[:8]).
			SetSortOrder(i).
			Save(ctx)
		require.NoError(t, createErr)
		_, createErr = repoData.enterpriseClient.MemberGroupJoin.Create().
			SetMemberGroupID(g.ID).
			SetAccountID(memberID).
			Save(ctx)
		require.NoError(t, createErr)
	}

	res, err := repo.FindAllByMemberIDs(ctx, []string{memberID.String()})
	require.NoError(t, err)
	require.Len(t, res[memberID.String()], totalGroups)
}
