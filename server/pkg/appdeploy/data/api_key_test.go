package data

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

func newAPIKey(scope biz.DeploymentRef, name string) *biz.APIKey {
	return &biz.APIKey{
		ID:            uuid.New(),
		TenantID:      scope.TenantID,
		AppID:         scope.AppID,
		EnvironmentID: scope.EnvironmentID,
		Name:          name,
		Token:         "app-" + name,
		CreatedBy:     uuid.New(),
		CreatedAt:     time.Now().UTC(),
	}
}

func createAPIKeyInTx(ctx context.Context, repo biz.APIKeyRepo, key *biz.APIKey) error {
	return basedata.WithTx(ctx, repo, func(ctx context.Context, keys biz.APIKeyTxRepo) error {
		return keys.Create(ctx, key)
	})
}

func countAPIKeysByDeploymentInTx(ctx context.Context, repo biz.APIKeyRepo, ref biz.DeploymentRef) (int, error) {
	var count int
	err := basedata.WithTx(ctx, repo, func(ctx context.Context, keys biz.APIKeyTxRepo) error {
		var err error
		count, err = keys.CountByDeployment(ctx, ref)
		return err
	})
	return count, err
}

type concurrentTestDataSource struct {
	driver common.DBDriver
	source string
}

func (d concurrentTestDataSource) GetDriver() common.DBDriver { return d.driver }
func (d concurrentTestDataSource) GetSource() (string, error) { return d.source, nil }

func newConcurrentEnterpriseClient(t *testing.T) basedata.EnterpriseClient {
	t.Helper()
	source := "file:" + filepath.Join(t.TempDir(), "enterprise.db") +
		"?_fk=1&_busy_timeout=5000&_txlock=immediate&_journal_mode=WAL"
	client, err := basedata.NewEnterpriseClientWithMigrateForTest(concurrentTestDataSource{
		driver: common.DBDriver("sqlite3"),
		source: source,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, (*enterpriseent.Client)(client).Close()) })
	return client
}

func TestAPIKeyRepo_CreateAndGet(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}

	k := newAPIKey(scope, "ci-key")
	require.NoError(t, createAPIKeyInTx(ctx, repo, k))

	got, err := repo.Get(ctx, k.ID)
	require.NoError(t, err)
	require.Equal(t, k.ID, got.ID)
	require.Equal(t, "ci-key", got.Name)
	require.Equal(t, k.TenantID, got.TenantID)
}

func TestAPIKeyRepo_GetUnknownReturnsNotFound(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())

	_, err := repo.Get(context.Background(), uuid.New())
	require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyRepo_GetAndDeleteByRefEnforcesCompleteScope(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	key := newAPIKey(scope, "scoped")
	require.NoError(t, createAPIKeyInTx(t.Context(), repo, key))

	tests := map[string]func(biz.DeploymentRef) biz.DeploymentRef{
		"tenant": func(ref biz.DeploymentRef) biz.DeploymentRef {
			ref.TenantID = uuid.New()
			return ref
		},
		"app": func(ref biz.DeploymentRef) biz.DeploymentRef {
			ref.AppID = uuid.New()
			return ref
		},
		"environment": func(ref biz.DeploymentRef) biz.DeploymentRef {
			ref.EnvironmentID = uuid.New()
			return ref
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			foreign := mutate(scope)
			_, err := repo.GetByRef(t.Context(), foreign, key.ID)
			require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
			require.ErrorIs(t, repo.DeleteByRef(t.Context(), foreign, key.ID), biz.ErrAPIKeyNotFound)
			_, err = repo.Get(t.Context(), key.ID)
			require.NoError(t, err)
		})
	}

	got, err := repo.GetByRef(t.Context(), scope, key.ID)
	require.NoError(t, err)
	require.Equal(t, key.ID, got.ID)
	require.NoError(t, repo.DeleteByRef(t.Context(), scope, key.ID))
	_, err = repo.Get(t.Context(), key.ID)
	require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyRepo_FindByToken(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}

	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scope, "k1")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scope, "k2")))

	match, err := repo.FindByToken(ctx, "app-k1")
	require.NoError(t, err)
	require.Equal(t, "k1", match.Name)

	_, err = repo.FindByToken(ctx, "missing")
	require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyRepo_UpdateLastUsedAt(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	scope := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}
	key := newAPIKey(scope, "used-key")
	require.NoError(t, createAPIKeyInTx(t.Context(), repo, key))

	lastUsedAt := time.Date(2026, time.July, 18, 10, 11, 12, 123456000, time.FixedZone("UTC+8", 8*60*60))
	require.NoError(t, repo.UpdateLastUsedAt(t.Context(), key.ID, lastUsedAt))

	got, err := repo.Get(t.Context(), key.ID)
	require.NoError(t, err)
	require.NotNil(t, got.LastUsedAt)
	require.Equal(t, lastUsedAt.UTC(), *got.LastUsedAt)
}

func TestAPIKeyRepo_UpdateLastUsedAtUnknownReturnsNotFound(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())

	err := repo.UpdateLastUsedAt(t.Context(), uuid.New(), time.Now().UTC())
	require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyRepo_CountByDeploymentScopesToOneEnvironment(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	sameAppOtherEnvironment := biz.DeploymentRef{
		TenantID:      scope.TenantID,
		AppID:         scope.AppID,
		EnvironmentID: uuid.New(),
	}

	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scope, "k1")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scope, "k2")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(sameAppOtherEnvironment, "k3")))

	count, err := countAPIKeysByDeploymentInTx(ctx, repo, scope)
	require.NoError(t, err)
	require.Equal(t, 2, count)

	empty, err := countAPIKeysByDeploymentInTx(ctx, repo, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
	})
	require.NoError(t, err)
	require.Zero(t, empty)
}

