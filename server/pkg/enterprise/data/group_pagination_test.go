package data

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestData(t *testing.T) *Data {
	t.Helper()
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
	return repoData
}

// assertPagesEqual walks every page and asserts the concatenation equals want.
// With shared created_at, only the id tiebreaker makes this order deterministic.
func assertPagesEqual(t *testing.T, total, pageSize int, want []string, fetch func(page int) []string) {
	t.Helper()
	got := make([]string, 0, total)
	pages := (total + pageSize - 1) / pageSize
	for p := 1; p <= pages; p++ {
		got = append(got, fetch(p)...)
	}
	assert.Equal(t, want, got)
}

func TestMemberGroupRepo_List_StablePaginationSharedCreatedAt(t *testing.T) {
	ctx := context.Background()
	repoData := newTestData(t)
	repo := NewMemberGroupRepo(repoData, slog.New(slog.NewTextHandler(io.Discard, nil))).(*memberGroupRepo)

	const total, pageSize = 25, 10
	sharedTime := time.Now().UTC()
	want := make([]string, 0, total)
	for i := range total {
		g, err := repoData.enterpriseClient.MemberGroup.Create().
			SetName(fmt.Sprintf("group-%02d", i)).
			SetSortOrder(1).
			SetCreatedAt(sharedTime).
			Save(ctx)
		require.NoError(t, err)
		want = append(want, g.ID.String())
	}
	sort.Strings(want)

	assertPagesEqual(t, total, pageSize, want, func(page int) []string {
		groups, err := repo.List(ctx, nil, (page-1)*pageSize, pageSize)
		require.NoError(t, err)
		ids := make([]string, len(groups))
		for i, g := range groups {
			ids[i] = g.ID
		}
		return ids
	})
}

func TestAdminGroupMemberRepo_List_StablePaginationSharedCreatedAt(t *testing.T) {
	ctx := context.Background()
	repoData := newTestData(t)
	repo := NewAdminGroupMemberRepo(repoData, slog.New(slog.NewTextHandler(io.Discard, nil)))

	group, err := repoData.enterpriseClient.MemberGroup.Create().
		SetName("g1").
		SetSortOrder(1).
		Save(ctx)
	require.NoError(t, err)

	const total, pageSize = 25, 10
	sharedTime := time.Now().UTC()
	type join struct{ joinID, accountID string }
	joins := make([]join, 0, total)
	for range total {
		accountID := uuid.New()
		row, err := repoData.enterpriseClient.MemberGroupJoin.Create().
			SetMemberGroupID(group.ID).
			SetAccountID(accountID).
			SetCreatedAt(sharedTime).
			Save(ctx)
		require.NoError(t, err)
		joins = append(joins, join{joinID: row.ID.String(), accountID: accountID.String()})
	}
	sort.Slice(joins, func(i, j int) bool { return joins[i].joinID < joins[j].joinID })
	want := make([]string, len(joins))
	for i, j := range joins {
		want[i] = j.accountID
	}

	assertPagesEqual(t, total, pageSize, want, func(page int) []string {
		opt := biz.NewListOption(
			pagination.PageOption{PageNumber: int32(page), ResultPerPage: pageSize},
			&biz.Selector{GroupID: group.ID.String()},
		)
		members, _, err := repo.List(ctx, opt)
		require.NoError(t, err)
		ids := make([]string, len(members))
		for i, m := range members {
			ids[i] = m.MemberID
		}
		return ids
	})
}
