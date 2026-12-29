package service

import (
	"context"
	stderrors "errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/errors"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/access"
	"github.com/langgenius/dify-enterprise/pkg/account"
	v1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	appdeploydata "github.com/langgenius/dify-enterprise/pkg/appdeploy/data"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
)

type consoleAccessRouteCache struct {
	revocations     map[biz.RouteRevocationID][]string
	failAt          int
	invalidateCalls int
	err             error
}

func newConsoleAccessRouteCache() *consoleAccessRouteCache {
	return &consoleAccessRouteCache{revocations: make(map[biz.RouteRevocationID][]string)}
}

func (*consoleAccessRouteCache) SetRoute(context.Context, string, apprunnerroute.APITokenResolution) error {
	return nil
}

func (*consoleAccessRouteCache) SetRouteIfAbsent(context.Context, string, apprunnerroute.APITokenResolution) error {
	return nil
}

func (*consoleAccessRouteCache) RouteEpoch(context.Context, biz.DeploymentRef) (int64, error) {
	return 0, nil
}

func (*consoleAccessRouteCache) AdvanceRouteEpoch(context.Context, biz.DeploymentRef, int64) error {
	return nil
}

func (*consoleAccessRouteCache) BumpRouteEpoch(context.Context, biz.DeploymentRef) error {
	return nil
}

func (c *consoleAccessRouteCache) InvalidateRoute(context.Context, string) error {
	return c.nextInvalidation()
}

func (c *consoleAccessRouteCache) InvalidateEntries(_ context.Context, entries []string) error {
	for range entries {
		if err := c.nextInvalidation(); err != nil {
			return err
		}
	}
	return nil
}

func (c *consoleAccessRouteCache) nextInvalidation() error {
	c.invalidateCalls++
	if c.invalidateCalls == c.failAt {
		return c.err
	}
	return nil
}

func (c *consoleAccessRouteCache) PutRevocation(
	_ context.Context,
	id biz.RouteRevocationID,
	tokens []string,
) ([]string, error) {
	entries := make([]string, 0, len(tokens))
	for _, token := range tokens {
		entries = append(entries, "entry:"+token)
	}
	c.revocations[id] = entries
	return append([]string(nil), entries...), nil
}

func (c *consoleAccessRouteCache) FindRevocation(
	_ context.Context,
	id biz.RouteRevocationID,
) ([]string, error) {
	entries, ok := c.revocations[id]
	if !ok {
		return nil, nil
	}
	return append([]string(nil), entries...), nil
}

func (c *consoleAccessRouteCache) DeleteRevocation(_ context.Context, id biz.RouteRevocationID) error {
	delete(c.revocations, id)
	return nil
}

type consoleAccessSubjectRepo struct {
	resolved []biz.ResolvedSubject
}

func (d *consoleAccessSubjectRepo) Lookup(context.Context, []biz.EnvironmentWebAppACLRef) ([]biz.ResolvedSubject, error) {
	return d.resolved, nil
}

func newConsoleAccessServiceForTest(
	db *consoleTestDB,
	environmentRepo biz.EnvironmentRepo,
	deploymentRepo biz.DeploymentRepo,
	apiKeyRepo biz.APIKeyRepo,
	routeCache *consoleAccessRouteCache,
) *ConsoleAccessService {
	environmentQuery := biz.NewEnvironmentQueryUsecase(environmentRepo, biz.EnvironmentPlacement{})
	apiKeys := biz.NewAPIKeyUsecase(apiKeyRepo, environmentRepo, routeCache, slog.Default())
	apiSettingRepo := appdeploydata.NewEnvironmentAPISettingRepo(db.enterprise)
	apiRoutes := biz.NewAPITokenRouteUsecase(biz.APITokenRouteUsecaseParams{
		APIKeys:     apiKeys,
		APISettings: apiSettingRepo,
		Deployments: deploymentRepo,
		Routes:      biz.NewDeploymentRouteProjector(environmentRepo, deploymentRepo, nil, nil),
		RouteCache:  routeCache,
		Logger:      slog.Default(),
	})
	subjects := &consoleAccessSubjectRepo{}
	return NewConsoleAccessService(
		biz.NewEnvironmentWebAppSettingUsecase(appdeploydata.NewEnvironmentWebAppSettingRepo(db.enterprise), environmentRepo, subjects),
		biz.NewEnvironmentAPISettingUsecase(apiSettingRepo, environmentRepo, apiRoutes),
		apiKeys,
		subjects,
		environmentQuery,
		DifyServiceAPIURL("https://api.example.com/v1"),
		DifyWebAppURL("https://app.example.com/"),
	)
}

