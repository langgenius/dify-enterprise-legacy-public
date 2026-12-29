package biz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
)

type apiKeyTestRepo struct {
	biz.APIKeyRepo
	environments biz.EnvironmentRepo
}

func newAPIKeyRepo(t *testing.T) *apiKeyTestRepo {
	t.Helper()
	d := newTestData(t)
	return &apiKeyTestRepo{
		APIKeyRepo:   data.NewAPIKeyRepo(d.enterprise),
		environments: data.NewEnvironmentRepo(d.enterprise),
	}
}

type apiKeyTestUsecase struct {
	*biz.APIKeyUsecase
	t            *testing.T
	environments biz.EnvironmentRepo
}

func newAPIKeyUsecase(t *testing.T, repo biz.APIKeyRepo, environments biz.EnvironmentRepo, cache biz.RouteCache) *apiKeyTestUsecase {
	t.Helper()
	return &apiKeyTestUsecase{
		APIKeyUsecase: biz.NewAPIKeyUsecase(repo, environments, cache, discardLogger()),
		t:             t,
		environments:  environments,
	}
}

func (uc *apiKeyTestUsecase) Create(ctx context.Context, cmd biz.CreateAPIKeyCmd) (*biz.APIKey, error) {
	if cmd.Ref.Validate() == nil {
		_, err := uc.environments.Get(ctx, cmd.Ref.EnvironmentID)
		if errors.Is(err, biz.ErrEnvironmentNotFound) {
			environment := newTestEnvironment(cmd.Ref.EnvironmentID, "api-key-"+cmd.Ref.EnvironmentID.String(), appdeploy.EnvironmentStatusReady)
			createEnvironmentInTx(uc.t, uc.environments, environment, seedCPUQuota)
		} else if err != nil {
			return nil, err
		}
	}
	return uc.APIKeyUsecase.Create(ctx, cmd)
}

func deleteAPIKeyCmd(key *biz.APIKey) biz.DeleteAPIKeyCmd {
	return biz.DeleteAPIKeyCmd{
		Ref: biz.DeploymentRef{
			TenantID:      key.TenantID,
			AppID:         key.AppID,
			EnvironmentID: key.EnvironmentID,
		},
		APIKeyID: key.ID,
	}
}

func TestDeploymentRef_ValidateRequiresCompleteCoordinates(t *testing.T) {
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}
	require.NoError(t, ref.Validate())

	for name, mutate := range map[string]func(*biz.DeploymentRef){
		"tenant":      func(ref *biz.DeploymentRef) { ref.TenantID = uuid.Nil },
		"app":         func(ref *biz.DeploymentRef) { ref.AppID = uuid.Nil },
		"environment": func(ref *biz.DeploymentRef) { ref.EnvironmentID = uuid.Nil },
	} {
		t.Run(name, func(t *testing.T) {
			incomplete := ref
			mutate(&incomplete)
			require.ErrorIs(t, incomplete.Validate(), biz.ErrInvalidArgument)
		})
	}
}

// fakeRouteCache records the live-token invalidations and the opaque ledger
// entries separately, so tests can tell the pre-delete flush apart from the
// revocation replay that runs after the token rows are gone.
type fakeRouteCache struct {
	biz.RouteCache
	routes      []string
	entries     []string
	revocations map[biz.RouteRevocationID][]string
	operations  []string
}

func revocationEntries(tokens []string) []string {
	entries := make([]string, 0, len(tokens))
	for _, token := range tokens {
		entries = append(entries, "entry:"+token)
	}
	return entries
}

func newFakeRouteCache() *fakeRouteCache {
	return &fakeRouteCache{revocations: make(map[biz.RouteRevocationID][]string)}
}

func (c *fakeRouteCache) InvalidateRoute(_ context.Context, token string) error {
	c.routes = append(c.routes, token)
	c.operations = append(c.operations, "invalidate:"+token)
	return nil
}

func (c *fakeRouteCache) InvalidateEntries(_ context.Context, entries []string) error {
	for _, entry := range entries {
		c.entries = append(c.entries, entry)
		c.operations = append(c.operations, "invalidate-entry:"+entry)
	}
	return nil
}

