package biz_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	kratoserrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	"github.com/langgenius/dify-enterprise/pkg/app"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/enterprise/biz"
	enterprise_data "github.com/langgenius/dify-enterprise/pkg/enterprise/data"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

func appsToIDs(apps []biz.ExternallyAccessibleApp) []string {
	ids := make([]string, len(apps))
	for i, a := range apps {
		ids[i] = a.AppID
	}
	return ids
}

func newTestMemberGroupRepo(t *testing.T) biz.MemberGroupRepo {
	t.Helper()
	testDS := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(testDS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = (*ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(testDS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d, err := enterprise_data.NewData(enterpriseClient, difyClient, testDS.GetDriver(), logger)
	if err != nil {
		t.Fatal(err)
	}
	return enterprise_data.NewMemberGroupRepo(d, logger)
}

func newWebAppUsecaseWithMemberGroup(t *testing.T, repo biz.MemberGroupRepo) *biz.WebAppUsecase {
	t.Helper()
	return biz.NewWebAppUsecaseForTestWithMemberGroup(newSlogDiscard(), repo)
}

func newSlogDiscard() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// fakeWebAppSettingRepo implements biz.WebAppSettingRepo for tests that exercise
// only ListAppIDsByAccessModes; other methods return zero values unless fields
// are populated to drive Get/Create/Update/Delete behaviours.
type fakeWebAppSettingRepo struct {
	appIDsByModes []string
	err           error
	calls         int

	// existing optionally drives Get to return a record (instead of NotFound).
	existing *biz.WebAppSetting

	// captured fields from mutating calls.
	saved        []*biz.WebAppAccess
	deletedCalls int
}

func (f *fakeWebAppSettingRepo) Get(ctx context.Context, selector *biz.WebAppSettingSelector) (*biz.WebAppSetting, error) {
	if f.existing != nil {
		return f.existing, nil
	}
	return nil, &ent.NotFoundError{}
}
func (f *fakeWebAppSettingRepo) List(ctx context.Context, selector *biz.WebAppSettingSelector, offset int, limit int) ([]*biz.WebAppSetting, error) {
	return nil, nil
}
func (f *fakeWebAppSettingRepo) Count(ctx context.Context, selector *biz.WebAppSettingSelector) (int, error) {
	return 0, nil
}
func (f *fakeWebAppSettingRepo) Exist(ctx context.Context, selector *biz.WebAppSettingSelector) (bool, error) {
	return false, nil
}
func (f *fakeWebAppSettingRepo) Delete(ctx context.Context, selector *biz.WebAppSettingSelector) error {
	f.deletedCalls++
	return nil
}
func (f *fakeWebAppSettingRepo) SaveAccess(_ context.Context, change *biz.WebAppAccess) error {
	f.saved = append(f.saved, change)
	return nil
}
func (f *fakeWebAppSettingRepo) ListAppIDsByAccessModes(ctx context.Context, modes []access.Mode) ([]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.appIDsByModes, nil
}

func derefOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// fakeAppRepo implements biz.AppRepo for tests; only the methods touched by
// webapp biz under test are implemented meaningfully.
type fakeAppRepo struct {
	appCode string
	appID   string
	err     error
}

func (f *fakeAppRepo) Get(_ context.Context, _, _ uuid.UUID) (*app.DifyApp, error) {
	return nil, f.err
}
func (f *fakeAppRepo) GetNormalByID(_ context.Context, _ uuid.UUID) (*app.NormalApp, error) {
	if f.err != nil {
		return nil, f.err
	}
	return nil, app.ErrAppNotFound
}
func (f *fakeAppRepo) ListPublishedWorkflow(_ context.Context, _ string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (f *fakeAppRepo) ListPublishedAgent(_ context.Context, _ string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (f *fakeAppRepo) ListNormalByIDs(_ context.Context, _ []string, _, _ string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (f *fakeAppRepo) GetAppCodeByID(_ context.Context, _ string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.appCode, nil
}
func (f *fakeAppRepo) LookupAppIDByCode(_ context.Context, _ string) (string, error) {
	return f.appID, f.err
}
func (f *fakeAppRepo) GetAppIDByToken(_ context.Context, _ string) (string, error) {
	return "", nil
}
func (f *fakeAppRepo) GetAppIDByCode(_ context.Context, _ string) (string, error) {
	return f.appID, f.err
}
func (f *fakeAppRepo) GetAppByCode(_ context.Context, _ string) (*app.Site, error) {
	return nil, f.err
}
func (f *fakeAppRepo) IsWebAppReadyForVisit(_ context.Context, _ string) (bool, error) {
	return false, f.err
}

// fakeWebAppACLRepo implements biz.WebAppACLRepo for tests; only the methods
// touched by tests are implemented meaningfully.
type fakeWebAppACLRepo struct {
	deleteCalls int
	deleteErr   error
}

func (f *fakeWebAppACLRepo) Get(ctx context.Context, selector *biz.WebAppACLSelector) (*biz.WebAppACL, error) {
	return nil, &ent.NotFoundError{}
}
func (f *fakeWebAppACLRepo) List(ctx context.Context, selector *biz.WebAppACLSelector, offset int, limit int) ([]*biz.WebAppACL, error) {
	return nil, nil
}
func (f *fakeWebAppACLRepo) Count(ctx context.Context, selector *biz.WebAppACLSelector) (int, error) {
	return 0, nil
}
func (f *fakeWebAppACLRepo) Exist(ctx context.Context, selector *biz.WebAppACLSelector) (bool, error) {
	return false, nil
}
func (f *fakeWebAppACLRepo) Delete(ctx context.Context, selector *biz.WebAppACLSelector) error {
	f.deleteCalls++
	return f.deleteErr
}
func (f *fakeWebAppACLRepo) FindAllGroupsByAppID(ctx context.Context, appID string) ([]*biz.MemberGroup, error) {
	return nil, nil
}
func (f *fakeWebAppACLRepo) FindAllMembersByAppIDWithCleanup(ctx context.Context, appID string) ([]*account.AccountData, error) {
	return nil, nil
}

type fakeAppUsecase struct {
	rows     []*app.DifyApp
	err      error
	calls    int
	lastIDs  []string
	lastMode string
	lastName string
}

func (f *fakeAppUsecase) ListPublishedWorkflow(ctx context.Context, tenantID string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (f *fakeAppUsecase) ListPublishedAgent(ctx context.Context, tenantID string) ([]*app.DifyApp, error) {
	return nil, nil
}
func (f *fakeAppUsecase) ListNormalByIDs(ctx context.Context, ids []string, modeFilter, nameFilter string) ([]*app.DifyApp, error) {
	f.calls++
	f.lastIDs = ids
	f.lastMode = modeFilter
	f.lastName = nameFilter
	if f.err != nil {
		return nil, f.err
	}
	idSet := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		idSet[id] = struct{}{}
	}
	out := make([]*app.DifyApp, 0, len(f.rows))
	for _, r := range f.rows {
		if _, ok := idSet[r.ID]; !ok {
			continue
		}
		if modeFilter != "" && r.Mode != modeFilter {
			continue
		}
		if nameFilter != "" && !strings.Contains(strings.ToLower(r.Name), strings.ToLower(nameFilter)) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

func TestListExternallyAccessibleApps_CacheHit(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	require.NoError(t, cache.Set(ctx, []string{"a", "b"}))

	repo := &fakeWebAppSettingRepo{}
	client := &fakeAppUsecase{rows: []*app.DifyApp{
		{ID: "a"},
		{ID: "b"},
	}}
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, client, repo)

	page, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 2, page.Total)
	require.False(t, page.HasMore)
	require.Equal(t, []string{"a", "b"}, appsToIDs(page.Apps))
	require.Equal(t, 0, repo.calls, "cache hit should not call setting repo")
	require.Equal(t, 1, client.calls, "app usecase still queried for status+filter")
}

func TestListExternallyAccessibleApps_CacheMiss_FetchAndStore(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	repo := &fakeWebAppSettingRepo{appIDsByModes: []string{"a", "b"}}
	client := &fakeAppUsecase{rows: []*app.DifyApp{
		{ID: "a"},
		{ID: "b"},
	}}
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, client, repo)

	page, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 2, page.Total)
	require.Equal(t, []string{"a", "b"}, appsToIDs(page.Apps))
	require.Equal(t, 1, repo.calls)
	require.Equal(t, 1, client.calls)

	cached, hit, err := cache.Get(ctx)
	require.NoError(t, err)
	require.True(t, hit)
	require.Equal(t, []string{"a", "b"}, cached)
}

func TestListExternallyAccessibleApps_FilterByMode(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	require.NoError(t, cache.Set(ctx, []string{"a", "b", "c"}))
	client := &fakeAppUsecase{rows: []*app.DifyApp{
		{ID: "a", Mode: "chat", Name: "Alpha"},
		{ID: "b", Mode: "workflow", Name: "Beta"},
		{ID: "c", Mode: "chat", Name: "Gamma"},
	}}
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, client, &fakeWebAppSettingRepo{})

	page, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "chat", "")
	require.NoError(t, err)
	require.Equal(t, 2, page.Total)
	require.ElementsMatch(t, []string{"a", "c"}, appsToIDs(page.Apps))
	require.Equal(t, "chat", client.lastMode, "mode filter must reach app usecase")
}

func TestListExternallyAccessibleApps_FilterByName(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	require.NoError(t, cache.Set(ctx, []string{"a", "b", "c"}))
	client := &fakeAppUsecase{rows: []*app.DifyApp{
		{ID: "a", Mode: "chat", Name: "Alpha bot"},
		{ID: "b", Mode: "workflow", Name: "Beta worker"},
		{ID: "c", Mode: "chat", Name: "Customer ALPHA Helper"},
	}}
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, client, &fakeWebAppSettingRepo{})

	page, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "alpha")
	require.NoError(t, err)
	require.Equal(t, 2, page.Total)
	require.ElementsMatch(t, []string{"a", "c"}, appsToIDs(page.Apps))
	require.Equal(t, "alpha", client.lastName, "name filter must reach app usecase")
}

