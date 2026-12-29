package data

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	appdeploy "github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	"github.com/langgenius/dify-enterprise/pkg/pagination"
)

// seedCPUQuota is deliberately far out of reach: the license bound is consulted
// on every claim now, and a test that did not set out to exercise it should
// never trip over it. Tests that do name their own limit.
const seedCPUQuota appdeploy.MilliCPU = 1_000_000 * appdeploy.MilliCPUPerCore

func newEnvironment() *biz.Environment {
	now := time.Now().UTC()
	return &biz.Environment{
		ID:                 uuid.New(),
		Name:               "prod-" + uuid.NewString(),
		Description:        "production",
		Mode:               appdeploy.EnvironmentModeShared,
		Backend:            appdeploy.EnvironmentBackendKubernetes,
		CPUPool:            milliCPU(6),
		Namespace:          "dify-" + uuid.NewString(),
		Status:             appdeploy.EnvironmentStatusPending,
		AssignmentRevision: 1,
		Version:            1,
		CreatedBy:          uuid.New(),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
}

func newEnvRepo(t *testing.T) (biz.EnvironmentRepo, context.Context) {
	d, _ := newTestData(t)
	return NewEnvironmentRepo(d.EnterpriseClient()), context.Background()
}

func TestEnvironmentRepo_CreateAndGet(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	e := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, e, seedCPUQuota))

	got, err := repo.Get(ctx, e.ID)
	require.NoError(t, err)
	require.Equal(t, e.ID, got.ID)
	require.Equal(t, e.Name, got.Name)
	require.Equal(t, appdeploy.EnvironmentStatusPending, got.Status)
	require.Equal(t, e.Namespace, got.Namespace)
	require.Equal(t, e.CPUPool, got.CPUPool)
	require.Equal(t, appdeploy.EnvironmentModeShared, got.Mode)
	require.Equal(t, appdeploy.EnvironmentBackendKubernetes, got.Backend)
}

func TestEnvironmentRepo_PreservesLongDescriptionAndCaseSensitiveNames(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	upper := newEnvironment()
	upper.Name = "Prod"
	upper.Description = strings.Repeat("d", 512)
	lower := newEnvironment()
	lower.Name = "prod"

	require.NoError(t, createEnvironmentInTx(ctx, repo, upper, seedCPUQuota))
	require.NoError(t, createEnvironmentInTx(ctx, repo, lower, seedCPUQuota))

	got, err := repo.Get(ctx, upper.ID)
	require.NoError(t, err)
	require.Equal(t, upper.Description, got.Description)
}

func TestEnvironmentRepo_AllowsSharedAndIsolatedInSameNamespace(t *testing.T) {
	repo, ctx := newEnvRepo(t)
	first := newEnvironment()
	second := newEnvironment()
	second.Namespace = first.Namespace
	second.Mode = appdeploy.EnvironmentModeIsolated

	require.NoError(t, createEnvironmentInTx(ctx, repo, first, seedCPUQuota))
	require.NoError(t, createEnvironmentInTx(ctx, repo, second, seedCPUQuota))
}

func TestEnvironmentRepo_RejectsDuplicateName(t *testing.T) {
	repo, ctx := newEnvRepo(t)
	first := newEnvironment()
	second := newEnvironment()
	second.Name = first.Name

	require.NoError(t, createEnvironmentInTx(ctx, repo, first, seedCPUQuota))
	require.ErrorIs(t, createEnvironmentInTx(ctx, repo, second, seedCPUQuota), biz.ErrEnvironmentConflict)
}

func TestEnvironmentRepo_RejectsInvalidCapacity(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*biz.Environment)
	}{
		{name: "zero cpu", mutate: func(e *biz.Environment) { e.CPUPool = 0 }},
		{name: "below minimum cpu", mutate: func(e *biz.Environment) { e.CPUPool = appdeploy.MinMilliCPU - 1 }},
		{name: "negative cpu", mutate: func(e *biz.Environment) { e.CPUPool = -appdeploy.MinMilliCPU }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, ctx := newEnvRepo(t)
			env := newEnvironment()
			tt.mutate(env)

			require.ErrorIs(t, createEnvironmentInTx(ctx, repo, env, seedCPUQuota), biz.ErrInvalidArgument)
			_, err := repo.Get(ctx, env.ID)
			require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
		})
	}
}

