package account

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"testing"
	"time"

	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemberRepo_ListAll_StablePaginationSharedCreatedAt(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := basedata.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := basedata.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repo := NewMemberRepo(difyClient, enterpriseClient, ds.GetDriver(), logger)

	const total, pageSize = 25, 10
	sharedTime := time.Now().UTC()
	want := make([]string, 0, total)
	for i := range total {
		acc, err := difyClient.DifyAccount.Create().
			SetEmail(fmt.Sprintf("user%02d@example.com", i)).
			SetName(fmt.Sprintf("user%02d", i)).
			SetStatus("active").
			SetPassword("password").
			SetPasswordSalt("salt").
			SetInterfaceLanguage("en-US").
			SetInterfaceTheme("light").
			SetTimezone("UTC").
			SetCreatedAt(sharedTime).
			SetLastActiveAt(sharedTime).
			SetUpdatedAt(sharedTime).
			SetInitializedAt(sharedTime).
			SetNillableAvatar(nil).
			Save(ctx)
		require.NoError(t, err)
		want = append(want, acc.ID.String())
	}
	sort.Strings(want)

	got := make([]string, 0, total)
	pages := (total + pageSize - 1) / pageSize
	for p := 1; p <= pages; p++ {
		opt := NewListOption(
			pagination.PageOption{PageNumber: int32(p), ResultPerPage: pageSize},
			&Selector{},
		)
		accounts, _, err := repo.ListAll(ctx, opt)
		require.NoError(t, err)
		for _, a := range accounts {
			got = append(got, a.ID)
		}
	}

	assert.Equal(t, want, got)
}