func TestListExternallyAccessibleApps_Pagination(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	ids := make([]string, 25)
	rows := make([]*app.DifyApp, 25)
	for i := range 25 {
		id := string(rune('a' + i))
		ids[i] = id
		rows[i] = &app.DifyApp{ID: id, Mode: "chat", Name: "App"}
	}
	require.NoError(t, cache.Set(ctx, ids))
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, &fakeAppUsecase{rows: rows}, &fakeWebAppSettingRepo{})

	page1, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 25, page1.Total)
	require.Len(t, page1.Apps, 10)
	require.True(t, page1.HasMore)

	page3, err := uc.ListExternallyAccessibleApps(ctx, 3, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 25, page3.Total)
	require.Len(t, page3.Apps, 5)
	require.False(t, page3.HasMore)

	pageOOB, err := uc.ListExternallyAccessibleApps(ctx, 99, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 25, pageOOB.Total)
	require.Empty(t, pageOOB.Apps)
	require.False(t, pageOOB.HasMore)
}

func TestListExternallyAccessibleApps_EmptyResult_StoresSentinel(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	repo := &fakeWebAppSettingRepo{appIDsByModes: nil}
	client := &fakeAppUsecase{rows: nil}
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, client, repo)

	page, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 0, page.Total)
	require.Empty(t, page.Apps)
	require.False(t, page.HasMore)

	_, err = uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "")
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls, "second call must hit cache sentinel")
	require.Equal(t, 0, client.calls, "empty permitted set short-circuits app usecase")
}