func seedConsoleAccessEnvironment(
	t *testing.T,
	db *consoleTestDB,
	environment *biz.Environment,
) biz.EnvironmentRepo {
	t.Helper()
	environment.Mode = appdeploy.EnvironmentModeShared
	environment.Backend = appdeploy.EnvironmentBackendKubernetes
	environment.Namespace = "console-access"
	environment.CPUPool = appdeploy.MilliCPUPerCore
	environment.AssignmentRevision = 1
	environment.Version = 1
	environment.CreatedBy = uuid.New()
	environment.CreatedAt = time.Now().UTC()
	environment.UpdatedAt = environment.CreatedAt
	repo := appdeploydata.NewEnvironmentRepo(db.enterprise)
	createEnvironmentInTx(t, repo, environment)
	return repo
}

func TestConsoleAccess_UnknownEnvironmentIsNotFound(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID).String()
	environmentID := uuid.New().String()
	service := newConsoleAccessServiceForTest(
		db,
		appdeploydata.NewEnvironmentRepo(db.enterprise),
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		appdeploydata.NewAPIKeyRepo(db.enterprise),
		newConsoleAccessRouteCache(),
	)
	ctx := newConsoleContext(t, db, principal, appID)

	tests := map[string]func() error{
		"GetEnvironmentSite": func() error {
			_, err := service.GetEnvironmentSite(ctx, &v1.GetEnvironmentSiteRequest{AppId: appID, EnvironmentId: environmentID})
			return err
		},
		"UpdateEnvironmentAPI": func() error {
			_, err := service.UpdateEnvironmentAPI(ctx, &v1.UpdateEnvironmentAPIRequest{
				AppId: appID, EnvironmentId: environmentID, Api: &v1.EnvironmentAPIUpdate{Enabled: true},
			})
			return err
		},
		"UpdateEnvironmentWebAppAccessMode": func() error {
			_, err := service.UpdateEnvironmentWebAppAccessMode(ctx, &v1.UpdateEnvironmentWebAppAccessModeRequest{AppId: appID, EnvironmentId: environmentID})
			return err
		},
		"ListEnvironmentApiKeys": func() error {
			_, err := service.ListEnvironmentApiKeys(ctx, &v1.ListEnvironmentApiKeysRequest{AppId: appID, EnvironmentId: environmentID})
			return err
		},
		"CreateEnvironmentApiKey": func() error {
			_, err := service.CreateEnvironmentApiKey(ctx, &v1.CreateEnvironmentApiKeyRequest{AppId: appID, EnvironmentId: environmentID})
			return err
		},
		"DeleteEnvironmentApiKey": func() error {
			_, err := service.DeleteEnvironmentApiKey(ctx, &v1.DeleteEnvironmentApiKeyRequest{AppId: appID, EnvironmentId: environmentID, ApiKeyId: uuid.NewString()})
			return err
		},
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Equal(t, 404, int(errors.Code(err)), "got %v", err)
			require.Equal(t, v1.ErrorReason_APPDEPLOY_ENVIRONMENT_NOT_FOUND.String(), errors.Reason(err))
		})
	}
}