func TestEnvironmentRepo_CreateEnforcesAppRunnerCPUQuota(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	first := newEnvironment()
	first.CPUPool = milliCPU(10)
	require.NoError(t, createEnvironmentInTx(ctx, repo, first, milliCPU(16)))

	second := newEnvironment()
	second.CPUPool = milliCPU(7)
	require.ErrorIs(t, createEnvironmentInTx(ctx, repo, second, milliCPU(16)), biz.ErrAppRunnerEnvCPULimitExceeded)

	second.CPUPool = milliCPU(6)
	require.NoError(t, createEnvironmentInTx(ctx, repo, second, milliCPU(16)))
}

func TestEnvironmentRepo_UpdateWithinAppRunnerCPUQuota(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	first := newEnvironment()
	first.CPUPool = milliCPU(10)
	require.NoError(t, createEnvironmentInTx(ctx, repo, first, milliCPU(16)))

	second := newEnvironment()
	second.CPUPool = milliCPU(4)
	require.NoError(t, createEnvironmentInTx(ctx, repo, second, milliCPU(16)))

	cpuPool := milliCPU(13)
	_, err := updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: first.ID, CPUPool: &cpuPool}, milliCPU(16))
	require.ErrorIs(t, err, biz.ErrAppRunnerEnvCPULimitExceeded)
	got, err := repo.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, milliCPU(10), got.CPUPool, "rejected update must not persist")

	cpuPool = milliCPU(12)
	_, err = updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: first.ID, CPUPool: &cpuPool}, milliCPU(16))
	require.NoError(t, err)
	got, err = repo.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, milliCPU(12), got.CPUPool)
}

func TestEnvironmentRepo_UpdateWithinAppRunnerCPUQuotaNotFound(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	cpuPool := milliCPU(1)
	_, err := updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: uuid.New(), CPUPool: &cpuPool}, milliCPU(16))
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
}

func TestEnvironmentRepo_CPUQuotaCountsExternalButExcludesFailed(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	external := newEnvironment()
	external.Backend = appdeploy.EnvironmentBackendExternal
	external.Namespace = ""
	external.CPUPool = milliCPU(100)
	require.NoError(t, createEnvironmentInTx(ctx, repo, external, seedCPUQuota))

	failed := newEnvironment()
	failed.CPUPool = milliCPU(100)
	failed.Status = appdeploy.EnvironmentStatusFailed
	require.NoError(t, createEnvironmentInTx(ctx, repo, failed, seedCPUQuota))

	fresh := newEnvironment()
	fresh.CPUPool = milliCPU(4)
	require.ErrorIs(t, createEnvironmentInTx(ctx, repo, fresh, milliCPU(8)), biz.ErrAppRunnerEnvCPULimitExceeded)

	require.NoError(t, createEnvironmentInTx(ctx, repo, fresh, milliCPU(104)), "limit only fits if the failed environment's cpu stays excluded")
}

func TestEnvironmentRepo_CPUQuotaExcludesDeleting(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	deleting := newEnvironment()
	deleting.CPUPool = milliCPU(100)
	deleting.Status = appdeploy.EnvironmentStatusDeleting
	require.NoError(t, createEnvironmentInTx(ctx, repo, deleting, seedCPUQuota))

	fresh := newEnvironment()
	fresh.CPUPool = milliCPU(4)
	require.NoError(t, createEnvironmentInTx(ctx, repo, fresh, milliCPU(8)))
}

func TestEnvironmentRepo_CPUQuotaAllowsFractional(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	first := newEnvironment()
	first.Mode = appdeploy.EnvironmentModeIsolated
	first.CPUPool = milliCPU(1.5)
	require.NoError(t, createEnvironmentInTx(ctx, repo, first, milliCPU(4)))

	second := newEnvironment()
	second.CPUPool = milliCPU(2.3)
	require.NoError(t, createEnvironmentInTx(ctx, repo, second, milliCPU(4)))

	third := newEnvironment()
	third.CPUPool = milliCPU(0.3)
	require.ErrorIs(t, createEnvironmentInTx(ctx, repo, third, milliCPU(4)), biz.ErrAppRunnerEnvCPULimitExceeded)

	got, err := repo.Get(ctx, first.ID)
	require.NoError(t, err)
	require.Equal(t, milliCPU(1.5), got.CPUPool)
}

