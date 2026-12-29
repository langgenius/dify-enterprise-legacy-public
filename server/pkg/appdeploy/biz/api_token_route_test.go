package biz_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	basedata "github.com/langgenius/dify-enterprise/pkg/data"
	enterpriseent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	entenvironmentapisetting "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/environmentapisetting"
)

type lastUsedFailingAPIKeyRepo struct {
	biz.APIKeyRepo
	err error
}

func (r lastUsedFailingAPIKeyRepo) UpdateLastUsedAt(context.Context, uuid.UUID, time.Time) error {
	return r.err
}

type settingGetHookRepo struct {
	biz.EnvironmentAPISettingRepo
	afterGet func()
}

func (r *settingGetHookRepo) Get(ctx context.Context, scope biz.DeploymentRef) (*biz.EnvironmentAPISetting, error) {
	setting, err := r.EnvironmentAPISettingRepo.Get(ctx, scope)
	if r.afterGet != nil {
		r.afterGet()
	}
	return setting, err
}

type deploymentGetHookRepo struct {
	biz.DeploymentRepo
	afterGetByRef func()
}

func (r *deploymentGetHookRepo) GetByRef(ctx context.Context, ref biz.DeploymentRef) (*biz.Deployment, error) {
	deployment, err := r.DeploymentRepo.GetByRef(ctx, ref)
	if r.afterGetByRef != nil {
		r.afterGetByRef()
	}
	return deployment, err
}

type apiTokenRouteFixture struct {
	enterprise      basedata.EnterpriseClient
	routes          *biz.APITokenRouteUsecase
	keys            biz.APIKeyRepo
	apiSettings     biz.EnvironmentAPISettingRepo
	environments    biz.EnvironmentRepo
	deployments     biz.DeploymentRepo
	settingReads    *settingGetHookRepo
	deploymentReads *deploymentGetHookRepo
	cache           *recordingRouteCache
	key             *biz.APIKey
}

func (f *apiTokenRouteFixture) scope() biz.DeploymentRef {
	return biz.DeploymentRef{TenantID: f.key.TenantID, AppID: f.key.AppID, EnvironmentID: f.key.EnvironmentID}
}

func deleteEnvironmentAPISetting(t *testing.T, fixture *apiTokenRouteFixture) {
	t.Helper()
	_, err := (*enterpriseent.Client)(fixture.enterprise).EnvironmentAPISetting.Delete().
		Where(entenvironmentapisetting.EnvironmentID(fixture.key.EnvironmentID)).
		Exec(t.Context())
	require.NoError(t, err)
}

func newAPITokenRouteFixture(t *testing.T, logger *slog.Logger, updateErr error) *apiTokenRouteFixture {
	t.Helper()
	td := newTestData(t)
	keys := appdeploydata.NewAPIKeyRepo(td.enterprise)
	var routeKeys biz.APIKeyRepo = keys
	if updateErr != nil {
		routeKeys = lastUsedFailingAPIKeyRepo{APIKeyRepo: keys, err: updateErr}
	}
	cache := &recordingRouteCache{}
	environments := appdeploydata.NewEnvironmentRepo(td.enterprise)
	apiKeys := biz.NewAPIKeyUsecase(routeKeys, environments, cache, logger)
	environment := newTestEnvironment(uuid.New(), "prod", appdeploy.EnvironmentStatusPending)
	createEnvironmentInTx(t, environments, environment, seedCPUQuota)
	key, err := apiKeys.Create(t.Context(), biz.CreateAPIKeyCmd{
		Ref:       biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: environment.ID},
		Name:      "prod-key",
		CreatedBy: uuid.New(),
	})
	require.NoError(t, err)
	deployments := appdeploydata.NewDeploymentRepo(td.enterprise, nil)
	apiSettings := appdeploydata.NewEnvironmentAPISettingRepo(td.enterprise)
	setEnvironmentAPISettingInTx(t, apiSettings, biz.DeploymentRef{
		TenantID:      key.TenantID,
		AppID:         key.AppID,
		EnvironmentID: key.EnvironmentID,
	}, true)
	settingReads := &settingGetHookRepo{EnvironmentAPISettingRepo: apiSettings}
	deploymentReads := &deploymentGetHookRepo{DeploymentRepo: deployments}
	revisions := appdeploydata.NewDeploymentRevisionRepo(td.enterprise)
	routes := biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		APIKeys:     apiKeys,
		APISettings: settingReads,
		Deployments: deploymentReads,
		Revisions:   revisions,
		Routes:      biz.NewDeploymentRouteProjector(environments, deploymentReads, revisions, appdeploydata.NewRunnerRepo(td.enterprise)),
		RouteCache:  cache,
		Logger:      logger,
	})
	return &apiTokenRouteFixture{
		enterprise:      td.enterprise,
		routes:          routes,
		keys:            keys,
		apiSettings:     apiSettings,
		environments:    environments,
		deployments:     deployments,
		settingReads:    settingReads,
		deploymentReads: deploymentReads,
		cache:           cache,
		key:             key,
	}
}

