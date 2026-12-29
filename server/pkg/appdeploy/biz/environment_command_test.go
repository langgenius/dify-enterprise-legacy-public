package biz_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appdeploy "github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

//go:fix inline
func valuePtr[T any](value T) *T {
	return new(value)
}

var testEnvironmentPlacement = biz.EnvironmentPlacement{
	Backend:                   appdeploy.EnvironmentBackendKubernetes,
	Namespace:                 "enterprise",
	ArbitraryNamespaceEnabled: true,
}

type fakeEnvironmentProvisioner struct {
	gotSpec  biz.EnvironmentSpec
	called   bool
	applied  []uuid.UUID
	tornDown []uuid.UUID
	result   biz.ConnectionResult
	err      error
	applyErr error
}

func (p *fakeEnvironmentProvisioner) Backend() appdeploy.EnvironmentBackend {
	return appdeploy.EnvironmentBackendKubernetes
}

func (*fakeEnvironmentProvisioner) CheckEnvironmentAccess(context.Context, biz.EnvironmentSpec) error {
	return nil
}

func (p *fakeEnvironmentProvisioner) ReconcileEnvironment(_ context.Context, spec biz.EnvironmentSpec) error {
	p.applied = append(p.applied, spec.EnvironmentID)
	return p.applyErr
}

func (p *fakeEnvironmentProvisioner) TeardownEnvironment(_ context.Context, spec biz.EnvironmentSpec) error {
	p.tornDown = append(p.tornDown, spec.EnvironmentID)
	return nil
}

func (p *fakeEnvironmentProvisioner) TestConnection(_ context.Context, spec biz.EnvironmentSpec) (biz.ConnectionResult, error) {
	p.called, p.gotSpec = true, spec
	return p.result, p.err
}

type fakeAppRunnerCPULimiter struct {
	limit int
	err   error
}

func (f fakeAppRunnerCPULimiter) GetAppRunnerEnvCPULimit(context.Context) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	if f.limit == 0 {
		return 24, nil
	}
	return f.limit, nil
}

func buildEnvironmentCommandUsecase(t *testing.T, db *environmentTestDB, limit int) (*biz.EnvironmentCommandUsecase, *fakeEnvironmentProvisioner) {
	return buildEnvironmentCommandUsecaseWithPlacement(t, db, limit, testEnvironmentPlacement, noopConvergeRequester{})
}

func buildEnvironmentCommandUsecaseWithPlacement(
	t *testing.T,
	db *environmentTestDB,
	limit int,
	placement biz.EnvironmentPlacement,
	converge biz.EnvironmentConvergeRequester,
) (*biz.EnvironmentCommandUsecase, *fakeEnvironmentProvisioner) {
	t.Helper()
	provisioner := &fakeEnvironmentProvisioner{}
	provisioners := biz.EnvironmentProvisioners{
		appdeploy.EnvironmentBackendKubernetes: provisioner,
	}
	logger := discardLogger()
	reconcile := biz.NewEnvironmentReconciler(db.environments, db.runners, provisioners, logger)
	deletion := biz.NewEnvironmentDestroyer(
		db.deletion,
		newTestAPIKeyUsecase(t, &testAPIKeyRepo{}),
		provisioners,
	)
	uc := biz.NewEnvironmentCommandUsecase(biz.EnvironmentCommandUsecaseParams{
		Environments: db.environments,
		Provisioners: provisioners,
		Runners:      db.runners,
		Reconciler:   reconcile,
		Destroyer:    deletion,
		Converge:     converge,
		CPULimiter:   fakeAppRunnerCPULimiter{limit: limit},
		Placement:    placement,
		Logger:       logger,
	})
	return uc, provisioner
}

func newEnvironmentCommandUsecaseWithDeletion(
	t *testing.T,
	db *environmentTestDB,
	limit int,
	deletion biz.EnvironmentDeletionRepo,
) *biz.EnvironmentCommandUsecase {
	t.Helper()
	swapped := *db
	swapped.deletion = deletion
	uc, _ := buildEnvironmentCommandUsecase(t, &swapped, limit)
	return uc
}

// newEnvironmentCommandUsecaseWithoutProvisioner models a Kubernetes environment whose
// backend has no provisioner registered.
func newEnvironmentCommandUsecaseWithoutProvisioner(t *testing.T, db *environmentTestDB, limit int) *biz.EnvironmentCommandUsecase {
	t.Helper()
	logger := discardLogger()
	reconcile := biz.NewEnvironmentReconciler(db.environments, db.runners, nil, logger)
	deletion := biz.NewEnvironmentDestroyer(
		db.deletion, newTestAPIKeyUsecase(t, &testAPIKeyRepo{}), nil,
	)
	return biz.NewEnvironmentCommandUsecase(biz.EnvironmentCommandUsecaseParams{
		Environments: db.environments,
		Reconciler:   reconcile,
		Destroyer:    deletion,
		Converge:     noopConvergeRequester{},
		CPULimiter:   fakeAppRunnerCPULimiter{limit: limit},
		Placement:    testEnvironmentPlacement,
		Logger:       logger,
	})
}

