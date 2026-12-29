package biz

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/data"
	dify_ent "github.com/langgenius/dify-enterprise/pkg/data/dify/ent"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"github.com/langgenius/dify-enterprise/pkg/difyclient/apiv1"
	enterpriserrors "github.com/langgenius/dify-enterprise/pkg/enterprise/errors"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redisutil"
	"github.com/langgenius/dify-enterprise/pkg/workspace"
	"github.com/langgenius/dify-enterprise/test/testdb"
)

type appDeployWorkspaceLifecycleSpy struct {
	prepared bool
	err      error
	calls    []uuid.UUID
}

type workspaceCleanupSpy struct {
	apiv1.Workspace
	err   error
	calls []string
}

func (s *workspaceCleanupSpy) CleanupResources(_ context.Context, id string) error {
	s.calls = append(s.calls, id)
	return s.err
}

type workspaceCleanupDifyClient struct {
	apiv1.Interface
	workspace *workspaceCleanupSpy
}

func (c *workspaceCleanupDifyClient) APIV1() apiv1.Interface     { return c }
func (c *workspaceCleanupDifyClient) Workspace() apiv1.Workspace { return c.workspace }

type cleanupAdminRepo struct {
	AdminWorkspaceRepo
	delete func(context.Context, string) error
}

func (r *cleanupAdminRepo) Delete(ctx context.Context, id string) error { return r.delete(ctx, id) }

type cleanupAdminMembers struct {
	AdminWorkspaceMemberRepo
	calls []string
}

func (r *cleanupAdminMembers) DeleteByWorkspaceID(_ context.Context, id string) error {
	r.calls = append(r.calls, id)
	return nil
}

func TestAdminWorkspaceDeleteRequiresCleanupBeforeDeletingTenantAndMembers(t *testing.T) {
	for _, fail := range []bool{false, true} {
		name := "success"
		if fail {
			name = "cleanup failure"
		}
		t.Run(name, func(t *testing.T) {
			dashboard, tenantID, db, lifecycle := newWorkspaceDeletionHarness(t)
			lifecycle.prepared = true
			cleanup := &workspaceCleanupSpy{}
			if fail {
				cleanup.err = errors.New("Dify unavailable")
			}
			members := &cleanupAdminMembers{}
			deleted := false
			admin := &AdminWorkspaceUsecase{
				workspaceRepo: &cleanupAdminRepo{delete: func(ctx context.Context, id string) error {
					require.Equal(t, []string{id}, cleanup.calls)
					deleted = true
					return dashboard.repo.Delete(ctx, id)
				}},
				workspaceMemberRepo: members,
				difyClient:          &workspaceCleanupDifyClient{workspace: cleanup},
				difyRedis:           dashboard.difyRedis,
				logger:              dashboard.logger,
				defaultWorkspace:    dashboard.defaultWorkspace,
				appDeployLifecycle:  lifecycle,
				serverConf:          dashboard.serverConf,
			}
			err := admin.Delete(t.Context(), tenantID.String())
			require.Equal(t, fail, err != nil)
			require.Equal(t, !fail, deleted)
			_, lookupErr := db.Tenant.Get(t.Context(), tenantID)
			if fail {
				require.ErrorContains(t, err, "Dify unavailable")
				require.NoError(t, lookupErr)
				require.Empty(t, members.calls)
			} else {
				require.Error(t, lookupErr)
				require.Equal(t, []string{tenantID.String()}, members.calls)
			}
		})
	}
}

func TestWorkspaceDeleteRetainsTenantOnCleanupFailure(t *testing.T) {
	uc, tenantID, db, lifecycle := newWorkspaceDeletionHarness(t)
	lifecycle.prepared = true
	cleanup := &workspaceCleanupSpy{err: errors.New("Dify unavailable")}
	uc.difyClient = &workspaceCleanupDifyClient{workspace: cleanup}
	_, err := uc.Delete(t.Context(), tenantID.String())
	require.ErrorIs(t, err, cleanup.err)
	require.Equal(t, []string{tenantID.String()}, cleanup.calls)
	_, err = db.Tenant.Get(t.Context(), tenantID)
	require.NoError(t, err)
}

func (s *appDeployWorkspaceLifecycleSpy) PrepareWorkspaceDeletion(_ context.Context, workspaceID uuid.UUID) (bool, error) {
	s.calls = append(s.calls, workspaceID)
	return s.prepared, s.err
}

func TestWorkspaceDeletePreparesAppDeployMetadataSynchronously(t *testing.T) {
	uc, tenantID, difyClient, lifecycle := newWorkspaceDeletionHarness(t)
	lifecycle.prepared = true

	_, err := uc.Delete(t.Context(), tenantID.String())
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{tenantID}, lifecycle.calls)
	require.Equal(t, []string{tenantID.String()}, uc.difyClient.APIV1().Workspace().(*workspaceCleanupSpy).calls)
	_, err = difyClient.Tenant.Get(t.Context(), tenantID)
	require.Error(t, err)
}