func TestAPITokenRouteUsecase_ResolveDefaultsMissingDeveloperAPISettingToDisabled(t *testing.T) {
	fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
	deleteEnvironmentAPISetting(t, fixture)

	resolution, err := fixture.routes.Resolve(t.Context(), fixture.key.Token)
	require.NoError(t, err)
	require.Equal(t, apprunnerroute.APITokenDeveloperAPIDisabled, resolution.Decision)
}

func TestEnvironmentAPISettingUsecase_GetDefaultsMissingSettingToDisabled(t *testing.T) {
	fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
	deleteEnvironmentAPISetting(t, fixture)
	uc := biz.NewEnvironmentAPISettingUsecase(fixture.apiSettings, fixture.environments, fixture.routes)
	scope := biz.DeploymentRef{
		TenantID: fixture.key.TenantID, AppID: fixture.key.AppID, EnvironmentID: fixture.key.EnvironmentID,
	}

	setting, err := uc.GetOrDefault(t.Context(), scope)
	require.NoError(t, err)
	require.Equal(t, scope.TenantID, setting.TenantID)
	require.Equal(t, scope.AppID, setting.AppID)
	require.Equal(t, scope.EnvironmentID, setting.EnvironmentID)
	require.False(t, setting.Enabled)
}

func TestEnvironmentAPISettingUsecase_SetEnabledRetryInvalidatesDeployment(t *testing.T) {
	fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
	uc := biz.NewEnvironmentAPISettingUsecase(fixture.apiSettings, fixture.environments, fixture.routes)
	fixture.cache.invalidateErr = errors.New("redis unavailable")

	scope := biz.DeploymentRef{
		TenantID: fixture.key.TenantID, AppID: fixture.key.AppID, EnvironmentID: fixture.key.EnvironmentID,
	}
	_, err := uc.SetEnabled(t.Context(), scope, false)
	require.ErrorContains(t, err, "invalidate developer api routes")
	persisted, err := fixture.apiSettings.Get(t.Context(), scope)
	require.NoError(t, err)
	require.False(t, persisted.Enabled)

	fixture.cache.invalidateErr = nil
	fixture.cache.operations = nil
	setting, err := uc.SetEnabled(t.Context(), scope, false)
	require.NoError(t, err)
	require.False(t, setting.Enabled)
	require.Equal(t,
		[]string{"bump", "invalidate:" + fixture.key.Token},
		fixture.cache.operations,
	)
}

// A token no api key backs is reported as unknown rather than rejected: the
// gateway hands those to Dify, which owns whatever credential it really is. It
// must still leave a cache entry behind, or a client looping on a dead token
// reaches the api key table on every request.
func TestAPITokenRouteUsecase_ResolveReportsAndCachesUnknownToken(t *testing.T) {
	fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
	fixture.cache.primed = nil

	resolution, err := fixture.routes.Resolve(t.Context(), apprunnerroute.APITokenPrefix+"nonexistent")
	require.NoError(t, err)
	require.Equal(t, apprunnerroute.APITokenUnknown, resolution.Decision)
	require.Len(t, fixture.cache.primed, 1)
	require.Equal(t, apprunnerroute.APITokenUnknown, fixture.cache.primed[0].Decision)
}

func TestAPITokenRouteUsecase_ResolveMarksClosedAdmissionUnavailable(t *testing.T) {
	fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
	deployment := biz.NewDeployment(biz.DeploymentRef{TenantID: fixture.key.TenantID, AppID: fixture.key.AppID, EnvironmentID: fixture.key.EnvironmentID}, time.Now().UTC())
	deployment.Admission = biz.AdmissionStateClosed
	createDeploymentInTx(t, fixture.deployments, deployment)

	resolution, err := fixture.routes.Resolve(t.Context(), fixture.key.Token)
	require.NoError(t, err)
	require.Equal(t, apprunnerroute.APITokenDeploymentPending, resolution.Decision)
	require.True(t, resolution.CutoverDeny, "a cutover deny must be cached with the shorter age")
}