func (c *fakeRouteCache) PutRevocation(
	_ context.Context,
	id biz.RouteRevocationID,
	tokens []string,
) ([]string, error) {
	entries := revocationEntries(tokens)
	c.revocations[id] = copyStrings(entries)
	c.operations = append(c.operations, "put-revocation")
	return entries, nil
}

func (c *fakeRouteCache) FindRevocation(_ context.Context, id biz.RouteRevocationID) ([]string, error) {
	entries, ok := c.revocations[id]
	if !ok {
		return nil, nil
	}
	c.operations = append(c.operations, "find-revocation")
	return copyStrings(entries), nil
}

func (c *fakeRouteCache) DeleteRevocation(_ context.Context, id biz.RouteRevocationID) error {
	delete(c.revocations, id)
	c.operations = append(c.operations, "delete-revocation")
	return nil
}

func (c *fakeRouteCache) resetInvalidations() {
	c.routes = nil
	c.entries = nil
}

func copyStrings(values []string) []string {
	result := make([]string, len(values))
	copy(result, values)
	return result
}

func TestAPIKeyUsecase_Create(t *testing.T) {
	repo := newAPIKeyRepo(t)
	uc := newAPIKeyUsecase(t, repo, repo.environments, newFakeRouteCache())
	ctx := context.Background()

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "ci",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	assert.Regexp(t, `^app-[A-Za-z0-9]{24}$`, key.Token)

	stored, err := repo.Get(ctx, key.ID)
	require.NoError(t, err)
	assert.Equal(t, key.Token, stored.Token)
	assert.Equal(t, key.TenantID, stored.TenantID)

	other, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "ci2",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	assert.NotEqual(t, key.Token, other.Token)
}

func TestAPIKeyUsecase_Get(t *testing.T) {
	repo := newAPIKeyRepo(t)
	uc := newAPIKeyUsecase(t, repo, repo.environments, newFakeRouteCache())
	ctx := context.Background()

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "ci",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)

	got, err := uc.Get(ctx, key.ID)
	require.NoError(t, err)
	assert.Equal(t, key.ID, got.ID)

	_, err = uc.Get(ctx, uuid.New())
	assert.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyUsecase_ListByDeployment_ReturnsToken(t *testing.T) {
	repo := newAPIKeyRepo(t)
	uc := newAPIKeyUsecase(t, repo, repo.environments, newFakeRouteCache())
	ctx := context.Background()
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       scope,
		Name:      "ci",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)

	items, err := uc.ListByDeployment(ctx, scope)
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, key.ID, items[0].ID)
	assert.Equal(t, key.Token, items[0].Token)
}

func TestAPIKeyUsecase_CreateWithoutName(t *testing.T) {
	repo := newAPIKeyRepo(t)
	uc := newAPIKeyUsecase(t, repo, repo.environments, newFakeRouteCache())
	key, err := uc.Create(context.Background(), biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "  ",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	require.NotNil(t, key)
	require.NotEmpty(t, key.Token)
}

func TestAPIKeyUsecase_CreateRejectsEleventhKey(t *testing.T) {
	repo := newAPIKeyRepo(t)
	uc := newAPIKeyUsecase(t, repo, repo.environments, newFakeRouteCache())
	ctx := context.Background()
	scope := biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: uuid.New(),
	}
	for range 10 {
		_, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
			Ref:       scope,
			CreatedBy: uuid.New(),
		})
		require.NoError(t, err)
	}

	_, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       scope,
		CreatedBy: uuid.New(),
	})
	assert.ErrorIs(t, err, biz.ErrAPIKeyLimitExceeded)
}