func TestWorkspaceDeleteBlocksActiveAppDeployments(t *testing.T) {
	uc, tenantID, difyClient, lifecycle := newWorkspaceDeletionHarness(t)
	lifecycle.prepared = false

	_, err := uc.Delete(t.Context(), tenantID.String())
	require.ErrorIs(t, err, enterpriserrors.ErrorWorkspaceHasActiveAppDeployments)
	require.Equal(t, []uuid.UUID{tenantID}, lifecycle.calls)
	require.Empty(t, uc.difyClient.APIV1().Workspace().(*workspaceCleanupSpy).calls)
	_, err = difyClient.Tenant.Get(t.Context(), tenantID)
	require.NoError(t, err)
}

func TestWorkspaceDeleteFailsClosedWhenAppDeployPreparationFails(t *testing.T) {
	uc, tenantID, difyClient, lifecycle := newWorkspaceDeletionHarness(t)
	prepareErr := errors.New("appdeploy unavailable")
	lifecycle.err = prepareErr

	_, err := uc.Delete(t.Context(), tenantID.String())
	require.ErrorIs(t, err, prepareErr)
	_, err = difyClient.Tenant.Get(t.Context(), tenantID)
	require.NoError(t, err)
}

func newWorkspaceDeletionHarness(t *testing.T) (*WorkspaceUsecase, uuid.UUID, data.DifyClient, *appDeployWorkspaceLifecycleSpy) {
	t.Helper()
	ds := testdb.NewUniqueTestDataSource()
	enterpriseClient, err := data.NewEnterpriseClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*enterprise_ent.Client)(enterpriseClient).Close() })
	difyClient, err := data.NewDifyClientWithMigrateForTest(ds)
	require.NoError(t, err)
	t.Cleanup(func() { _ = (*dify_ent.Client)(difyClient).Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	wsRepo := workspace.NewWorkspaceRepo(enterpriseClient, difyClient, logger)
	defaultWorkspace := NewDefaultWorkspaceUsecase(
		sysconf.NewSysConfigRepo(enterpriseClient),
		wsRepo,
		nil,
		nil,
		logger,
		&conf.Server{Dify: &conf.Server_Dify{}},
	)
	mini := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: mini.Addr()})
	t.Cleanup(func() { require.NoError(t, redisClient.Close()) })
	tenantID := uuid.New()
	now := time.Now().UTC()
	_, err = difyClient.Tenant.Create().
		SetID(tenantID).
		SetName("workspace").
		SetStatus("normal").
		SetPlan("basic").
		SetCreatedAt(now).
		SetEncryptPublicKey("").
		SetCustomConfig("{}").
		SetUpdatedAt(now).
		Save(t.Context())
	require.NoError(t, err)
	lifecycle := &appDeployWorkspaceLifecycleSpy{}
	return &WorkspaceUsecase{
		difyClient:         &workspaceCleanupDifyClient{workspace: &workspaceCleanupSpy{}},
		repo:               wsRepo,
		logger:             logger,
		difyRedis:          redisutil.NewDifyRedis(redisClient),
		defaultWorkspace:   defaultWorkspace,
		appDeployLifecycle: lifecycle,
		serverConf:         &conf.Server{Enterprise: &conf.Server_Enterprise{CleanupWorkspaceResources: true}},
	}, tenantID, difyClient, lifecycle
}

func TestWorkspaceDeleteSkipsCleanupWhenDisabled(t *testing.T) {
	for _, config := range []*conf.Server{nil, {}, {Enterprise: &conf.Server_Enterprise{CleanupWorkspaceResources: false}}} {
		t.Run("disabled", func(t *testing.T) {
			uc, tenantID, db, lifecycle := newWorkspaceDeletionHarness(t)
			uc.serverConf = config
			lifecycle.prepared = true
			cleanup := &workspaceCleanupSpy{err: errors.New("must not call cleanup")}
			uc.difyClient = &workspaceCleanupDifyClient{workspace: cleanup}
			_, err := uc.Delete(t.Context(), tenantID.String())
			require.NoError(t, err)
			require.Empty(t, cleanup.calls)
			_, err = db.Tenant.Get(t.Context(), tenantID)
			require.Error(t, err)
		})
	}
}

func TestAdminWorkspaceDeleteSkipsCleanupWhenDisabled(t *testing.T) {
	for _, config := range []*conf.Server{nil, {}, {Enterprise: &conf.Server_Enterprise{CleanupWorkspaceResources: false}}} {
		t.Run("disabled", func(t *testing.T) {
			dashboard, tenantID, db, lifecycle := newWorkspaceDeletionHarness(t)
			lifecycle.prepared = true
			cleanup := &workspaceCleanupSpy{err: errors.New("must not call cleanup")}
			members := &cleanupAdminMembers{}
			admin := &AdminWorkspaceUsecase{
				workspaceRepo:       &cleanupAdminRepo{delete: dashboard.repo.Delete},
				workspaceMemberRepo: members,
				difyClient:          &workspaceCleanupDifyClient{workspace: cleanup},
				difyRedis:           dashboard.difyRedis,
				logger:              dashboard.logger,
				defaultWorkspace:    dashboard.defaultWorkspace,
				appDeployLifecycle:  lifecycle,
				serverConf:          config,
			}
			require.NoError(t, admin.Delete(t.Context(), tenantID.String()))
			require.Empty(t, cleanup.calls)
			require.Equal(t, []string{tenantID.String()}, members.calls)
			_, err := db.Tenant.Get(t.Context(), tenantID)
			require.Error(t, err)
		})
	}
}