func TestAPITokenRouteUsecase_ResolveUpdatesLastUsedAt(t *testing.T) {
	fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
	startedAt := time.Now().UTC()

	resolution, err := fixture.routes.Resolve(t.Context(), fixture.key.Token)
	require.NoError(t, err)
	require.Equal(t, fixture.key.AppID.String(), resolution.Route.AppID)

	stored, err := fixture.keys.Get(t.Context(), fixture.key.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.LastUsedAt)
	require.Equal(t, time.UTC, stored.LastUsedAt.Location())
	require.False(t, stored.LastUsedAt.Before(startedAt.Add(-time.Second)))
	require.False(t, stored.LastUsedAt.After(time.Now().UTC().Add(time.Second)))
}

func TestAPITokenRouteUsecase_ResolveContinuesWhenLastUsedAtUpdateFails(t *testing.T) {
	errUpdate := errors.New("update failed")
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	fixture := newAPITokenRouteFixture(t, logger, errUpdate)

	resolution, err := fixture.routes.Resolve(t.Context(), fixture.key.Token)
	require.NoError(t, err)
	require.Equal(t, fixture.key.AppID.String(), resolution.Route.AppID)

	stored, err := fixture.keys.Get(t.Context(), fixture.key.ID)
	require.NoError(t, err)
	require.Nil(t, stored.LastUsedAt)
	require.Contains(t, logs.String(), "level=WARN")
	require.Contains(t, logs.String(), "apitoken route resolve: update api key last used time failed")
	require.Contains(t, logs.String(), "api_key_id="+fixture.key.ID.String())
	require.Contains(t, logs.String(), "err=\"update failed\"")
}

func TestAPITokenRouteUsecase_ResolveFencesPrimeAgainstConcurrentInvalidation(t *testing.T) {
	tests := []struct {
		name       string
		install    func(fixture *apiTokenRouteFixture, invalidate func())
		wantPrimed bool
	}{
		{
			name:       "no concurrent invalidation primes with the captured generation",
			wantPrimed: true,
		},
		{
			name: "scope invalidated after the api setting read discards the prime",
			install: func(fixture *apiTokenRouteFixture, invalidate func()) {
				fixture.settingReads.afterGet = invalidate
			},
		},
		{
			name: "cutover invalidation after the deployment read discards the prime",
			install: func(fixture *apiTokenRouteFixture, invalidate func()) {
				fixture.deploymentReads.afterGetByRef = invalidate
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newAPITokenRouteFixture(t, discardLogger(), nil)
			createDeployment(t, fixture.deployments, biz.DeploymentRef{TenantID: fixture.key.TenantID, AppID: fixture.key.AppID, EnvironmentID: fixture.key.EnvironmentID})
			const capturedGeneration = int64(3)
			fixture.cache.generation = capturedGeneration
			if tt.install != nil {
				tt.install(fixture, func() {
					require.NoError(t, fixture.routes.InvalidateDeploymentStrict(t.Context(), fixture.scope()))
				})
			}

			resolution, err := fixture.routes.Resolve(t.Context(), fixture.key.Token)
			require.NoError(t, err)
			require.Equal(t, fixture.key.AppID.String(), resolution.Route.AppID)
			require.Equal(t, capturedGeneration, resolution.RouteEpoch,
				"the route must carry the generation captured before the api-setting/deployment reads")

			if tt.wantPrimed {
				require.Empty(t, fixture.cache.discarded)
				require.Len(t, fixture.cache.primed, 1)
				require.Equal(t, capturedGeneration, fixture.cache.primed[0].RouteEpoch)
				return
			}
			require.Empty(t, fixture.cache.primed,
				"a prime computed from pre-invalidation reads must not be written back")
			require.Len(t, fixture.cache.discarded, 1)
			require.Equal(t, capturedGeneration, fixture.cache.discarded[0].RouteEpoch)
			require.Equal(t, capturedGeneration+1, fixture.cache.generation)
		})
	}
}

func TestAPITokenRouteUsecase_ResolveSkipsPrimeWhenGenerationReadFails(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	fixture := newAPITokenRouteFixture(t, logger, nil)
	fixture.cache.generationErr = errors.New("redis get failed")

	resolution, err := fixture.routes.Resolve(t.Context(), fixture.key.Token)
	require.NoError(t, err)
	require.Equal(t, fixture.key.AppID.String(), resolution.Route.AppID)
	require.Empty(t, fixture.cache.primed)
	require.Empty(t, fixture.cache.discarded)
	require.Contains(t, logs.String(), "apitoken route resolve: route epoch read failed")
}