func TestConsoleAccess_MutationsRejectDeletingEnvironment(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Deleting", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		appdeploydata.NewAPIKeyRepo(db.enterprise),
		newConsoleAccessRouteCache(),
	)
	fenceEnvironmentDeletion(t, db.enterprise, environment.ID)
	ctx := newConsoleContext(t, db, principal, appID.String())

	tests := map[string]func() error{
		"UpdateEnvironmentSite": func() error {
			_, err := service.UpdateEnvironmentSite(ctx, &v1.UpdateEnvironmentSiteRequest{
				AppId: appID.String(), EnvironmentId: environment.ID.String(), Site: &v1.EnvironmentSiteUpdate{Enabled: true},
			})
			return err
		},
		"ResetEnvironmentSiteAccessToken": func() error {
			_, err := service.ResetEnvironmentSiteAccessToken(ctx, &v1.ResetEnvironmentSiteAccessTokenRequest{
				AppId: appID.String(), EnvironmentId: environment.ID.String(),
			})
			return err
		},
		"UpdateEnvironmentAPI": func() error {
			_, err := service.UpdateEnvironmentAPI(ctx, &v1.UpdateEnvironmentAPIRequest{
				AppId: appID.String(), EnvironmentId: environment.ID.String(), Api: &v1.EnvironmentAPIUpdate{Enabled: true},
			})
			return err
		},
		"UpdateEnvironmentWebAppAccessMode": func() error {
			_, err := service.UpdateEnvironmentWebAppAccessMode(ctx, &v1.UpdateEnvironmentWebAppAccessModeRequest{
				AppId: appID.String(), EnvironmentId: environment.ID.String(),
				Access: &v1.EnvironmentWebAppAccessModeUpdate{AccessMode: access.ModePublic.String()},
			})
			return err
		},
		"CreateEnvironmentApiKey": func() error {
			_, err := service.CreateEnvironmentApiKey(ctx, &v1.CreateEnvironmentApiKeyRequest{
				AppId: appID.String(), EnvironmentId: environment.ID.String(),
			})
			return err
		},
		"DeleteEnvironmentApiKey": func() error {
			_, err := service.DeleteEnvironmentApiKey(ctx, &v1.DeleteEnvironmentApiKeyRequest{
				AppId: appID.String(), EnvironmentId: environment.ID.String(), ApiKeyId: uuid.NewString(),
			})
			return err
		},
	}
	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			err := call()
			require.Equal(t, 404, int(errors.Code(err)), "got %v", err)
			require.Equal(t, v1.ErrorReason_APPDEPLOY_ENVIRONMENT_NOT_FOUND.String(), errors.Reason(err))
		})
	}

	_, err := service.GetEnvironmentSite(ctx, &v1.GetEnvironmentSiteRequest{
		AppId: appID.String(), EnvironmentId: environment.ID.String(),
	})
	require.NoError(t, err)
	_, err = service.ListEnvironmentApiKeys(ctx, &v1.ListEnvironmentApiKeysRequest{
		AppId: appID.String(), EnvironmentId: environment.ID.String(),
	})
	require.NoError(t, err)
}

func TestAccessCreationUsecasesRejectDeletingEnvironment(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Deleting", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	apiKeys := appdeploydata.NewAPIKeyRepo(db.enterprise)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		apiKeys,
		newConsoleAccessRouteCache(),
	)
	fenceEnvironmentDeletion(t, db.enterprise, environment.ID)
	ref := biz.DeploymentRef{TenantID: principal.tenantID, AppID: appID, EnvironmentID: environment.ID}

	_, err := service.apiKeys.Create(t.Context(), biz.CreateAPIKeyCmd{Ref: ref, CreatedBy: principal.accountID})
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
	_, err = service.apiSettings.SetEnabled(t.Context(), ref, true)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
	_, err = service.webAppSettings.SetEnabled(t.Context(), ref, false)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)

	keys, err := apiKeys.ListByDeployment(t.Context(), ref)
	require.NoError(t, err)
	require.Empty(t, keys)
	_, err = appdeploydata.NewEnvironmentAPISettingRepo(db.enterprise).Get(t.Context(), ref)
	require.ErrorIs(t, err, biz.ErrEnvironmentAPISettingNotFound)
	_, err = appdeploydata.NewEnvironmentWebAppSettingRepo(db.enterprise).Get(t.Context(), ref)
	require.ErrorIs(t, err, biz.ErrEnvironmentWebAppSettingNotFound)
}