func newEnvironmentCommandUsecase(t *testing.T, limit int) (*biz.EnvironmentCommandUsecase, biz.EnvironmentRepo, *fakeEnvironmentProvisioner) {
	t.Helper()
	db := newEnvironmentTestDB(t)
	uc, provisioner := buildEnvironmentCommandUsecase(t, db, limit)
	return uc, db.environments, provisioner
}

func validCreateCmd(name string) biz.CreateEnvironmentCmd {
	return biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      name,
		Mode:      appdeploy.EnvironmentModeShared,
		Backend:   appdeploy.EnvironmentBackendKubernetes,
		CPUPool:   mustMilliCPU(6),
		Namespace: "dify-" + uuid.NewString(),
	}
}

func TestEnvironmentCommandUsecase_Create(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 24)
	creatorID := uuid.New()

	env, err := uc.Create(context.Background(), biz.CreateEnvironmentCmd{
		CreatedBy:   creatorID,
		Name:        "staging",
		Description: "staging env",
		Mode:        appdeploy.EnvironmentModeIsolated,
		Backend:     appdeploy.EnvironmentBackendKubernetes,
		CPUPool:     mustMilliCPU(6),
		Namespace:   "dify-" + uuid.NewString(),
	})
	require.NoError(t, err)
	assert.NotEqual(t, uuid.Nil, env.ID)
	assert.Equal(t, "staging", env.Name)
	assert.Equal(t, appdeploy.EnvironmentModeIsolated, env.Mode)
	assert.Equal(t, mustMilliCPU(6), env.CPUPool)
	assert.Equal(t, creatorID, env.CreatedBy)
	assert.False(t, env.CreatedAt.IsZero())
	assert.Equal(t, "UTC", env.CreatedAt.Location().String())
	// Create provisions before it returns, and an isolated environment runs no
	// environment-level runner, so it is already ready by then — the version
	// carries the status write that settled it.
	assert.Equal(t, appdeploy.EnvironmentStatusReady, env.Status)
	assert.Equal(t, 2, env.Version)
}

func TestEnvironmentCommandUsecase_CreateAllowsSystemName(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 24)

	environment, err := uc.Create(t.Context(), validCreateCmd("system"))

	require.NoError(t, err)
	require.Equal(t, "system", environment.Name)
}

func TestEnvironmentCommandUsecase_CreateAcceptsFractionalCPUForIsolated(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 24)
	cmd := validCreateCmd("isolated")
	cmd.Mode = appdeploy.EnvironmentModeIsolated
	cmd.CPUPool = mustMilliCPU(1.5)

	environment, err := uc.Create(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, mustMilliCPU(1.5), environment.CPUPool)
}

func TestEnvironmentCommandUsecase_CreateRequiresExplicitMode(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 24)

	_, err := uc.Create(context.Background(), biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "staging",
		CPUPool:   mustMilliCPU(6),
		Namespace: "dify-" + uuid.NewString(),
	})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestEnvironmentCommandUsecase_CreatePlacesEnvironmentByDefault(t *testing.T) {
	t.Run("uses the placement backend and namespace by default", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)

		env, err := uc.Create(t.Context(), biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "defaulted",
			Mode:      appdeploy.EnvironmentModeShared,
			CPUPool:   mustMilliCPU(3),
		})

		require.NoError(t, err)
		assert.Equal(t, testEnvironmentPlacement.Backend, env.Backend)
		assert.Equal(t, testEnvironmentPlacement.Namespace, env.Namespace)
	})

	t.Run("keeps a requested namespace and trims it", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)

		env, err := uc.Create(t.Context(), biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "explicit",
			Mode:      appdeploy.EnvironmentModeShared,
			CPUPool:   mustMilliCPU(3),
			Namespace: "  app-runners  ",
		})

		require.NoError(t, err)
		assert.Equal(t, "app-runners", env.Namespace)
	})

	t.Run("leaves an external environment unnamespaced", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)

		env, err := uc.Create(t.Context(), biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "external",
			Mode:      appdeploy.EnvironmentModeShared,
			Backend:   appdeploy.EnvironmentBackendExternal,
			CPUPool:   mustMilliCPU(3),
		})

		require.NoError(t, err)
		assert.Empty(t, env.Namespace)
	})

	t.Run("rejects a Kubernetes environment with no namespace to place it in", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc := biz.NewEnvironmentCommandUsecase(biz.EnvironmentCommandUsecaseParams{
			Environments: db.environments,
			Converge:     noopConvergeRequester{},
			CPULimiter:   fakeAppRunnerCPULimiter{},
			Placement:    biz.EnvironmentPlacement{Backend: appdeploy.EnvironmentBackendKubernetes},
			Logger:       discardLogger(),
		})

		_, err := uc.Create(t.Context(), biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "nowhere",
			Mode:      appdeploy.EnvironmentModeShared,
			CPUPool:   mustMilliCPU(3),
		})

		require.ErrorIs(t, err, biz.ErrInvalidEnvironmentNamespace)
	})
}