func TestAPIKeyUsecase_Authenticate(t *testing.T) {
	repo := newAPIKeyRepo(t)
	uc := newAPIKeyUsecase(t, repo, repo.environments, newFakeRouteCache())
	ctx := context.Background()

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "ci",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)

	got, err := uc.Authenticate(ctx, key.Token)
	require.NoError(t, err)
	assert.Equal(t, key.ID, got.ID)

	_, err = uc.Authenticate(ctx, "wrongtokenvalue")
	assert.ErrorIs(t, err, biz.ErrAPIKeyNotFound)

	require.NoError(t, uc.Delete(ctx, deleteAPIKeyCmd(key)))
	_, err = uc.Authenticate(ctx, key.Token)
	assert.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyUsecase_DeleteByEnvironmentInvalidatesAllRouteCacheEntries(t *testing.T) {
	type tc struct {
		name         string
		setupFn      func(ctx context.Context, uc *apiKeyTestUsecase, repo biz.APIKeyRepo, envID uuid.UUID) ([]string, error)
		wantRoutes   func(tokens []string) []string
		wantEntries  func(tokens []string) []string
		wantKeysGone bool
	}
	ctx := context.Background()
	tests := []tc{
		{
			name: "multiple keys all invalidated",
			setupFn: func(ctx context.Context, uc *apiKeyTestUsecase, _ biz.APIKeyRepo, envID uuid.UUID) ([]string, error) {
				var tokens []string
				for _, n := range []string{"k1", "k2", "k3"} {
					key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
						Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: envID},
						Name:      n,
						CreatedBy: uuid.New(),
					})
					if err != nil {
						return nil, err
					}
					tokens = append(tokens, key.Token)
				}
				return tokens, nil
			},
			wantRoutes:   func(tokens []string) []string { return tokens },
			wantEntries:  revocationEntries,
			wantKeysGone: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envID := uuid.New()
			cache := newFakeRouteCache()
			repo := newAPIKeyRepo(t)
			uc := newAPIKeyUsecase(t, repo, repo.environments, cache)

			tokens, err := tt.setupFn(ctx, uc, repo, envID)
			require.NoError(t, err)

			cache.resetInvalidations()

			err = uc.DeleteByEnvironment(ctx, envID)
			require.NoError(t, err)

			if tt.wantKeysGone {
				keys, err := repo.ListByEnvironment(ctx, envID)
				require.NoError(t, err)
				assert.Empty(t, keys, "expected vs actual: all keys for environment must be gone")
			}

			assert.ElementsMatch(t, tt.wantRoutes(tokens), cache.routes,
				"expected vs actual invalidated routes mismatch")
			assert.ElementsMatch(t, tt.wantEntries(tokens), cache.entries,
				"expected vs actual invalidated revocation entries mismatch")
		})
	}
}

func TestAPIKeyUsecase_DeleteByEnvironmentListError(t *testing.T) {
	ctx := context.Background()
	envID := uuid.New()
	realRepo := newAPIKeyRepo(t)
	seedUsecase := newAPIKeyUsecase(t, realRepo, realRepo.environments, newFakeRouteCache())
	key, err := seedUsecase.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: envID},
		Name:      "ci",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	errList := errors.New("list failed")
	repo := listByEnvironmentFailingAPIKeyRepo{APIKeyRepo: realRepo, err: errList}
	uc := newAPIKeyUsecase(t, repo, realRepo.environments, newFakeRouteCache())

	err = uc.DeleteByEnvironment(ctx, envID)
	assert.ErrorIs(t, err, errList, "list error must propagate without partial invalidation")
	_, err = realRepo.Get(ctx, key.ID)
	require.NoError(t, err, "key must remain when listing its environment fails")
}

func TestAPIKeyUsecase_DeleteByEnvironmentDeleteError(t *testing.T) {
	ctx := context.Background()
	envID := uuid.New()
	realRepo := newAPIKeyRepo(t)
	cache := newFakeRouteCache()
	seedUsecase := newAPIKeyUsecase(t, realRepo, realRepo.environments, cache)
	key, err := seedUsecase.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: envID},
		Name:      "ci",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	cache.resetInvalidations()
	errDel := errors.New("delete failed")
	repo := deleteByEnvironmentFailingAPIKeyRepo{APIKeyRepo: realRepo, err: errDel}
	uc := newAPIKeyUsecase(t, repo, realRepo.environments, cache)

	err = uc.DeleteByEnvironment(ctx, envID)
	assert.ErrorIs(t, err, errDel, "delete error must propagate")
	assert.Equal(t, []string{key.Token}, cache.routes,
		"expected vs actual: the route must already be invalidated before the row delete is attempted")
	assert.Empty(t, cache.entries,
		"expected vs actual: the revocation replay must not run when the row delete fails")
	_, err = realRepo.Get(ctx, key.ID)
	require.NoError(t, err, "key must remain when persistence deletion fails")
}