func TestConsoleAccess_GetEnvironmentSiteAndAPIReturnDefaults(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{
		ID:                 uuid.New(),
		Name:               "Staging",
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		Namespace:          "console-access",
		CPUPool:            appdeploy.MilliCPUPerCore,
		Status:             appdeploy.EnvironmentStatusReady,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          time.Now().UTC(),
		UpdatedAt:          time.Now().UTC(),
	}
	environments := appdeploydata.NewEnvironmentRepo(db.enterprise)
	createEnvironmentInTx(t, environments, environment)
	deployments := appdeploydata.NewDeploymentRepo(db.enterprise, nil)
	apiKeys := appdeploydata.NewAPIKeyRepo(db.enterprise)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		deployments,
		apiKeys,
		newConsoleAccessRouteCache(),
	)

	_, err := service.webAppSettings.SetEnabled(context.Background(), biz.DeploymentRef{
		TenantID: principal.tenantID, AppID: appID, EnvironmentID: environment.ID,
	}, false)
	require.NoError(t, err)
	site, err := service.GetEnvironmentSite(
		newConsoleContext(t, db, principal, appID.String()),
		&v1.GetEnvironmentSiteRequest{AppId: appID.String(), EnvironmentId: environment.ID.String()},
	)
	require.NoError(t, err)
	require.False(t, site.Enabled)
	require.Equal(t, "private_all", site.AccessMode)
	require.Regexp(t, `^[A-Za-z0-9]{16}$`, site.Code)
	require.Equal(t, "https://app.example.com", site.AppBaseUrl)

	api, err := service.GetEnvironmentAPI(
		newConsoleContext(t, db, principal, appID.String()),
		&v1.GetEnvironmentAPIRequest{AppId: appID.String(), EnvironmentId: environment.ID.String()},
	)
	require.NoError(t, err)
	require.False(t, api.Enabled)
	require.Equal(t, "https://api.example.com/v2", api.BaseUrl)
	require.Zero(t, api.ApiKeyCount)
	keys, err := apiKeys.ListByDeployment(t.Context(), biz.DeploymentRef{
		TenantID: principal.tenantID, AppID: appID, EnvironmentID: environment.ID,
	})
	require.NoError(t, err)
	require.Empty(t, keys)
}

func TestConsoleAccess_UpdatesSiteAndAPIIndependently(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		appdeploydata.NewAPIKeyRepo(db.enterprise),
		newConsoleAccessRouteCache(),
	)
	ctx := newConsoleContext(t, db, principal, appID.String())

	site, err := service.UpdateEnvironmentSite(ctx, &v1.UpdateEnvironmentSiteRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
		Site:          &v1.EnvironmentSiteUpdate{Enabled: true},
	})
	require.NoError(t, err)
	require.True(t, site.Enabled)

	api, err := service.UpdateEnvironmentAPI(ctx, &v1.UpdateEnvironmentAPIRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
		Api:           &v1.EnvironmentAPIUpdate{Enabled: true},
	})
	require.NoError(t, err)
	require.True(t, api.Enabled)

	site, err = service.UpdateEnvironmentSite(ctx, &v1.UpdateEnvironmentSiteRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
		Site:          &v1.EnvironmentSiteUpdate{Enabled: false},
	})
	require.NoError(t, err)
	require.False(t, site.Enabled)

	api, err = service.GetEnvironmentAPI(ctx, &v1.GetEnvironmentAPIRequest{
		AppId: appID.String(), EnvironmentId: environment.ID.String(),
	})
	require.NoError(t, err)
	require.True(t, api.Enabled)
}