// Exact millicore addition must readmit a pool that fills the licence exactly.
func TestEnvironmentRepo_RetryFailedFillsQuotaExactly(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	first := newEnvironment()
	first.CPUPool = milliCPU(0.1)
	require.NoError(t, createEnvironmentInTx(ctx, repo, first, milliCPU(3)))

	second := newEnvironment()
	second.CPUPool = milliCPU(2.7)
	require.NoError(t, createEnvironmentInTx(ctx, repo, second, milliCPU(3)))

	failed := newEnvironment()
	failed.CPUPool = milliCPU(0.2)
	failed.Status = appdeploy.EnvironmentStatusFailed
	require.NoError(t, createEnvironmentInTx(ctx, repo, failed, milliCPU(3)))

	retried, err := retryFailedEnvironmentInTx(ctx, repo, failed.ID, milliCPU(3))
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusPending, retried.Status)
}

func TestEnvironmentRepo_AppRunnerEnvCPUAllocatedMatchesQuotaAccounting(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	active := newEnvironment()
	active.CPUPool = milliCPU(1.5)
	require.NoError(t, createEnvironmentInTx(ctx, repo, active, seedCPUQuota))

	pending := newEnvironment()
	pending.CPUPool = milliCPU(2.25)
	require.NoError(t, createEnvironmentInTx(ctx, repo, pending, seedCPUQuota))

	external := newEnvironment()
	external.Backend = appdeploy.EnvironmentBackendExternal
	external.Namespace = ""
	external.CPUPool = milliCPU(100)
	require.NoError(t, createEnvironmentInTx(ctx, repo, external, seedCPUQuota))

	failed := newEnvironment()
	failed.Status = appdeploy.EnvironmentStatusFailed
	failed.CPUPool = milliCPU(100)
	require.NoError(t, createEnvironmentInTx(ctx, repo, failed, seedCPUQuota))

	deleting := newEnvironment()
	deleting.Status = appdeploy.EnvironmentStatusDeleting
	deleting.CPUPool = milliCPU(100)
	require.NoError(t, createEnvironmentInTx(ctx, repo, deleting, seedCPUQuota))

	allocated, err := repo.AppRunnerEnvCPUAllocated(ctx)
	require.NoError(t, err)
	require.Equal(t, milliCPU(103.75), allocated)
}

func TestEnvironmentRepo_CASStatus(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	e := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, e, seedCPUQuota))

	require.NoError(t, repo.CASStatus(ctx, e.ID, 1, appdeploy.EnvironmentStatusReady, "ready", nil))
	got, err := repo.Get(ctx, e.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusReady, got.Status)
	require.Equal(t, 2, got.Version)

	require.ErrorIs(t, repo.CASStatus(ctx, e.ID, 1, appdeploy.EnvironmentStatusReady, "", nil), biz.ErrEnvironmentConflict)

	require.NoError(t, repo.CASStatus(ctx, e.ID, 2, appdeploy.EnvironmentStatusFailed, "boom",
		&biz.EnvironmentError{Code: "k8s_unreachable", Message: "dial timeout"}))
	got, err = repo.Get(ctx, e.ID)
	require.NoError(t, err)
	require.Equal(t, appdeploy.EnvironmentStatusFailed, got.Status)
	require.NotNil(t, got.LastError)
	require.Equal(t, "k8s_unreachable", got.LastError.Code)

	require.ErrorIs(t, repo.CASStatus(ctx, uuid.New(), 1, appdeploy.EnvironmentStatusReady, "", nil), biz.ErrEnvironmentNotFound)
}