type listByEnvironmentFailingAPIKeyRepo struct {
	biz.APIKeyRepo
	err error
}

func (r listByEnvironmentFailingAPIKeyRepo) ListByEnvironment(context.Context, uuid.UUID) ([]*biz.APIKey, error) {
	return nil, r.err
}

type deleteByEnvironmentFailingAPIKeyRepo struct {
	biz.APIKeyRepo
	err error
}

func (r deleteByEnvironmentFailingAPIKeyRepo) DeleteByEnvironment(context.Context, uuid.UUID) error {
	return r.err
}

type failingRouteCache struct {
	fakeRouteCache
	invalidateErr error
}

func newFailingRouteCache() *failingRouteCache {
	return &failingRouteCache{fakeRouteCache: *newFakeRouteCache()}
}

func (c *failingRouteCache) InvalidateRoute(ctx context.Context, token string) error {
	if c.invalidateErr != nil {
		return c.invalidateErr
	}
	return c.fakeRouteCache.InvalidateRoute(ctx, token)
}

func (c *failingRouteCache) InvalidateEntries(ctx context.Context, entries []string) error {
	if c.invalidateErr != nil {
		return c.invalidateErr
	}
	return c.fakeRouteCache.InvalidateEntries(ctx, entries)
}

// nthInvalidateFailingRouteCache counts live-route and revocation-entry
// invalidations on one sequence, so a test can fail the replay that runs after
// the token rows are already deleted.
type nthInvalidateFailingRouteCache struct {
	fakeRouteCache
	failAt          int
	invalidateCalls int
	err             error
}

func newNthInvalidateFailingRouteCache(err error) *nthInvalidateFailingRouteCache {
	return &nthInvalidateFailingRouteCache{fakeRouteCache: *newFakeRouteCache(), err: err}
}

func (c *nthInvalidateFailingRouteCache) InvalidateRoute(ctx context.Context, token string) error {
	c.invalidateCalls++
	if c.invalidateCalls == c.failAt {
		c.operations = append(c.operations, "invalidate-failed")
		return c.err
	}
	return c.fakeRouteCache.InvalidateRoute(ctx, token)
}

func (c *nthInvalidateFailingRouteCache) InvalidateEntries(ctx context.Context, entries []string) error {
	for _, entry := range entries {
		c.invalidateCalls++
		if c.invalidateCalls == c.failAt {
			c.operations = append(c.operations, "invalidate-entry-failed")
			return c.err
		}
		if err := c.fakeRouteCache.InvalidateEntries(ctx, []string{entry}); err != nil {
			return err
		}
	}
	return nil
}

func (c *nthInvalidateFailingRouteCache) resetCalls() {
	c.resetInvalidations()
	c.operations = nil
	c.invalidateCalls = 0
}

type deleteOrderRouteCache struct {
	fakeRouteCache
	repo           biz.APIKeyRepo
	keyID          uuid.UUID
	check          bool
	keyExistsTrace []bool
	orderErr       error
}

func newDeleteOrderRouteCache(repo biz.APIKeyRepo) *deleteOrderRouteCache {
	return &deleteOrderRouteCache{
		fakeRouteCache: *newFakeRouteCache(),
		repo:           repo,
	}
}

func (c *deleteOrderRouteCache) recordKeyExistence(ctx context.Context) {
	if !c.check || c.orderErr != nil {
		return
	}
	_, err := c.repo.Get(ctx, c.keyID)
	switch {
	case err == nil:
		c.keyExistsTrace = append(c.keyExistsTrace, true)
	case errors.Is(err, biz.ErrAPIKeyNotFound):
		c.keyExistsTrace = append(c.keyExistsTrace, false)
	default:
		c.orderErr = err
	}
}

func (c *deleteOrderRouteCache) InvalidateRoute(ctx context.Context, token string) error {
	c.recordKeyExistence(ctx)
	return c.fakeRouteCache.InvalidateRoute(ctx, token)
}