func TestListExternallyAccessibleApps_RepoError(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	repo := &fakeWebAppSettingRepo{err: errors.New("boom")}
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, &fakeAppUsecase{}, repo)

	_, err := uc.ListExternallyAccessibleApps(ctx, 1, 10, "", "")
	require.Error(t, err)
}

// TestAddNewRootGroups_ExistsQueryUsesExactName verifies that an existing name does not
// collide unless it matches the full string (e.g. "alpha" vs "alphabet").
func TestAddNewRootGroups_ExistsQueryUsesExactName(t *testing.T) {
	ctx := context.Background()
	repo := newTestMemberGroupRepo(t)
	_, err := repo.Create(ctx, &biz.MemberGroupFields{
		Name:  new("alpha"),
		Order: new(0),
	})
	if err != nil {
		t.Fatal(err)
	}

	uc := newWebAppUsecaseWithMemberGroup(t, repo)
	got, err := uc.AddNewRootGroups(ctx, []*biz.CreateGroupInfo{{Name: "alphabet"}})
	if err != nil {
		t.Fatalf("AddNewRootGroups: %v", err)
	}
	if len(got) != 1 || got[0].Name != "alphabet" {
		t.Fatalf("got %+v", got)
	}
}

// TestAddNewRootGroups_ExistsQueryExactDuplicate rejects creating a group whose name
// exactly matches an existing row.
func TestAddNewRootGroups_ExistsQueryExactDuplicate(t *testing.T) {
	ctx := context.Background()
	repo := newTestMemberGroupRepo(t)
	_, err := repo.Create(ctx, &biz.MemberGroupFields{
		Name:  new("same"),
		Order: new(0),
	})
	if err != nil {
		t.Fatal(err)
	}

	uc := newWebAppUsecaseWithMemberGroup(t, repo)
	_, err = uc.AddNewRootGroups(ctx, []*biz.CreateGroupInfo{{Name: "same"}})
	if err == nil {
		t.Fatal("expected error for duplicate name")
	}
}

