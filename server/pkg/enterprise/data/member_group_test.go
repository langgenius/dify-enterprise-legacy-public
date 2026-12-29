package data

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func TestMemberGroupRepo_ConvertMemberGroupToGroupData_GroupSize(t *testing.T) {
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

	repo := NewMemberGroupRepo(repoData, logger)

	group, err := repo.Create(ctx, &biz.MemberGroupFields{
		Name:  new("engineering"),
		Order: new(0),
	})
	require.NoError(t, err)

	groupUUID := uuid.MustParse(group.ID)
	for range 2 {
		_, err = repoData.enterpriseClient.MemberGroupJoin.Create().
			SetMemberGroupID(groupUUID).
			SetAccountID(uuid.New()).
			Save(ctx)
		require.NoError(t, err)
	}

	groupData, err := repo.ConvertMemberGroupToGroupData(ctx, group)
	require.NoError(t, err)
	assert.Equal(t, group.ID, groupData.ID)
	assert.Equal(t, "engineering", groupData.Name)
	assert.Equal(t, 2, groupData.GroupSize)
}