func (c *deleteOrderRouteCache) InvalidateEntries(ctx context.Context, entries []string) error {
	for _, entry := range entries {
		c.recordKeyExistence(ctx)
		if err := c.fakeRouteCache.InvalidateEntries(ctx, []string{entry}); err != nil {
			return err
		}
	}
	return nil
}

func TestAPIKeyUsecase_DeleteByEnvironment_InvalidateBeforeDelete(t *testing.T) {
	type tc struct {
		name          string
		invalidateErr error
		wantErr       bool
	}
	ctx := context.Background()
	tests := []tc{
		{
			name: "success invalidates then deletes rows",
		},
		{
			name:          "route invalidation failure returns error and keeps rows",
			invalidateErr: errors.New("redis down"),
			wantErr:       true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			envID := uuid.New()
			repo := newAPIKeyRepo(t)
			cache := newFailingRouteCache()
			uc := newAPIKeyUsecase(t, repo, repo.environments, cache)

			var tokens []string
			for _, n := range []string{"k1", "k2"} {
				key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
					Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: envID},
					Name:      n,
					CreatedBy: uuid.New(),
				})
				require.NoError(t, err)
				tokens = append(tokens, key.Token)
			}

			cache.resetInvalidations()
			cache.invalidateErr = tt.invalidateErr

			err := uc.DeleteByEnvironment(ctx, envID)

			keys, listErr := repo.ListByEnvironment(ctx, envID)
			require.NoError(t, listErr)

			if tt.wantErr {
				require.Error(t, err, "invalidation failure must surface as an error")
				assert.NotEmpty(t, keys, "expected vs actual: rows must remain when invalidation fails (tokens stay readable for retry)")
				return
			}
			require.NoError(t, err)
			assert.Empty(t, keys, "expected vs actual: rows must be deleted after invalidation succeeds")
			assert.ElementsMatch(t, tokens, cache.routes, "expected vs actual invalidated routes")
			assert.ElementsMatch(t, revocationEntries(tokens), cache.entries, "expected vs actual invalidated revocation entries")
		})
	}
}

func TestAPIKeyUsecase_DeleteInvalidatesRouteCacheEntry(t *testing.T) {
	ctx := context.Background()
	keys := newAPIKeyRepo(t)
	cache := newDeleteOrderRouteCache(keys)
	uc := newAPIKeyUsecase(t, keys, keys.environments, cache)

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "prod",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	entry := revocationEntries([]string{key.Token})[0]

	cache.resetInvalidations()
	cache.operations = nil
	cache.keyID = key.ID
	cache.check = true
	require.NoError(t, uc.Delete(ctx, deleteAPIKeyCmd(key)))
	require.NoError(t, cache.orderErr)
	assert.Equal(t, []bool{true, false}, cache.keyExistsTrace,
		"route cache must be invalidated immediately before and after deleting the key row")
	assert.Equal(t, []string{key.Token}, cache.routes)
	assert.Equal(t, []string{entry}, cache.entries)
	assert.Equal(t, []string{
		"put-revocation",
		"invalidate:" + key.Token,
		"invalidate-entry:" + entry,
		"delete-revocation",
	}, cache.operations)
	assert.Empty(t, cache.revocations, "successful deletion must not leave a revocation record")

	_, err = keys.Get(ctx, key.ID)
	assert.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyUsecase_DeleteRetriesPostDeleteInvalidationFromRevocation(t *testing.T) {
	ctx := t.Context()
	errInvalidate := errors.New("redis publish failed")
	keys := newAPIKeyRepo(t)
	cache := newNthInvalidateFailingRouteCache(errInvalidate)
	uc := newAPIKeyUsecase(t, keys, keys.environments, cache)

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "prod",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	entry := revocationEntries([]string{key.Token})[0]

	cache.resetCalls()
	cache.failAt = 2
	err = uc.Delete(ctx, deleteAPIKeyCmd(key))
	require.ErrorIs(t, err, errInvalidate)
	_, err = keys.Get(ctx, key.ID)
	require.ErrorIs(t, err, biz.ErrAPIKeyNotFound, "the row is already deleted when post-delete invalidation fails")
	require.Len(t, cache.revocations, 1)
	for _, entries := range cache.revocations {
		require.Equal(t, []string{entry}, entries)
	}

	cache.failAt = 0
	require.NoError(t, uc.Delete(ctx, deleteAPIKeyCmd(key)))
	assert.Empty(t, cache.revocations, "successful retry must clear the revocation record")
	assert.Equal(t, []string{
		"put-revocation",
		"invalidate:" + key.Token,
		"invalidate-entry-failed",
		"find-revocation",
		"invalidate-entry:" + entry,
		"delete-revocation",
	}, cache.operations)
	_, err = uc.Authenticate(ctx, key.Token)
	assert.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
}

func TestAPIKeyUsecase_DeleteRejectsScopeMismatch(t *testing.T) {
	ctx := t.Context()
	tests := map[string]func(*biz.DeleteAPIKeyCmd){
		"tenant": func(cmd *biz.DeleteAPIKeyCmd) {
			cmd.Ref.TenantID = uuid.New()
		},
		"app": func(cmd *biz.DeleteAPIKeyCmd) {
			cmd.Ref.AppID = uuid.New()
		},
		"environment": func(cmd *biz.DeleteAPIKeyCmd) {
			cmd.Ref.EnvironmentID = uuid.New()
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			keys := newAPIKeyRepo(t)
			cache := newFakeRouteCache()
			uc := newAPIKeyUsecase(t, keys, keys.environments, cache)
			key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
				Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
				Name:      "prod",
				CreatedBy: uuid.New(),
			})
			require.NoError(t, err)
			cmd := deleteAPIKeyCmd(key)
			mutate(&cmd)

			err = uc.Delete(ctx, cmd)
			require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
			_, err = keys.Get(ctx, key.ID)
			require.NoError(t, err, "a mismatched scope must not delete the key")
			require.Empty(t, cache.revocations)
		})
	}
}

