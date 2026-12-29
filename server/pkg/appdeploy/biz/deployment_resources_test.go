package biz_test

import (
	"testing"

	"github.com/google/uuid"

	appdeploy "github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type recordingConvergeRequester struct {
	pokes []uuid.UUID
}

func (r *recordingConvergeRequester) RequestEnvironmentConverge(environmentID uuid.UUID) {
	r.pokes = append(r.pokes, environmentID)
}

func newDeploymentResourcesUsecase(
	t *testing.T,
	db *environmentTestDB,
) (*biz.DeploymentResourcesUsecase, *recordingConvergeRequester) {
	t.Helper()
	trigger := &recordingConvergeRequester{}
	return biz.NewDeploymentResourcesUsecase(db.deployments, fakeAppRunnerCPULimiter{limit: 1_000_000}, trigger), trigger
}

func seedIsolatedEnvironmentWithPool(t *testing.T, db *environmentTestDB, pool float64) uuid.UUID {
	t.Helper()
	return seedEnvironmentPool(t, db.environments,
		appdeploy.EnvironmentStatusReady, appdeploy.EnvironmentModeIsolated, pool)
}

func seedDeployment(t *testing.T, db *environmentTestDB, environmentID uuid.UUID) *biz.Deployment {
	t.Helper()
	deployment := createDeployment(t, db.deployments, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environmentID,
	})
	// A row that runs nothing holds nothing, so a seeded deployment only counts
	// against the pool once it points at a revision.
	revision := newTestRevision(deployment.ID, createTestArtifact(t, db.artifacts, deployment))
	createRevisionAndAdmitInTx(t, db.revisions, db.deployments, revision, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, revision.ID),
	}, seedCPUQuota)
	return deployment
}

// Allocating writes the share and asks for the runners to be re-derived, so the
// new limit reaches the cluster without waiting for the converge sweep. The
// totals come back from the transaction that validated them, so what a caller
// displays is the state the check actually saw.
func TestAllocate_WritesShareAndPokesReconcile(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environmentID := seedIsolatedEnvironmentWithPool(t, db, 10)
	deployment := seedDeployment(t, db, environmentID)
	uc, trigger := newDeploymentResourcesUsecase(t, db)

	allocation, err := uc.Allocate(t.Context(), biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: environmentID,
		DeploymentID:  deployment.ID,
		IsolatedCPU:   mustMilliCPU(6),
	})
	requireNoError(t, err)

	if allocation.Deployment.IsolatedCPU != mustMilliCPU(6) {
		t.Fatalf("share = %v, want 6", allocation.Deployment.IsolatedCPU)
	}
	if allocation.Allocated != mustMilliCPU(6) || allocation.Pool != mustMilliCPU(10) {
		t.Fatalf("allocated/pool = %v/%v, want 6/10", allocation.Allocated, allocation.Pool)
	}
	if len(trigger.pokes) != 1 || trigger.pokes[0] != environmentID {
		t.Fatalf("pokes = %v, want one for %s", trigger.pokes, environmentID)
	}
}

// The reported total counts every deployment in the environment, not just the
// one that changed, so the caller can show what is left.
func TestAllocate_ReportsWholeEnvironmentAllocation(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environmentID := seedIsolatedEnvironmentWithPool(t, db, 10)
	first := seedDeployment(t, db, environmentID)
	seedDeployment(t, db, environmentID)
	uc, _ := newDeploymentResourcesUsecase(t, db)

	allocation, err := uc.Allocate(t.Context(), biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: environmentID,
		DeploymentID:  first.ID,
		IsolatedCPU:   mustMilliCPU(4),
	})
	requireNoError(t, err)

	// 4 for the one just set, plus the sibling still on its default share.
	if allocation.Allocated != mustMilliCPU(4.5) {
		t.Fatalf("allocated = %v, want 4.5", allocation.Allocated)
	}
}

// The environment in the path has to own the deployment. Trusting the deployment
// id alone would let one environment's pool be spent through another's URL.
func TestAllocate_RejectsDeploymentFromAnotherEnvironment(t *testing.T) {
	db := newEnvironmentTestDB(t)
	owning := seedIsolatedEnvironmentWithPool(t, db, 10)
	other := seedIsolatedEnvironmentWithPool(t, db, 10)
	deployment := seedDeployment(t, db, owning)
	uc, trigger := newDeploymentResourcesUsecase(t, db)

	_, err := uc.Allocate(t.Context(), biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: other,
		DeploymentID:  deployment.ID,
		IsolatedCPU:   mustMilliCPU(2),
	})
	if err == nil {
		t.Fatal("allocating through the wrong environment succeeded")
	}
	stored, getErr := db.deployments.Get(t.Context(), deployment.ID)
	requireNoError(t, getErr)
	if stored.IsolatedCPU != mustMilliCPU(0.5) {
		t.Fatalf("share = %v, want the untouched default", stored.IsolatedCPU)
	}
	if len(trigger.pokes) != 0 {
		t.Fatalf("pokes = %v, want none for a rejected allocation", trigger.pokes)
	}
}

// A rejected allocation must not poke either: nothing changed, so re-deriving
// runners would be pure noise.
func TestAllocate_DoesNotPokeWhenPoolIsExhausted(t *testing.T) {
	db := newEnvironmentTestDB(t)
	environmentID := seedIsolatedEnvironmentWithPool(t, db, 2)
	deployment := seedDeployment(t, db, environmentID)
	uc, trigger := newDeploymentResourcesUsecase(t, db)

	_, err := uc.Allocate(t.Context(), biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: environmentID,
		DeploymentID:  deployment.ID,
		IsolatedCPU:   mustMilliCPU(99),
	})
	if err == nil {
		t.Fatal("allocating beyond the pool succeeded")
	}
	if len(trigger.pokes) != 0 {
		t.Fatalf("pokes = %v, want none", trigger.pokes)
	}
}