func TestAPITokenRouteUsecase_InvalidateDeploymentStrict(t *testing.T) {
	scope := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	t.Run("bumps the generation then invalidates every route in order", func(t *testing.T) {
		routes, repo, cache := newRecordingRouteUsecase(t)
		repo.keys = []*biz.APIKey{{Token: "first"}, {Token: "second"}}

		require.NoError(t, routes.InvalidateDeploymentStrict(t.Context(), scope))
		require.Equal(t, []string{"bump", "invalidate:first", "invalidate:second"}, cache.operations)
		require.Equal(t, []biz.DeploymentRef{scope}, repo.listedRefs)
		require.Equal(t, int64(1), cache.generation)
	})

	t.Run("returns bump failure", func(t *testing.T) {
		routes, repo, cache := newRecordingRouteUsecase(t)
		cache.bumpErr = errors.New("redis incr failed")

		err := routes.InvalidateDeploymentStrict(t.Context(), scope)
		require.ErrorContains(t, err, "apitoken route invalidate deployment: bump route epoch: redis incr failed")
		require.Equal(t, []string{"bump"}, cache.operations)
		require.Empty(t, repo.listedRefs)
	})

	t.Run("returns list failure", func(t *testing.T) {
		routes, repo, cache := newRecordingRouteUsecase(t)
		repo.listByDeploymentErr = errors.New("database unavailable")

		err := routes.InvalidateDeploymentStrict(t.Context(), scope)
		require.ErrorContains(t, err, "apitoken route invalidate deployment: list keys: database unavailable")
		require.Equal(t, []string{"bump"}, cache.operations)
	})

	t.Run("stops at the first route that fails to invalidate", func(t *testing.T) {
		routes, repo, cache := newRecordingRouteUsecase(t)
		repo.keys = []*biz.APIKey{{Token: "first"}, {Token: "second"}}
		cache.invalidateErr = errors.New("redis delete failed")

		err := routes.InvalidateDeploymentStrict(t.Context(), scope)
		require.ErrorContains(t, err, "apitoken route invalidate deployment: redis delete failed")
		require.Equal(t, []string{"bump", "invalidate:first"}, cache.operations)
	})
}

// MintServiceAPIFileGrant has no repository dependencies: the caller already
// resolved the route, so a minimal usecase is enough to exercise it.
func newFileGrantAPITokenRouteUsecase(minter biz.DifyFileGrantRepo, ttl time.Duration) *biz.APITokenRouteUsecase {
	return biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		Issuer: biz.NewFileGrantIssuer(minter, biz.WebAppPassportTTL(ttl)),
		Logger: discardLogger(),
	})
}

func TestAPITokenRouteUsecase_MintServiceAPIFileGrantMintsWithSessionScope(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	routes := newFileGrantAPITokenRouteUsecase(minter, 45*time.Minute)
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	grant, err := routes.MintServiceAPIFileGrant(t.Context(), ref, "alice")

	require.NoError(t, err)
	require.Equal(t, "grant-token", grant.Grant)
	require.Len(t, minter.requests, 1)
	request := minter.requests[0]
	require.Equal(t, ref.TenantID, request.TenantID)
	require.Equal(t, ref.AppID, request.AppID)
	require.Equal(t, []string{"upload"}, request.Scopes)
	require.Equal(t, 45*time.Minute, request.TTL)
	require.True(t, request.RunDeadline.IsZero())
	require.False(t, request.IsAnonymous)
}

func TestAPITokenRouteUsecase_MintServiceAPIFileGrantRejectsEmptyUser(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	routes := newFileGrantAPITokenRouteUsecase(minter, time.Hour)
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	_, err := routes.MintServiceAPIFileGrant(t.Context(), ref, "")

	require.ErrorIs(t, err, biz.ErrInvalidArgument)
	require.Empty(t, minter.requests)
}

func TestAPITokenRouteUsecase_MintServiceAPIFileGrantReusesCachedGrantPerUser(t *testing.T) {
	minter := &recordingFileGrantRepo{grant: mintedFileGrant()}
	routes := newFileGrantAPITokenRouteUsecase(minter, time.Hour)
	ref := biz.DeploymentRef{TenantID: uuid.New(), AppID: uuid.New(), EnvironmentID: uuid.New()}

	first, err := routes.MintServiceAPIFileGrant(t.Context(), ref, "alice")
	require.NoError(t, err)
	second, err := routes.MintServiceAPIFileGrant(t.Context(), ref, "alice")
	require.NoError(t, err)
	require.Equal(t, first.Grant, second.Grant)
	require.Len(t, minter.requests, 1)

	// A different user is a different owner, so key rotation for one client
	// never invalidates another's cached grant, and vice versa.
	_, err = routes.MintServiceAPIFileGrant(t.Context(), ref, "bob")
	require.NoError(t, err)
	require.Len(t, minter.requests, 2)
}