func TestEnvironmentCommandUsecase_CreateExternal(t *testing.T) {
	db := newEnvironmentTestDB(t)
	uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)

	env, err := uc.Create(context.Background(), biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "local",
		Mode:      appdeploy.EnvironmentModeShared,
		Backend:   appdeploy.EnvironmentBackendExternal,
		CPUPool:   mustMilliCPU(2),
	})
	require.NoError(t, err)
	assert.Equal(t, appdeploy.EnvironmentBackendExternal, env.Backend)
	assert.Equal(t, mustMilliCPU(2), env.CPUPool)
	// An external environment has no infrastructure here to apply; it waits for
	// its own runner to dial in.
	assert.Empty(t, provisioner.applied)
}

func TestEnvironmentCommandUsecase_ExternalConsumesCPUQuota(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 8)
	ctx := context.Background()

	_, err := uc.Create(ctx, biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "external", Mode: appdeploy.EnvironmentModeShared, Backend: appdeploy.EnvironmentBackendExternal,
		CPUPool: mustMilliCPU(8),
	})
	require.NoError(t, err)

	cmd := validCreateCmd("kubernetes")
	cmd.CPUPool = mustMilliCPU(1)
	_, err = uc.Create(ctx, cmd)
	require.ErrorIs(t, err, biz.ErrAppRunnerEnvCPULimitExceeded)
}

func TestEnvironmentCommandUsecase_CreateExternalRejectsCPUQuotaExceeded(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 8)

	_, err := uc.Create(t.Context(), biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "external", Mode: appdeploy.EnvironmentModeShared, Backend: appdeploy.EnvironmentBackendExternal,
		CPUPool: mustMilliCPU(9),
	})
	require.ErrorIs(t, err, biz.ErrAppRunnerEnvCPULimitExceeded)
}

func TestEnvironmentCommandUsecase_CreateRejectsUnknownBackend(t *testing.T) {
	db := newEnvironmentTestDB(t)
	uc, _ := buildEnvironmentCommandUsecase(t, db, 24)

	_, err := uc.Create(context.Background(), biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "unknown", Mode: appdeploy.EnvironmentModeShared, Backend: appdeploy.EnvironmentBackend("unknown"), CPUPool: mustMilliCPU(2),
	})
	require.ErrorIs(t, err, biz.ErrInvalidArgument)
}

func TestEnvironmentCommandUsecase_CreateRejectsCPUQuotaExceeded(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 8)
	ctx := context.Background()

	cmd := validCreateCmd("env-a")
	cmd.CPUPool = mustMilliCPU(5)
	_, err := uc.Create(ctx, cmd)
	require.NoError(t, err)

	cmd = validCreateCmd("env-b")
	cmd.CPUPool = mustMilliCPU(4)
	_, err = uc.Create(ctx, cmd)
	assert.True(t, errors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded))
}

func TestEnvironmentCommandUsecase_CreateAllowsFractionalCPUWithinQuota(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 4)
	ctx := context.Background()

	cmd := validCreateCmd("env-a")
	cmd.CPUPool = mustMilliCPU(1.5)
	env, err := uc.Create(ctx, cmd)
	require.NoError(t, err)
	assert.Equal(t, mustMilliCPU(1.5), env.CPUPool)

	cmd = validCreateCmd("env-b")
	cmd.CPUPool = mustMilliCPU(2.3)
	_, err = uc.Create(ctx, cmd)
	require.NoError(t, err)

	cmd = validCreateCmd("env-c")
	cmd.CPUPool = mustMilliCPU(0.3)
	_, err = uc.Create(ctx, cmd)
	assert.True(t, errors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded))
}

