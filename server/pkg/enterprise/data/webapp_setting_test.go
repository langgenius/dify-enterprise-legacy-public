package data

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	"github.com/langgenius/dify-enterprise/test/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestWebAppSettingRepo(t *testing.T) (biz.WebAppSettingRepo, *Data) {
	t.Helper()

	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	repoData, err := NewData(enterpriseClient, difyClient, ds.GetDriver(), logger)
	require.NoError(t, err)
	return NewWebAppSettingRepo(repoData, logger), repoData
}

func createWebAppSetting(t *testing.T, ctx context.Context, repo biz.WebAppSettingRepo, accessMode access.Mode) string {
	t.Helper()
	appID := uuid.NewString()
	require.NoError(t, repo.SaveAccess(ctx, &biz.WebAppAccess{AppID: appID, AppCode: "code-" + appID[:8], Mode: accessMode}))
	return appID
}

func TestListAppIDsByAccessModes_FiltersBySet(t *testing.T) {
	ctx := context.Background()
	repo, _ := newTestWebAppSettingRepo(t)

	publicID := createWebAppSetting(t, ctx, repo, access.ModePublic)
	ssoID := createWebAppSetting(t, ctx, repo, access.ModeSSOVerified)
	_ = createWebAppSetting(t, ctx, repo, access.ModePrivate)

	got, err := repo.ListAppIDsByAccessModes(ctx, []access.Mode{
		access.ModePublic,
		access.ModeSSOVerified,
	})
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{publicID, ssoID}, got)
}

func TestListAppIDsByAccessModes_EmptyModes(t *testing.T) {
	ctx := context.Background()
	repo, _ := newTestWebAppSettingRepo(t)

	createWebAppSetting(t, ctx, repo, access.ModePublic)

	got, err := repo.ListAppIDsByAccessModes(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, got)

	got, err = repo.ListAppIDsByAccessModes(ctx, []access.Mode{})
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestListAppIDsByAccessModes_NoMatch(t *testing.T) {
	ctx := context.Background()
	repo, _ := newTestWebAppSettingRepo(t)

	createWebAppSetting(t, ctx, repo, access.ModePrivate)
	createWebAppSetting(t, ctx, repo, access.ModePrivate)

	got, err := repo.ListAppIDsByAccessModes(ctx, []access.Mode{
		access.ModePublic,
		access.ModeSSOVerified,
	})
	require.NoError(t, err)
	assert.Empty(t, got)
}