func TestConsoleAccess_ResetEnvironmentSiteAccessTokenPreservesSettings(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		appdeploydata.NewAPIKeyRepo(db.enterprise),
		newConsoleAccessRouteCache(),
	)

	ctx := newConsoleContext(t, db, principal, appID.String())
	site, err := service.UpdateEnvironmentSite(
		ctx,
		&v1.UpdateEnvironmentSiteRequest{
			AppId: appID.String(), EnvironmentId: environment.ID.String(), Site: &v1.EnvironmentSiteUpdate{Enabled: true},
		},
	)
	require.NoError(t, err)
	originalCode := site.Code

	site, err = service.ResetEnvironmentSiteAccessToken(
		ctx,
		&v1.ResetEnvironmentSiteAccessTokenRequest{
			AppId: appID.String(), EnvironmentId: environment.ID.String(),
		},
	)
	require.NoError(t, err)
	require.True(t, site.Enabled)
	require.NotEqual(t, originalCode, site.Code)

	site, err = service.GetEnvironmentSite(
		newConsoleContext(t, db, principal, appID.String()),
		&v1.GetEnvironmentSiteRequest{AppId: appID.String(), EnvironmentId: environment.ID.String()},
	)
	require.NoError(t, err)
	require.True(t, site.Enabled)
	require.NotEqual(t, originalCode, site.Code)
}

func TestConsoleAccess_UpdateEnvironmentWebAppAccessModeUsesSubjects(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		appdeploydata.NewAPIKeyRepo(db.enterprise),
		newConsoleAccessRouteCache(),
	)
	accountID := uuid.New()
	groupID := uuid.New()

	_, err := service.UpdateEnvironmentWebAppAccessMode(
		newConsoleContext(t, db, principal, appID.String()),
		&v1.UpdateEnvironmentWebAppAccessModeRequest{
			AppId:         appID.String(),
			EnvironmentId: environment.ID.String(),
			Access: &v1.EnvironmentWebAppAccessModeUpdate{
				AccessMode: access.ModePrivate.String(),
				Subjects: []*v1.EnvironmentWebAppSubject{
					{
						SubjectId:   accountID.String(),
						SubjectType: access.SubjectTypeAccount.String(),
						AccountData: &v1.EnvironmentWebAppSubject_AccountData{Name: "ignored"},
					},
					{
						SubjectId:   groupID.String(),
						SubjectType: access.SubjectTypeGroup.String(),
						GroupData:   &v1.EnvironmentWebAppSubject_GroupData{Name: "ignored"},
					},
				},
			},
		},
	)
	require.NoError(t, err)

	setting, err := service.webAppSettings.GetOrDefault(t.Context(), biz.DeploymentRef{
		TenantID: principal.tenantID, AppID: appID, EnvironmentID: environment.ID,
	})
	require.NoError(t, err)
	require.Equal(t, access.ModePrivate, setting.Mode)
	require.Len(t, setting.Subjects, 2)
	require.Equal(t, accountID, setting.Subjects[0].SubjectID)
	require.Equal(t, access.SubjectTypeAccount, setting.Subjects[0].SubjectType)
	require.Equal(t, groupID, setting.Subjects[1].SubjectID)
	require.Equal(t, access.SubjectTypeGroup, setting.Subjects[1].SubjectType)
}