func TestEnvironmentCommandUsecase_InvalidArguments(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 24)
	ctx := context.Background()
	newCmd := func(opts ...func(*biz.CreateEnvironmentCmd)) biz.CreateEnvironmentCmd {
		cmd := validCreateCmd("env")
		for _, opt := range opts {
			opt(&cmd)
		}
		return cmd
	}

	tests := []struct {
		name string
		cmd  biz.CreateEnvironmentCmd
	}{
		{"missing creator", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.CreatedBy = uuid.Nil })},
		{"empty name", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.Name = "   " })},
		{"missing mode", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.Mode = "" })},
		{"cpu is zero", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.CPUPool = 0 })},
		{"cpu is negative", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.CPUPool = -1 })},
		{"cpu is below minimum", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.CPUPool = 99 })},
		{"namespace contains spaces", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.Namespace = "test 2" })},
		{"namespace contains uppercase", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.Namespace = "Test" })},
		{"namespace exceeds 63 characters", newCmd(func(cmd *biz.CreateEnvironmentCmd) { cmd.Namespace = strings.Repeat("a", 64) })},
		{"external with kubernetes config", newCmd(func(cmd *biz.CreateEnvironmentCmd) {
			cmd.Backend = appdeploy.EnvironmentBackendExternal
		})},
		{"external isolated", newCmd(func(cmd *biz.CreateEnvironmentCmd) {
			cmd.Backend = appdeploy.EnvironmentBackendExternal
			cmd.Mode = appdeploy.EnvironmentModeIsolated
			cmd.Namespace = ""
		})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := uc.Create(ctx, tt.cmd)
			assert.True(t, errors.Is(err, biz.ErrInvalidArgument))
		})
	}
}

func TestEnvironmentCommandUsecase_CreateKubernetesInCluster(t *testing.T) {
	uc, _, _ := newEnvironmentCommandUsecase(t, 24)

	env, err := uc.Create(context.Background(), biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "in-cluster",
		Mode:      appdeploy.EnvironmentModeShared,
		Backend:   appdeploy.EnvironmentBackendKubernetes,
		CPUPool:   mustMilliCPU(3),
		Namespace: "payments-prod",
	})
	require.NoError(t, err)
	assert.Equal(t, "payments-prod", env.Namespace)
	assert.Equal(t, mustMilliCPU(3), env.CPUPool)
}

func TestEnvironmentCommandUsecase_CreateRejectsCustomNamespaceBeforePersistence(t *testing.T) {
	db := newEnvironmentTestDB(t)
	placement := biz.EnvironmentPlacement{
		Backend:   appdeploy.EnvironmentBackendKubernetes,
		Namespace: "enterprise",
	}
	uc, provisioner := buildEnvironmentCommandUsecaseWithPlacement(t, db, 24, placement, noopConvergeRequester{})

	_, err := uc.Create(t.Context(), biz.CreateEnvironmentCmd{
		CreatedBy: uuid.New(),
		Name:      "other-namespace",
		Mode:      appdeploy.EnvironmentModeShared,
		CPUPool:   mustMilliCPU(3),
		Namespace: "payments-prod",
	})

	require.ErrorIs(t, err, biz.ErrInvalidEnvironmentNamespace)
	require.False(t, provisioner.called)
	environments, listErr := db.environments.List(t.Context(), biz.ListEnvironmentsFilter{})
	require.NoError(t, listErr)
	require.Empty(t, environments)
}