// The unfinished recovery queue is exactly the environments that still owe work: a
// Kubernetes environment whose spec has not been applied, or any environment
// whose teardown is unfinished. An external environment waits on its own runner,
// so there is nothing here to apply for it.
func TestEnvironmentRepo_ListUnfinished(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	pending := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, pending, seedCPUQuota))

	deleting := newEnvironment()
	deleting.Status = appdeploy.EnvironmentStatusDeleting
	require.NoError(t, createEnvironmentInTx(ctx, repo, deleting, seedCPUQuota))

	ready := newEnvironment()
	ready.Status = appdeploy.EnvironmentStatusReady
	require.NoError(t, createEnvironmentInTx(ctx, repo, ready, seedCPUQuota))

	failed := newEnvironment()
	failed.Status = appdeploy.EnvironmentStatusFailed
	require.NoError(t, createEnvironmentInTx(ctx, repo, failed, seedCPUQuota))

	externalPending := newEnvironment()
	externalPending.Backend = appdeploy.EnvironmentBackendExternal
	externalPending.Namespace = ""
	require.NoError(t, createEnvironmentInTx(ctx, repo, externalPending, seedCPUQuota))

	unfinished, err := repo.ListUnfinished(ctx)
	require.NoError(t, err)

	ids := make([]uuid.UUID, 0, len(unfinished))
	for _, environment := range unfinished {
		ids = append(ids, environment.ID)
	}
	require.ElementsMatch(t, []uuid.UUID{pending.ID, deleting.ID}, ids)
}

// The converge sweep re-derives runner sets, so it wants every serving
// environment regardless of shape — a shared one still has an environment-level
// runner to re-apply. Only a non-ready environment has no desired set at all.
func TestEnvironmentRepo_ListReadyEnvironmentIDs(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	isolated := newEnvironment()
	isolated.Status = appdeploy.EnvironmentStatusReady
	isolated.Mode = appdeploy.EnvironmentModeIsolated
	require.NoError(t, createEnvironmentInTx(ctx, repo, isolated, seedCPUQuota))

	quietIsolated := newEnvironment()
	quietIsolated.Status = appdeploy.EnvironmentStatusReady
	quietIsolated.Mode = appdeploy.EnvironmentModeIsolated
	require.NoError(t, createEnvironmentInTx(ctx, repo, quietIsolated, seedCPUQuota))

	shared := newEnvironment()
	shared.Status = appdeploy.EnvironmentStatusReady
	shared.Mode = appdeploy.EnvironmentModeShared
	require.NoError(t, createEnvironmentInTx(ctx, repo, shared, seedCPUQuota))

	notReady := newEnvironment()
	notReady.Mode = appdeploy.EnvironmentModeIsolated
	require.NoError(t, createEnvironmentInTx(ctx, repo, notReady, seedCPUQuota))

	ids, err := repo.ListReadyEnvironmentIDs(ctx)
	require.NoError(t, err)

	// The shared one is included: its environment-level runner needs re-applying
	// too, and leaving it out is how a runner image bump failed to reach it.
	require.ElementsMatch(t, []uuid.UUID{isolated.ID, quietIsolated.ID, shared.ID}, ids)
}

func TestEnvironmentRepo_ListIsGlobal(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	require.NoError(t, createEnvironmentInTx(ctx, repo, newEnvironment(), seedCPUQuota))
	require.NoError(t, createEnvironmentInTx(ctx, repo, newEnvironment(), seedCPUQuota))
	require.NoError(t, createEnvironmentInTx(ctx, repo, newEnvironment(), seedCPUQuota))

	list, err := repo.List(ctx, biz.ListEnvironmentsFilter{})
	require.NoError(t, err)
	require.Len(t, list, 3)
}

func TestEnvironmentRepo_ListFilters(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	ready := newEnvironment()
	ready.Name = "Prod Ready"
	ready.Status = appdeploy.EnvironmentStatusReady
	admission := newEnvironment()
	admission.Name = "Prod Admission"
	admission.Status = appdeploy.EnvironmentStatusPending
	require.NoError(t, createEnvironmentInTx(ctx, repo, ready, seedCPUQuota))
	require.NoError(t, createEnvironmentInTx(ctx, repo, admission, seedCPUQuota))

	list, err := repo.List(ctx, biz.ListEnvironmentsFilter{
		EnvironmentID: ready.ID,
	})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, ready.ID, list[0].ID)

	list, err = repo.List(ctx, biz.ListEnvironmentsFilter{
		Name:   "prod",
		Status: appdeploy.EnvironmentStatusReady,
	})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, ready.ID, list[0].ID)

	list, err = repo.List(ctx, biz.ListEnvironmentsFilter{EnvironmentID: uuid.New()})
	require.NoError(t, err)
	require.Empty(t, list)
}