func TestConsoleAccess_GetEnvironmentWebAppSubjectsReturnsSubjects(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		appdeploydata.NewAPIKeyRepo(db.enterprise),
		newConsoleAccessRouteCache(),
	)
	accountID := uuid.New()
	groupID := uuid.New()
	missingID := uuid.New()
	_, err := service.webAppSettings.Put(t.Context(), biz.PutEnvironmentWebAppSettingCmd{
		Ref:  biz.DeploymentRef{TenantID: principal.tenantID, AppID: appID, EnvironmentID: environment.ID},
		Mode: access.ModePrivate,
		Subjects: []biz.EnvironmentWebAppACLRef{
			{SubjectType: access.SubjectTypeAccount, SubjectID: accountID},
			{SubjectType: access.SubjectTypeGroup, SubjectID: groupID},
			{SubjectType: access.SubjectTypeAccount, SubjectID: missingID},
		},
	})
	require.NoError(t, err)
	service.subjects = &consoleAccessSubjectRepo{resolved: []biz.ResolvedSubject{
		{
			SubjectType: access.SubjectTypeAccount,
			SubjectID:   accountID,
			Account:     &biz.SubjectAccount{ID: accountID, Name: "Alice", Email: "alice@example.com", Avatar: "avatar"},
		},
		{
			SubjectType: access.SubjectTypeGroup,
			SubjectID:   groupID,
			Group:       &biz.SubjectGroup{ID: groupID, Name: "Finance", GroupSize: 12},
		},
		{SubjectType: access.SubjectTypeAccount, SubjectID: missingID, Missing: true},
	}}

	response, err := service.GetEnvironmentWebAppSubjects(
		newConsoleContext(t, db, principal, appID.String()),
		&v1.GetEnvironmentWebAppSubjectsRequest{AppId: appID.String(), EnvironmentId: environment.ID.String()},
	)
	require.NoError(t, err)
	require.Len(t, response.Subjects, 3)
	require.Equal(t, "Alice", response.Subjects[0].GetAccountData().GetName())
	require.Equal(t, int32(12), response.Subjects[1].GetGroupData().GetGroupSize())
	require.Equal(t, missingID.String(), response.Subjects[2].GetSubjectId())
	require.Nil(t, response.Subjects[2].GetAccountData())
	require.Nil(t, response.Subjects[2].GetGroupData())
}

func TestAccessSubjectsFromProtoRejectsInvalidIdentity(t *testing.T) {
	t.Run("subject id", func(t *testing.T) {
		_, err := accessSubjectsFromProto([]*v1.EnvironmentWebAppSubject{{
			SubjectId: "invalid", SubjectType: access.SubjectTypeAccount.String(),
		}})
		require.Equal(t, 400, int(errors.Code(err)))
		require.Equal(t, v1.ErrorReason_APPDEPLOY_INVALID_SUBJECT_ID.String(), errors.Reason(err))
	})

	t.Run("subject type", func(t *testing.T) {
		_, err := accessSubjectsFromProto([]*v1.EnvironmentWebAppSubject{{
			SubjectId: uuid.NewString(), SubjectType: "team",
		}})
		require.Equal(t, 400, int(errors.Code(err)))
		require.Equal(t, v1.ErrorReason_APPDEPLOY_INVALID_ARGUMENT.String(), errors.Reason(err))
	})
}

func TestConsoleAccess_EnvironmentAPIKeysStayWithinAuthorizedScope(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	repo := appdeploydata.NewAPIKeyRepo(db.enterprise)
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		repo,
		newConsoleAccessRouteCache(),
	)
	ctx := newConsoleContext(t, db, principal, appID.String())

	created, err := service.CreateEnvironmentApiKey(ctx, &v1.CreateEnvironmentApiKeyRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(created.Token, "app-"))
	require.Equal(t, "app", created.Type)
	stored, err := repo.Get(t.Context(), uuid.MustParse(created.Id))
	require.NoError(t, err)
	require.Equal(t, principal.tenantID, stored.TenantID)

	listed, err := service.ListEnvironmentApiKeys(ctx, &v1.ListEnvironmentApiKeysRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
	})
	require.NoError(t, err)
	require.Len(t, listed.Data, 1)
	require.Equal(t, created.Token, listed.Data[0].Token)

	_, err = service.DeleteEnvironmentApiKey(ctx, &v1.DeleteEnvironmentApiKeyRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
		ApiKeyId:      created.Id,
	})
	require.NoError(t, err)
	_, err = repo.Get(t.Context(), uuid.MustParse(created.Id))
	require.ErrorIs(t, err, biz.ErrAPIKeyNotFound)
	remaining, err := repo.ListByDeployment(t.Context(), biz.DeploymentRef{
		TenantID: principal.tenantID, AppID: appID, EnvironmentID: environment.ID,
	})
	require.NoError(t, err)
	require.Empty(t, remaining)
}