func TestEnvironmentCommandUsecase_Update(t *testing.T) {
	ctx := context.Background()

	t.Run("happy path", func(t *testing.T) {
		uc, environments, _ := newEnvironmentCommandUsecase(t, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:          created.ID,
			Name:        new("prod-renamed"),
			Description: new("new desc"),
			CPUPool:     new(mustMilliCPU(8.0)),
		})
		require.NoError(t, err)
		assert.Equal(t, "prod-renamed", updated.Name)
		assert.Equal(t, "new desc", updated.Description)
		assert.Equal(t, mustMilliCPU(8), updated.CPUPool)

		reloaded, err := environments.Get(ctx, created.ID)
		require.NoError(t, err)
		assert.Equal(t, mustMilliCPU(8), reloaded.CPUPool, "changed cpu must persist")
	})

	t.Run("updates only present fields", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		cmd := validCreateCmd("prod")
		cmd.Description = "keep me"
		created, err := uc.Create(ctx, cmd)
		require.NoError(t, err)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:   created.ID,
			Name: new("prod-renamed"),
		})

		require.NoError(t, err)
		assert.Equal(t, "prod-renamed", updated.Name)
		assert.Equal(t, "keep me", updated.Description)
		assert.Equal(t, created.CPUPool, updated.CPUPool)
	})

	t.Run("clears a present empty description", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		cmd := validCreateCmd("prod")
		cmd.Description = "clear me"
		created, err := uc.Create(ctx, cmd)
		require.NoError(t, err)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:          created.ID,
			Description: new(""),
		})

		require.NoError(t, err)
		assert.Empty(t, updated.Description)
		assert.Equal(t, created.Name, updated.Name)
		assert.Equal(t, created.CPUPool, updated.CPUPool)
	})

	t.Run("identical values are a no-op", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)
		appliedByCreate := len(provisioner.applied)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:      created.ID,
			Name:    new(created.Name),
			CPUPool: new(created.CPUPool),
		})

		require.NoError(t, err)
		require.Equal(t, created.Version, updated.Version)
		require.Equal(t, appliedByCreate, len(provisioner.applied))
	})

	t.Run("a runner spec change reaches the cluster before the call returns", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)
		appliedByCreate := len(provisioner.applied)

		_, err = uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:      created.ID,
			Name:    new(created.Name),
			CPUPool: new(mustMilliCPU(8.0)),
		})
		require.NoError(t, err)
		require.Equal(t, appliedByCreate+1, len(provisioner.applied))
	})

	t.Run("a reconcile failure is accepted and handed to the convergence worker", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		converge := &recordingConvergeRequester{}
		uc, provisioner := buildEnvironmentCommandUsecaseWithPlacement(t, db, 24, testEnvironmentPlacement, converge)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)
		provisioner.applyErr = errors.New("cluster unreachable")

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:      created.ID,
			CPUPool: new(mustMilliCPU(8.0)),
		})

		require.NoError(t, err)
		assert.Equal(t, mustMilliCPU(8), updated.CPUPool)
		assert.Equal(t, []uuid.UUID{created.ID}, converge.pokes)
	})

	t.Run("a pending isolated environment reads back ready once the update bootstraps it", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "isolated-pending", appdeploy.EnvironmentStatusPending)
		environment.Mode = appdeploy.EnvironmentModeIsolated
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:   environment.ID,
			Name: new("isolated-renamed"),
		})

		require.NoError(t, err)
		require.Equal(t, "isolated-renamed", updated.Name)
		require.Equal(t, appdeploy.EnvironmentStatusReady, updated.Status)
		require.Equal(t, environment.Version+2, updated.Version)
		require.Contains(t, provisioner.applied, environment.ID)
	})

	t.Run("description alone changes nothing the cluster can see", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)
		appliedByCreate := len(provisioner.applied)

		description := "updated description"
		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{
			ID:          created.ID,
			Description: &description,
		})
		require.NoError(t, err)
		require.Equal(t, created.Version+1, updated.Version)
		require.Equal(t, appliedByCreate, len(provisioner.applied))
	})

	t.Run("not found", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		_, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: uuid.New(), Name: valuePtr("x"), CPUPool: valuePtr(mustMilliCPU(1))})
		assert.True(t, errors.Is(err, biz.ErrEnvironmentNotFound))
	})

	t.Run("empty name", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)

		_, err = uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: created.ID, Name: new("  "), CPUPool: new(mustMilliCPU(6.0))})
		assert.True(t, errors.Is(err, biz.ErrInvalidArgument))
	})

	t.Run("fractional cpu accepted for isolated environment", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		cmd := validCreateCmd("isolated")
		cmd.Mode = appdeploy.EnvironmentModeIsolated
		created, err := uc.Create(ctx, cmd)
		require.NoError(t, err)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: created.ID, Name: new("isolated"), CPUPool: new(mustMilliCPU(0.5))})
		require.NoError(t, err)
		assert.Equal(t, mustMilliCPU(0.5), updated.CPUPool)
	})

	t.Run("raising cpu beyond quota is rejected and leaves the row unchanged", func(t *testing.T) {
		uc, environments, _ := newEnvironmentCommandUsecase(t, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)

		_, err = uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: created.ID, Name: new("prod"), CPUPool: new(mustMilliCPU(30.0))})
		assert.True(t, errors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded))

		reloaded, err := environments.Get(ctx, created.ID)
		require.NoError(t, err)
		assert.Equal(t, mustMilliCPU(6), reloaded.CPUPool, "rejected update must not change persisted cpu")
	})

	t.Run("raising external cpu beyond quota is rejected", func(t *testing.T) {
		uc, environments, _ := newEnvironmentCommandUsecase(t, 8)
		created, err := uc.Create(ctx, biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "external", Mode: appdeploy.EnvironmentModeShared, Backend: appdeploy.EnvironmentBackendExternal,
			CPUPool: mustMilliCPU(4),
		})
		require.NoError(t, err)

		_, err = uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: created.ID, Name: new("external"), CPUPool: new(mustMilliCPU(9.0))})
		assert.True(t, errors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded))

		reloaded, err := environments.Get(ctx, created.ID)
		require.NoError(t, err)
		assert.Equal(t, mustMilliCPU(4), reloaded.CPUPool, "rejected update must not change persisted cpu")
	})

	t.Run("raising own cpu to the limit reclaims its current allocation", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)

		cmd := validCreateCmd("prod")
		cmd.CPUPool = mustMilliCPU(20)
		created, err := uc.Create(ctx, cmd)
		require.NoError(t, err)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: created.ID, Name: new("prod"), CPUPool: new(mustMilliCPU(24.0))})
		require.NoError(t, err, "raising to the limit must reclaim this env's own allocation")
		assert.Equal(t, mustMilliCPU(24), updated.CPUPool)
	})

	t.Run("lowering cpu is allowed even when the cluster is over a reduced limit", func(t *testing.T) {

		uc, repo, _ := newEnvironmentCommandUsecase(t, 10)
		over := &biz.Environment{
			ID: uuid.New(), Name: "over", Mode: appdeploy.EnvironmentModeShared,
			Backend: appdeploy.EnvironmentBackendKubernetes, CPUPool: mustMilliCPU(20),
			Namespace: "over-" + uuid.NewString(),
			CreatedBy: uuid.New(), Status: appdeploy.EnvironmentStatusPending,
			AssignmentRevision: 1, Version: 1,
		}
		other := &biz.Environment{
			ID: uuid.New(), Name: "other", Mode: appdeploy.EnvironmentModeShared,
			Backend: appdeploy.EnvironmentBackendKubernetes, CPUPool: mustMilliCPU(4),
			Namespace: "other-" + uuid.NewString(),
			CreatedBy: uuid.New(), Status: appdeploy.EnvironmentStatusPending,
			AssignmentRevision: 1, Version: 1,
		}
		createEnvironmentInTx(t, repo, over, seedCPUQuota)
		createEnvironmentInTx(t, repo, other, seedCPUQuota)

		updated, err := uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: over.ID, Name: new("over"), CPUPool: new(mustMilliCPU(8.0))})
		require.NoError(t, err, "a downward CPU edit must not be blocked by an over-subscribed cluster")
		assert.Equal(t, mustMilliCPU(8), updated.CPUPool)

		_, err = uc.Update(ctx, biz.UpdateEnvironmentCmd{ID: over.ID, Name: new("over"), CPUPool: new(mustMilliCPU(9.0))})
		assert.True(t, errors.Is(err, biz.ErrAppRunnerEnvCPULimitExceeded), "raising while over the limit stays rejected")
	})

}