func TestEnvironmentRepo_ListPagedAppliesModeStatusAndNamespaceBeforePagination(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	namespace := "dify-filtered"
	for range 2 {
		environment := newEnvironment()
		environment.Name = "isolated-ready-" + uuid.NewString()
		environment.Mode = appdeploy.EnvironmentModeIsolated
		environment.Status = appdeploy.EnvironmentStatusReady
		environment.Namespace = namespace + "-" + uuid.NewString()
		require.NoError(t, createEnvironmentInTx(ctx, repo, environment, seedCPUQuota))
	}

	shared := newEnvironment()
	shared.Mode = appdeploy.EnvironmentModeShared
	shared.Status = appdeploy.EnvironmentStatusReady
	shared.Namespace = namespace
	require.NoError(t, createEnvironmentInTx(ctx, repo, shared, seedCPUQuota))

	items, total, err := repo.ListPaged(ctx, biz.ListEnvironmentsFilter{
		Mode:      appdeploy.EnvironmentModeShared,
		Status:    appdeploy.EnvironmentStatusReady,
		Namespace: "FILTERED",
	}, pagination.PageOption{PageNumber: 1, ResultPerPage: 1})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	require.Len(t, items, 1)
	require.Equal(t, shared.ID, items[0].ID)
}

func TestEnvironmentRepo_GetUnknownReturnsNotFound(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	_, err := repo.Get(ctx, uuid.New())
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
}

func TestEnvironmentRepo_UpdateReflectedInGet(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	e := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, e, seedCPUQuota))

	name := "renamed-" + uuid.NewString()
	description := "new description"
	_, err := updateEnvironmentInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: e.ID, Name: &name, Description: &description})
	require.NoError(t, err)

	got, err := repo.Get(ctx, e.ID)
	require.NoError(t, err)
	require.Equal(t, name, got.Name)
	require.Equal(t, "new description", got.Description)

	_, err = updateEnvironmentInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: uuid.New(), Name: &name})
	require.ErrorIs(t, err, biz.ErrEnvironmentNotFound)
}

func TestEnvironmentRepo_UpdateIncrementsVersion(t *testing.T) {
	tests := []struct {
		name   string
		update func(biz.EnvironmentRepo, context.Context, *biz.Environment) (*biz.Environment, error)
	}{
		{
			name: "name only",
			update: func(repo biz.EnvironmentRepo, ctx context.Context, environment *biz.Environment) (*biz.Environment, error) {
				name := environment.Name + "-renamed"
				return updateEnvironmentInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: environment.ID, Name: &name})
			},
		},
		{
			name: "description only",
			update: func(repo biz.EnvironmentRepo, ctx context.Context, environment *biz.Environment) (*biz.Environment, error) {
				description := "updated description"
				return updateEnvironmentInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: environment.ID, Description: &description})
			},
		},
		{
			name: "cpu only",
			update: func(repo biz.EnvironmentRepo, ctx context.Context, environment *biz.Environment) (*biz.Environment, error) {
				cpuPool := environment.CPUPool + appdeploy.MilliCPUPerCore
				return updateEnvironmentWithinQuotaInTx(
					ctx,
					repo,
					biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &cpuPool},
					seedCPUQuota,
				)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, ctx := newEnvRepo(t)
			environment := newEnvironment()
			require.NoError(t, createEnvironmentInTx(ctx, repo, environment, seedCPUQuota))

			updated, err := tt.update(repo, ctx, environment)
			require.NoError(t, err)
			require.Equal(t, environment.Version+1, updated.Version)

			stored, err := repo.Get(ctx, environment.ID)
			require.NoError(t, err)
			require.Equal(t, environment.Version+1, stored.Version)
		})
	}
}

func TestEnvironmentRepo_UpdateRejectsDeletingWithoutChangingRow(t *testing.T) {
	repo, ctx := newEnvRepo(t)
	environment := newEnvironment()
	environment.Status = appdeploy.EnvironmentStatusDeleting
	require.NoError(t, createEnvironmentInTx(ctx, repo, environment, seedCPUQuota))
	before, err := repo.Get(ctx, environment.ID)
	require.NoError(t, err)

	name := before.Name + "-renamed"
	description := "updated description"
	cpuPool := before.CPUPool + appdeploy.MilliCPUPerCore
	_, err = updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{
		ID:          before.ID,
		Name:        &name,
		Description: &description,
		CPUPool:     &cpuPool,
	}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrEnvironmentConflict)

	stored, err := repo.Get(ctx, environment.ID)
	require.NoError(t, err)
	require.Equal(t, before, stored)
}