func TestConsoleAccess_DeleteEnvironmentAPIKeyHidesForeignScope(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	foreignKey := &biz.APIKey{
		ID:            uuid.New(),
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environment.ID,
		Token:         "app-foreign",
	}
	repo := appdeploydata.NewAPIKeyRepo(db.enterprise)
	foreignKey.CreatedBy = uuid.New()
	foreignKey.CreatedAt = time.Now().UTC()
	createAPIKeyInTx(t, repo, foreignKey)
	cache := newConsoleAccessRouteCache()
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		repo,
		cache,
	)

	_, err := service.DeleteEnvironmentApiKey(newConsoleContext(t, db, principal, appID.String()), &v1.DeleteEnvironmentApiKeyRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
		ApiKeyId:      foreignKey.ID.String(),
	})
	require.Error(t, err)
	require.Equal(t, 404, int(errors.Code(err)))
	require.Equal(t, v1.ErrorReason_APPDEPLOY_API_KEY_NOT_FOUND.String(), errors.Reason(err))
	stored, getErr := repo.Get(t.Context(), foreignKey.ID)
	require.NoError(t, getErr)
	require.Equal(t, foreignKey.Token, stored.Token)
	require.Empty(t, cache.revocations)
}

func TestConsoleAccess_DeleteEnvironmentAPIKeyRetriesPostDeleteInvalidation(t *testing.T) {
	db := newConsoleTestDB(t)
	principal := db.seedPrincipal(t, account.MemberStatusActive.String(), workspace.WorkspaceStatusNormal.String())
	appID := db.seedApp(t, principal.tenantID)
	environment := &biz.Environment{ID: uuid.New(), Name: "Staging", Status: appdeploy.EnvironmentStatusReady}
	environments := seedConsoleAccessEnvironment(t, db, environment)
	repo := appdeploydata.NewAPIKeyRepo(db.enterprise)
	cache := newConsoleAccessRouteCache()
	service := newConsoleAccessServiceForTest(
		db,
		environments,
		appdeploydata.NewDeploymentRepo(db.enterprise, nil),
		repo,
		cache,
	)
	ctx := newConsoleContext(t, db, principal, appID.String())

	created, err := service.CreateEnvironmentApiKey(ctx, &v1.CreateEnvironmentApiKeyRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
	})
	require.NoError(t, err)

	cache.invalidateCalls = 0
	cache.failAt = 2
	cache.err = stderrors.New("redis publish failed")
	request := &v1.DeleteEnvironmentApiKeyRequest{
		AppId:         appID.String(),
		EnvironmentId: environment.ID.String(),
		ApiKeyId:      created.Id,
	}
	_, err = service.DeleteEnvironmentApiKey(ctx, request)
	require.Error(t, err)
	_, getErr := repo.Get(t.Context(), uuid.MustParse(created.Id))
	require.ErrorIs(t, getErr, biz.ErrAPIKeyNotFound, "the key row is already deleted when post-delete invalidation fails")
	require.Len(t, cache.revocations, 1)

	cache.failAt = 0
	_, err = service.DeleteEnvironmentApiKey(ctx, request)
	require.NoError(t, err)
	require.Empty(t, cache.revocations, "successful service retry must clear the revocation record")
}