func TestAPIKeyRepo_ListByDeploymentIsolation(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	scopeA := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: uuid.New()}
	scopeB := biz.DeploymentRef{AppID: scopeA.AppID, EnvironmentID: uuid.New()}

	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scopeA, "a1")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scopeA, "a2")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scopeB, "b1")))

	listA, err := repo.ListByDeployment(ctx, scopeA)
	require.NoError(t, err)
	require.Len(t, listA, 2)

	listB, err := repo.ListByDeployment(ctx, scopeB)
	require.NoError(t, err)
	require.Len(t, listB, 1)
	require.Equal(t, "b1", listB[0].Name)
}

func TestAPIKeyRepo_ListByDeployment_TenantIsolation(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	tenantA, tenantB := uuid.New(), uuid.New()
	appID, envID := uuid.New(), uuid.New()

	key := newAPIKey(biz.DeploymentRef{AppID: appID, EnvironmentID: envID}, "owned")
	key.TenantID = tenantA
	require.NoError(t, createAPIKeyInTx(ctx, repo, key))

	// Another tenant naming the same (app, environment) sees nothing.
	foreign, err := repo.ListByDeployment(ctx, biz.DeploymentRef{TenantID: tenantB, AppID: appID, EnvironmentID: envID})
	require.NoError(t, err)
	require.Empty(t, foreign)

	// The owning tenant sees its key.
	owned, err := repo.ListByDeployment(ctx, biz.DeploymentRef{TenantID: tenantA, AppID: appID, EnvironmentID: envID})
	require.NoError(t, err)
	require.Len(t, owned, 1)
	require.Equal(t, key.ID, owned[0].ID)

	// A DeploymentRef is a complete natural key: an incomplete one matches
	// nothing rather than widening the query across tenants.
	incomplete, err := repo.ListByDeployment(ctx, biz.DeploymentRef{AppID: appID, EnvironmentID: envID})
	require.NoError(t, err)
	require.Empty(t, incomplete)
}

func TestAPIKeyRepo_ListTokensByApp_ScopedToTenantAndApp(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	tenantID, foreignTenantID := uuid.New(), uuid.New()
	appID, foreignAppID := uuid.New(), uuid.New()

	owned := newAPIKey(biz.DeploymentRef{TenantID: tenantID, AppID: appID, EnvironmentID: uuid.New()}, "owned")
	require.NoError(t, createAPIKeyInTx(ctx, repo, owned))
	foreignApp := newAPIKey(biz.DeploymentRef{TenantID: tenantID, AppID: foreignAppID, EnvironmentID: uuid.New()}, "foreign-app")
	require.NoError(t, createAPIKeyInTx(ctx, repo, foreignApp))
	foreignTenant := newAPIKey(biz.DeploymentRef{TenantID: foreignTenantID, AppID: appID, EnvironmentID: uuid.New()}, "foreign-tenant")
	require.NoError(t, createAPIKeyInTx(ctx, repo, foreignTenant))

	tokens, err := repo.ListTokensByApp(ctx, tenantID, appID)
	require.NoError(t, err)
	require.Equal(t, []string{owned.Token}, tokens)
}

func TestAPIKeyRepo_ListTokensByTenant_ScopedToTenant(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()
	tenantID, foreignTenantID := uuid.New(), uuid.New()

	first := newAPIKey(biz.DeploymentRef{TenantID: tenantID, AppID: uuid.New(), EnvironmentID: uuid.New()}, "first")
	require.NoError(t, createAPIKeyInTx(ctx, repo, first))
	second := newAPIKey(biz.DeploymentRef{TenantID: tenantID, AppID: uuid.New(), EnvironmentID: uuid.New()}, "second")
	require.NoError(t, createAPIKeyInTx(ctx, repo, second))
	foreignTenant := newAPIKey(biz.DeploymentRef{TenantID: foreignTenantID, AppID: uuid.New(), EnvironmentID: uuid.New()}, "foreign-tenant")
	require.NoError(t, createAPIKeyInTx(ctx, repo, foreignTenant))

	tokens, err := repo.ListTokensByTenant(ctx, tenantID)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{first.Token, second.Token}, tokens)
}

func TestAPIKeyRepo_DeleteByEnvironment(t *testing.T) {
	d, _ := newTestData(t)
	repo := NewAPIKeyRepo(d.EnterpriseClient())
	ctx := context.Background()

	envA := uuid.New()
	envB := uuid.New()
	scopeA := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: envA}
	scopeB := biz.DeploymentRef{AppID: uuid.New(), EnvironmentID: envB}
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scopeA, "k1")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scopeA, "k2")))
	require.NoError(t, createAPIKeyInTx(ctx, repo, newAPIKey(scopeB, "k3")))

	require.NoError(t, repo.DeleteByEnvironment(ctx, envA))

	gone, err := repo.ListByDeployment(ctx, scopeA)
	require.NoError(t, err)
	require.Empty(t, gone)

	kept, err := repo.ListByDeployment(ctx, scopeB)
	require.NoError(t, err)
	require.Len(t, kept, 1)
}