func TestEnvironmentCommandUsecase_Delete(t *testing.T) {
	ctx := context.Background()

	t.Run("is idempotent when the environment no longer exists", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		require.NoError(t, uc.Delete(ctx, uuid.New()))
	})

	// Delete runs the teardown in the request, so a successful call means the
	// environment is gone — not merely scheduled to go.
	t.Run("removes the environment and its infrastructure", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)

		require.NoError(t, uc.Delete(ctx, created.ID))

		_, err = db.environments.Get(ctx, created.ID)
		require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
		require.Contains(t, provisioner.tornDown, created.ID)
	})

	t.Run("fails every active deployment operation at the same instant", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, _ := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "delete-operations", appdeploy.EnvironmentStatusReady)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)

		processing := newProcessingDeploymentOperation(environment.ID, time.Now().UTC())
		deploying := newProcessingDeploymentOperation(environment.ID, processing.RequestedAt.Add(time.Second))
		require.NoError(t, db.operations.CreateProcessing(t.Context(), processing))
		require.NoError(t, db.operations.CreateProcessing(t.Context(), deploying))
		require.NoError(t, db.operations.MarkDeploying(t.Context(), biz.MarkDeploymentOperationDeployingCmd{
			ID:        deploying.ID,
			StartedAt: deploying.RequestedAt.Add(time.Second),
		}))

		require.NoError(t, uc.Delete(t.Context(), environment.ID))

		processingAfterDelete, err := db.operations.Get(t.Context(), processing.ID)
		require.NoError(t, err)
		require.Equal(t, biz.DeploymentOperationStatusFailed, processingAfterDelete.Status)
		require.Equal(t, biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved, *processingAfterDelete.FailureCode)
		deployingAfterDelete, err := db.operations.Get(t.Context(), deploying.ID)
		require.NoError(t, err)
		require.Equal(t, biz.DeploymentOperationStatusFailed, deployingAfterDelete.Status)
		require.Equal(t, biz.DeploymentOperationFailureCodeTargetEnvironmentRemoved, *deployingAfterDelete.FailureCode)
		require.NotNil(t, processingAfterDelete.FinalizedAt)
		require.NotNil(t, deployingAfterDelete.FinalizedAt)
		require.True(t, processingAfterDelete.FinalizedAt.Equal(*deployingAfterDelete.FinalizedAt))

		require.NoError(t, uc.Delete(t.Context(), environment.ID))
		processingAfterRetry, err := db.operations.Get(t.Context(), processing.ID)
		require.NoError(t, err)
		require.True(t, processingAfterRetry.FinalizedAt.Equal(*processingAfterDelete.FinalizedAt))
	})

	t.Run("rolls back delete intent when operation finalization fails", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		finalizeErr := errors.New("finalize deployment operations")
		uc := newEnvironmentCommandUsecaseWithDeletion(t, db, 24,
			&fenceFailingEnvironmentDeletionRepo{err: finalizeErr})
		environment := newTestEnvironment(uuid.New(), "delete-rollback", appdeploy.EnvironmentStatusReady)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)

		err := uc.Delete(t.Context(), environment.ID)
		require.ErrorIs(t, err, finalizeErr)
		stored, err := db.environments.Get(t.Context(), environment.ID)
		require.NoError(t, err)
		require.Equal(t, appdeploy.EnvironmentStatusReady, stored.Status)
	})

	// Deleting is a one-way door: it carries no version fence, so a status or
	// version change racing with the request cannot make it fail or retry.
	t.Run("ignores a concurrent version bump", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, _ := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "concurrent-bump", appdeploy.EnvironmentStatusPending)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
		// Someone else advances the row between the caller's read and the delete.
		require.NoError(t, db.environments.CASStatus(t.Context(), environment.ID, environment.Version,
			appdeploy.EnvironmentStatusReady, "provisioned", nil))

		require.NoError(t, uc.Delete(t.Context(), environment.ID))

		_, err := db.environments.Get(t.Context(), environment.ID)
		require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
	})

	t.Run("deleting twice is not an error", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, _ := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "delete-twice", appdeploy.EnvironmentStatusReady)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)

		require.NoError(t, uc.Delete(t.Context(), environment.ID))
		require.NoError(t, uc.Delete(t.Context(), environment.ID))
	})

	t.Run("absent environment is already deleted", func(t *testing.T) {
		uc, _, _ := newEnvironmentCommandUsecase(t, 24)
		require.NoError(t, uc.Delete(ctx, uuid.New()))
	})

	// The cascade removes deployment rows outright, so the guard has to stop the
	// request before the fence rather than let the teardown discover the apps.
	t.Run("refuses while an app is still deploying", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, _ := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "occupied", appdeploy.EnvironmentStatusReady)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
		seedDeployment(t, db, environment.ID)

		err := uc.Delete(t.Context(), environment.ID)

		require.ErrorIs(t, err, biz.ErrEnvironmentHasActiveDeployments)
		stored, err := db.environments.Get(t.Context(), environment.ID)
		require.NoError(t, err)
		require.Equal(t, appdeploy.EnvironmentStatusReady, stored.Status, "a refused delete must not fence the environment")
	})

	// Deployment pointers are the persisted allocation state. A dangling pointer
	// remains occupied until an explicit state transition clears it.
	t.Run("treats a dangling revision pointer as an active deployment", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, _ := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "dangling", appdeploy.EnvironmentStatusReady)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
		deployment := seedDeployment(t, db, environment.ID)
		deleteRevisionsByDeploymentsInTx(t, db.revisions, []uuid.UUID{deployment.ID})

		err := uc.Delete(t.Context(), environment.ID)

		require.ErrorIs(t, err, biz.ErrEnvironmentHasActiveDeployments)
		stored, err := db.environments.Get(t.Context(), environment.ID)
		require.NoError(t, err)
		require.Equal(t, appdeploy.EnvironmentStatusReady, stored.Status)
	})

	// A deployment row outlives the app it once ran: it is the undeployed status,
	// not the row's absence, that frees the environment.
	t.Run("allows an environment whose deployments are undeployed", func(t *testing.T) {
		db := newEnvironmentTestDB(t)
		uc, _ := buildEnvironmentCommandUsecase(t, db, 24)
		environment := newTestEnvironment(uuid.New(), "vacated", appdeploy.EnvironmentStatusReady)
		createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)
		createDeployment(t, db.deployments, biz.DeploymentRef{
			TenantID:      uuid.New(),
			AppID:         uuid.New(),
			EnvironmentID: environment.ID,
		})

		require.NoError(t, uc.Delete(t.Context(), environment.ID))

		_, err := db.environments.Get(t.Context(), environment.ID)
		require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
	})
}