func TestAPIKeyUsecase_DeleteByEnvironmentRetriesPartialPostDeleteInvalidation(t *testing.T) {
	ctx := t.Context()
	errInvalidate := errors.New("redis publish failed")
	environmentID := uuid.New()
	keys := newAPIKeyRepo(t)
	cache := newNthInvalidateFailingRouteCache(errInvalidate)
	uc := newAPIKeyUsecase(t, keys, keys.environments, cache)

	tokens := make([]string, 0, 3)
	for _, name := range []string{"first", "second", "third"} {
		key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
			Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environmentID},
			Name:      name,
			CreatedBy: uuid.New(),
		})
		require.NoError(t, err)
		tokens = append(tokens, key.Token)
	}

	cache.resetCalls()
	cache.failAt = len(tokens) + 2
	err := uc.DeleteByEnvironment(ctx, environmentID)
	require.ErrorIs(t, err, errInvalidate)
	remaining, listErr := keys.ListByEnvironment(ctx, environmentID)
	require.NoError(t, listErr)
	require.Empty(t, remaining, "all rows are already deleted when post-delete invalidation partially fails")
	require.Len(t, cache.revocations, 1)
	for _, recorded := range cache.revocations {
		require.ElementsMatch(t, revocationEntries(tokens), recorded)
	}

	cache.failAt = 0
	require.NoError(t, uc.DeleteByEnvironment(ctx, environmentID))
	assert.Empty(t, cache.revocations, "successful retry must clear the environment revocation record")
	assert.Contains(t, cache.operations, "find-revocation")
	assert.Equal(t, "delete-revocation", cache.operations[len(cache.operations)-1])
}

func TestAPIKeyUsecase_DeleteKeepsKeyWhenRouteCacheInvalidationFails(t *testing.T) {
	ctx := context.Background()
	errInvalidate := errors.New("redis down")
	keys := newAPIKeyRepo(t)
	cache := newFailingRouteCache()
	uc := newAPIKeyUsecase(t, keys, keys.environments, cache)

	key, err := uc.Create(ctx, biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()},
		Name:      "prod",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)

	cache.resetInvalidations()
	cache.invalidateErr = errInvalidate

	err = uc.Delete(ctx, deleteAPIKeyCmd(key))
	require.ErrorIs(t, err, errInvalidate)

	_, err = keys.Get(ctx, key.ID)
	require.NoError(t, err, "key row must remain when route-cache invalidation fails")
}