func TestEnvironmentRepo_RejectsRenameOntoExistingName(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	first := newEnvironment()
	second := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, first, seedCPUQuota))
	require.NoError(t, createEnvironmentInTx(ctx, repo, second, seedCPUQuota))

	_, err := updateEnvironmentInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: second.ID, Name: &first.Name})
	require.ErrorIs(t, err, biz.ErrEnvironmentConflict)
}

func TestEnvironmentRepo_PartialUpdatesMergeWithLatestRow(t *testing.T) {
	repo, ctx := newEnvRepo(t)

	env := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, env, seedCPUQuota))

	name := "renamed-" + uuid.NewString()
	description := "updated description"
	nameUpdate := biz.UpdateEnvironmentCmd{ID: env.ID, Name: &name}
	descriptionUpdate := biz.UpdateEnvironmentCmd{ID: env.ID, Description: &description}

	_, err := updateEnvironmentInTx(ctx, repo, nameUpdate)
	require.NoError(t, err)
	updated, err := updateEnvironmentInTx(ctx, repo, descriptionUpdate)
	require.NoError(t, err)

	require.Equal(t, name, updated.Name)
	require.Equal(t, description, updated.Description)
	require.Equal(t, env.CPUPool, updated.CPUPool)
}

// UpdateEnvironment is a patch, so an absent ceiling means "unchanged" and
// clearing has to be said.
func TestEnvironmentRepo_ClearingTheCeilingIsSaidOutLoud(t *testing.T) {
	repo, ctx := newEnvRepo(t)
	e := newEnvironment()
	require.NoError(t, createEnvironmentInTx(ctx, repo, e, seedCPUQuota))

	stored := biz.MinMemoryMiB(e.CPUPool)
	_, err := updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: e.ID, MaxMemoryMiB: &stored}, seedCPUQuota)
	require.NoError(t, err)

	raised := milliCPU(2)
	updated, err := updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: e.ID, CPUPool: &raised}, seedCPUQuota)
	require.NoError(t, err)
	require.Equal(t, &stored, updated.MaxMemoryMiB, "an edit that says nothing about memory leaves it alone")

	updated, err = updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: e.ID, ClearMaxMemoryMiB: true}, seedCPUQuota)
	require.NoError(t, err)
	require.Nil(t, updated.MaxMemoryMiB)
	// The write names every column, so a command that carries only the clear
	// must still leave the rest of the row as it stands.
	require.Equal(t, e.Name, updated.Name)
	require.Equal(t, raised, updated.CPUPool)

	beforeNoOp := updated
	updated, err = updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{ID: e.ID, ClearMaxMemoryMiB: true}, seedCPUQuota)
	require.NoError(t, err, "clearing what is already absent is a no-op, not an error")
	require.Nil(t, updated.MaxMemoryMiB)
	require.Equal(t, beforeNoOp.Version, updated.Version)
	require.Equal(t, beforeNoOp.UpdatedAt, updated.UpdatedAt)
}

func TestEnvironmentRepo_RejectsCPUAgainstLockedMemoryCeiling(t *testing.T) {
	repo, ctx := newEnvRepo(t)
	environment := newEnvironment()
	environment.CPUPool = milliCPU(1)
	require.NoError(t, createEnvironmentInTx(ctx, repo, environment, seedCPUQuota))

	ceiling := int64(600)
	_, err := updateEnvironmentInTx(ctx, repo, biz.UpdateEnvironmentCmd{
		ID:           environment.ID,
		MaxMemoryMiB: &ceiling,
	})
	require.NoError(t, err)
	storedBeforeRaise, err := repo.Get(ctx, environment.ID)
	require.NoError(t, err)

	raisedCPU := milliCPU(4)
	_, err = updateEnvironmentWithinQuotaInTx(ctx, repo, biz.UpdateEnvironmentCmd{
		ID:      environment.ID,
		CPUPool: &raisedCPU,
	}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrInvalidArgument)

	stored, err := repo.Get(ctx, environment.ID)
	require.NoError(t, err)
	require.Equal(t, environment.CPUPool, stored.CPUPool)
	require.Equal(t, &ceiling, stored.MaxMemoryMiB)
	require.Equal(t, storedBeforeRaise.Version, stored.Version)
}