func newProcessingDeploymentOperation(environmentID uuid.UUID, requestedAt time.Time) *biz.DeploymentOperation {
	operatorID := uuid.New()
	return &biz.DeploymentOperation{
		ID:              uuid.New(),
		TenantID:        uuid.New(),
		TenantName:      "Workspace",
		OperatorType:    biz.DeploymentOperatorTypeAccount,
		OperatorID:      &operatorID,
		AppID:           uuid.New(),
		AppName:         "App",
		EnvironmentID:   environmentID,
		SourceVersionID: uuid.New(),
		Type:            biz.DeploymentOperationTypeDeploy,
		Status:          biz.DeploymentOperationStatusProcessing,
		RequestedAt:     requestedAt,
	}
}

func TestEnvironmentCommandUsecase_RetryBootstrap(t *testing.T) {
	db := newEnvironmentTestDB(t)
	uc, provisioner := buildEnvironmentCommandUsecase(t, db, 24)
	environment := newTestEnvironment(uuid.New(), "retry", appdeploy.EnvironmentStatusFailed)
	environment.LastError = &biz.EnvironmentError{Code: "auth_rejected", Message: "credentials rejected"}
	createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)

	retried, err := uc.RetryBootstrap(t.Context(), environment.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusPending, retried.Status)
	require.Nil(t, retried.LastError)
	require.Equal(t, environment.Version+1, retried.Version)
	// Retrying re-applies straight away rather than queueing the work.
	require.Contains(t, provisioner.applied, environment.ID)

	_, err = uc.RetryBootstrap(t.Context(), environment.ID)
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFailed)
}