// TestUpdateAccess_InvalidatesCache verifies the externally-accessible apps cache is
// dropped after access is saved.
func TestUpdateAccess_InvalidatesCache(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	require.NoError(t, cache.Set(ctx, []string{"a"}))

	repo := &fakeWebAppSettingRepo{}
	uc := biz.NewWebAppUsecaseForTestWithRepos(newSlogDiscard(), cache, nil, repo, &fakeAppRepo{appCode: "code-a"})

	require.NoError(t, uc.UpdateAccess(ctx, "app-id-1", access.ModePrivate, nil))
	require.Equal(t, []*biz.WebAppAccess{{AppID: "app-id-1", AppCode: "code-a", Mode: access.ModePrivate}}, repo.saved)

	_, hit, err := cache.Get(ctx)
	require.NoError(t, err)
	require.False(t, hit, "cache must be invalidated after UpdateAccess")
}

// TestInvalidateExternallyAccessibleAppsCache_DirectCall ensures the public API drops
// the cached entry.
func TestInvalidateExternallyAccessibleAppsCache_DirectCall(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	require.NoError(t, cache.Set(ctx, []string{"a"}))

	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), cache, nil, nil)
	require.NoError(t, uc.InvalidateExternallyAccessibleAppsCache(ctx))

	_, hit, err := cache.Get(ctx)
	require.NoError(t, err)
	require.False(t, hit)
}

// TestInvalidateExternallyAccessibleAppsCache_NilCache is a no-op when cache is
// not configured (e.g. redis disabled in this deployment).
func TestInvalidateExternallyAccessibleAppsCache_NilCache(t *testing.T) {
	uc := biz.NewWebAppUsecaseForTest(newSlogDiscard(), nil, nil, nil)
	require.NoError(t, uc.InvalidateExternallyAccessibleAppsCache(context.Background()))
}

// TestCleanUpWebApp_InvalidatesCache verifies the externally-accessible apps
// cache is dropped after CleanUpWebApp runs. CleanUpWebApp itself is
// synchronous; production callers wrap it in a goroutine.
func TestCleanUpWebApp_InvalidatesCache(t *testing.T) {
	ctx := context.Background()
	cache := biz.NewExternallyAccessibleAppsCache(newRedis(t))
	require.NoError(t, cache.Set(ctx, []string{"a"}))

	settingRepo := &fakeWebAppSettingRepo{}
	aclRepo := &fakeWebAppACLRepo{}
	uc := biz.NewWebAppUsecaseForTestWithACL(newSlogDiscard(), cache, settingRepo, aclRepo)

	uc.CleanUpWebApp("app-id-1")

	require.Equal(t, 1, aclRepo.deleteCalls, "expected ACL Delete to be called")
	require.Equal(t, 1, settingRepo.deletedCalls, "expected webapp setting Delete to be called")

	_, hit, err := cache.Get(ctx)
	require.NoError(t, err)
	require.False(t, hit, "cache must be invalidated after CleanUpWebApp")
}

func TestMemberGroups_DuplicateConflict(t *testing.T) {
	ctx := context.Background()
	repo := newTestMemberGroupRepo(t)
	uc := newWebAppUsecaseWithMemberGroup(t, repo)

	created, err := uc.AddNewRootGroups(ctx, []*biz.CreateGroupInfo{
		{Name: "group-a"},
		{Name: "group-b"},
	})
	require.NoError(t, err)
	require.Len(t, created, 2)

	// Duplicate creation returns 409 Conflict
	_, err = uc.AddNewRootGroups(ctx, []*biz.CreateGroupInfo{{Name: "group-a"}})
	require.Error(t, err)
	require.Equal(t, int32(409), kratoserrors.FromError(err).Code)

	// Duplicate names within the same create batch returns 409 Conflict
	_, err = uc.AddNewRootGroups(ctx, []*biz.CreateGroupInfo{{Name: "group-c"}, {Name: "group-c"}})
	require.Error(t, err)
	require.Equal(t, int32(409), kratoserrors.FromError(err).Code)

	// Renaming group-b to existing group-a returns 409 Conflict
	_, err = uc.UpdateGroups(ctx, []*biz.UpdateGroupReq{
		{ID: created[1].ID, Name: new("group-a")},
	})
	require.Error(t, err)
	require.Equal(t, int32(409), kratoserrors.FromError(err).Code)

	// Renaming group-b to its own name succeeds
	updated, err := uc.UpdateGroups(ctx, []*biz.UpdateGroupReq{
		{ID: created[1].ID, Name: new("group-b")},
	})
	require.NoError(t, err)
	require.Len(t, updated, 1)
	require.Equal(t, "group-b", updated[0].Name)
}