func TestEnvironmentCommandUsecase_RetryBootstrapRequiresProvisioner(t *testing.T) {
	db := newEnvironmentTestDB(t)
	uc := newEnvironmentCommandUsecaseWithoutProvisioner(t, db, 24)
	environment := newTestEnvironment(uuid.New(), "retry-without-provisioner", appdeploy.EnvironmentStatusFailed)
	createEnvironmentInTx(t, db.environments, environment, seedCPUQuota)

	_, err := uc.RetryBootstrap(t.Context(), environment.ID)
	require.ErrorIs(t, err, biz.ErrEnvironmentBackendUnavailable)
	stored, err := db.environments.Get(t.Context(), environment.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusFailed, stored.Status)
	require.Equal(t, environment.Version, stored.Version)
}

func TestEnvironmentCommandUsecase_TestConnection(t *testing.T) {
	ctx := context.Background()

	t.Run("delegates to the provisioner and returns its result", func(t *testing.T) {
		uc, _, provisioner := newEnvironmentCommandUsecase(t, 24)
		provisioner.result = biz.ConnectionResult{OK: true, Message: "reachable, server version v1.30.0"}
		created, err := uc.Create(ctx, biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "prod",
			Mode:      appdeploy.EnvironmentModeShared,
			Backend:   appdeploy.EnvironmentBackendKubernetes,
			CPUPool:   mustMilliCPU(6),
			Namespace: "dify-" + uuid.NewString(),
		})
		require.NoError(t, err)

		res, err := uc.TestConnection(ctx, created.ID)
		require.NoError(t, err)
		assert.True(t, provisioner.called)
		assert.True(t, res.OK)
	})

	t.Run("unreachable cluster collapses to not ok", func(t *testing.T) {
		uc, _, provisioner := newEnvironmentCommandUsecase(t, 24)
		provisioner.result = biz.ConnectionResult{OK: false, Message: "cluster unreachable"}
		created, err := uc.Create(ctx, validCreateCmd("prod"))
		require.NoError(t, err)

		res, err := uc.TestConnection(ctx, created.ID)
		require.NoError(t, err)
		assert.False(t, res.OK)
		assert.Equal(t, "cluster unreachable", res.Message)
	})

	t.Run("external runtime does not invoke a provisioner", func(t *testing.T) {
		uc, _, provisioner := newEnvironmentCommandUsecase(t, 24)
		created, err := uc.Create(ctx, biz.CreateEnvironmentCmd{
			CreatedBy: uuid.New(),
			Name:      "external",
			Mode:      appdeploy.EnvironmentModeShared,
			Backend:   appdeploy.EnvironmentBackendExternal,
			CPUPool:   mustMilliCPU(2),
		})
		require.NoError(t, err)

		res, err := uc.TestConnection(ctx, created.ID)
		require.NoError(t, err)
		assert.False(t, res.OK)
		assert.Equal(t, "AppRunner has not been registered", res.Message)
		assert.False(t, provisioner.called)
	})

	t.Run("environment not found", func(t *testing.T) {
		uc, _, provisioner := newEnvironmentCommandUsecase(t, 24)
		_, err := uc.TestConnection(ctx, uuid.New())
		assert.True(t, errors.Is(err, biz.ErrEnvironmentNotFound))
		assert.False(t, provisioner.called, "provisioner must not run when the environment is absent")
	})
}
