package data

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
)

// newCPUPoolEnvironment creates an environment with a known pool and returns the
// repositories that share its database.
func newCPUPoolEnvironment(
	t *testing.T,
	mode appdeploy.EnvironmentMode,
	pool appdeploy.MilliCPU,
) (biz.DeploymentRepo, biz.EnvironmentRepo, *biz.Environment, *enterprise_ent.Client) {
	t.Helper()
	data, _ := newTestData(t)
	deployments := NewDeploymentRepo(data.EnterpriseClient(), data.DifyClient())
	environments := NewEnvironmentRepo(data.EnterpriseClient())
	environment := newEnvironment()
	environment.Mode = mode
	environment.Status = appdeploy.EnvironmentStatusReady
	environment.CPUPool = pool
	if mode == appdeploy.EnvironmentModeShared {
		environment.Backend = appdeploy.EnvironmentBackendKubernetes
	}
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, environment, seedCPUQuota))
	return deployments, environments, environment, data.EnterpriseClient()
}

// seedClaimableRevision creates the preparing revision a claim needs to point
// at, and returns its id.
func seedClaimableRevision(t *testing.T, client *enterprise_ent.Client, deployment *biz.Deployment) uuid.UUID {
	t.Helper()
	revision := newPromoteRevision(t, NewArtifactRepo(client), deployment, time.Now().UTC())
	require.NoError(t, createRevisionInTx(t.Context(), NewDeploymentRevisionRepo(client), revision, nil, nil))
	return revision.ID
}

// occupyPool points a deployment at a serving revision, which is what makes it
// hold its share: a row with no revision at all runs nothing and holds nothing.
// The pointer is written directly because these tests are about the sum, not
// about the claim protocol that normally sets it.
func occupyPool(t *testing.T, client *enterprise_ent.Client, deploymentID uuid.UUID) {
	t.Helper()
	require.NoError(t, client.Deployment.UpdateOneID(deploymentID).
		SetServingRevisionID(uuid.New()).Exec(t.Context()))
}

// releaseDeployment clears both pointers the way undeploying does, leaving a row
// that keeps its stored share but runs nothing.
func releaseDeployment(t *testing.T, client *enterprise_ent.Client, deploymentID uuid.UUID) {
	t.Helper()
	require.NoError(t, client.Deployment.UpdateOneID(deploymentID).
		ClearServingRevisionID().ClearCandidateRevisionID().Exec(t.Context()))
}

func addDeployment(t *testing.T, repo biz.DeploymentRepo, environmentID uuid.UUID) *biz.Deployment {
	t.Helper()
	return createDeploymentForRef(t, repo, biz.DeploymentRef{
		TenantID:      uuid.New(),
		AppID:         uuid.New(),
		EnvironmentID: environmentID,
	})
}

// A deployment starts on the default share rather than the whole pool, so an
// environment can hold several of them without being over-allocated the moment
// the second one appears.
func TestDeploymentRepo_NewDeploymentTakesDefaultShare(t *testing.T) {
	deployments, _, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))

	deployment := addDeployment(t, deployments, environment.ID)

	require.Equal(t, milliCPU(0.5), deployment.IsolatedCPU)
}

func TestDeploymentRepo_SetResourcesWithinEnvironmentPool(t *testing.T) {
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	first := addDeployment(t, deployments, environment.ID)
	second := addDeployment(t, deployments, environment.ID)
	occupyPool(t, client, first.ID)
	occupyPool(t, client, second.ID)

	updated, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: first.ID, IsolatedCPU: milliCPU(8)}, seedCPUQuota)
	require.NoError(t, err)
	require.Equal(t, milliCPU(8), updated.Deployment.IsolatedCPU)
	require.Equal(t, milliCPU(8.5), updated.Allocated, "8 plus the sibling's default share")
	require.Equal(t, milliCPU(10), updated.Pool)

	// 8 is taken and the sibling still holds its default share, so 1.5 is left.
	_, err = setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: second.ID, IsolatedCPU: milliCPU(3)}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrEnvironmentCPUPoolExhausted)

	stored, err := deployments.Get(t.Context(), second.ID)
	require.NoError(t, err)
	require.Equal(t, milliCPU(0.5), stored.IsolatedCPU, "a rejected allocation must not be written")
}

// The deployment's own current share is not counted against it, or raising it
// would be impossible once the pool were nearly full.
func TestDeploymentRepo_SetCPUExcludesItsOwnCurrentShare(t *testing.T) {
	deployments, _, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(4))
	deployment := addDeployment(t, deployments, environment.ID)

	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: milliCPU(4)}, seedCPUQuota)
	require.NoError(t, err)

	updated, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: milliCPU(4)}, seedCPUQuota)
	require.NoError(t, err)
	require.Equal(t, milliCPU(4), updated.Deployment.IsolatedCPU)
}

// Shared environments run one environment-level runner for every deployment, so
// there is nothing to divide and the request is a mistake worth naming.
func TestDeploymentRepo_SetCPURejectedForSharedEnvironment(t *testing.T) {
	deployments, _, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeShared, milliCPU(10))
	deployment := addDeployment(t, deployments, environment.ID)

	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: milliCPU(2)}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrDeploymentCPUNotApplicable)
}

func TestDeploymentRepo_SetCPURejectsInvalidValues(t *testing.T) {
	deployments, _, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	deployment := addDeployment(t, deployments, environment.ID)

	for _, cpu := range []appdeploy.MilliCPU{0, -1} {
		_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: cpu}, seedCPUQuota)
		require.ErrorIs(t, err, biz.ErrInvalidArgument, "cpu=%v", cpu)
	}
	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: uuid.New(), IsolatedCPU: milliCPU(2)}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrDeploymentNotFound)
}

// An envelope may not be shrunk below what it has already handed out, or the
// two levels of the quota would disagree with each other.
func TestEnvironmentRepo_ShrinkRejectedBelowAllocatedDeployments(t *testing.T) {
	deployments, environments, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	deployment := addDeployment(t, deployments, environment.ID)
	occupyPool(t, client, deployment.ID)
	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: milliCPU(6)}, seedCPUQuota)
	require.NoError(t, err)

	shrink := milliCPU(4)
	_, err = updateEnvironmentWithinQuotaInTx(t.Context(), environments,
		biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &shrink}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrEnvironmentCPUPoolBelowAllocated)

	// Shrinking to exactly what is allocated is still legal.
	exact := milliCPU(6)
	updated, err := updateEnvironmentWithinQuotaInTx(t.Context(), environments,
		biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &exact}, seedCPUQuota)
	require.NoError(t, err)
	require.Equal(t, milliCPU(6), updated.CPUPool)
}

// A shared environment's deployments carry an unread default share, so summing
// them would reject shrinks that are perfectly valid.
func TestEnvironmentRepo_ShrinkIgnoresDeploymentsInSharedEnvironment(t *testing.T) {
	deployments, environments, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeShared, milliCPU(10))
	for range 5 {
		occupyPool(t, client, addDeployment(t, deployments, environment.ID).ID)
	}

	shrink := milliCPU(2)
	updated, err := updateEnvironmentWithinQuotaInTx(t.Context(), environments,
		biz.UpdateEnvironmentCmd{ID: environment.ID, CPUPool: &shrink}, seedCPUQuota)
	require.NoError(t, err)
	require.Equal(t, milliCPU(2), updated.CPUPool)
}

// Creating a deployment row takes no lock and carries the default share, but a
// row that has not claimed a revision runs nothing and so spends nothing. The
// pool is spent at the claim, which is where it is also defended.
func TestDeploymentRepo_CreatingDeploymentsDoesNotSpendThePool(t *testing.T) {
	deployments, _, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(2))

	var created []*biz.Deployment
	for range 5 {
		created = append(created, addDeployment(t, deployments, environment.ID))
	}

	// The whole pool is still available to the first one that actually claims it.
	updated, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: created[0].ID, IsolatedCPU: milliCPU(2)}, seedCPUQuota)
	require.NoError(t, err, "five parked rows must not have spent the pool")
	require.Equal(t, milliCPU(2), updated.Allocated)
}

// Undeploying clears both revision pointers, and with them the deployment's
// claim on the pool: the app is no longer running, so its share returns.
func TestDeploymentRepo_UndeployedAppReleasesItsShare(t *testing.T) {
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(4))
	parked := addDeployment(t, deployments, environment.ID)
	occupyPool(t, client, parked.ID)
	other := addDeployment(t, deployments, environment.ID)
	occupyPool(t, client, other.ID)

	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: parked.ID, IsolatedCPU: milliCPU(3)}, seedCPUQuota)
	require.NoError(t, err)
	_, err = setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: other.ID, IsolatedCPU: milliCPU(3)}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrEnvironmentCPUPoolExhausted, "3 plus a held 3 overshoots a pool of 4")

	releaseDeployment(t, client, parked.ID)

	updated, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: other.ID, IsolatedCPU: milliCPU(3)}, seedCPUQuota)
	require.NoError(t, err, "the parked app holds nothing, so its 3 is available again")
	require.Equal(t, milliCPU(3), updated.Allocated, "only the running app counts")

	stored, err := deployments.Get(t.Context(), parked.ID)
	require.NoError(t, err)
	require.Equal(t, milliCPU(3), stored.IsolatedCPU, "the parked share is kept for the next deploy")
}

// A claim is admitted only if the share it starts holding fits. An app already
// serving has been counted since it started serving, so its share does not
// change and a full pool must not stop it shipping a fix; a shared environment
// divides nothing, so only the license applies there.
func TestDeploymentRepo_ClaimAdmission(t *testing.T) {
	cases := []struct {
		name           string
		mode           appdeploy.EnvironmentMode
		alreadyServing bool
		wantErr        error
	}{
		{name: "first deploy into a full pool", mode: appdeploy.EnvironmentModeIsolated, wantErr: biz.ErrEnvironmentCPUPoolExhausted},
		{name: "redeploy of an app already serving", mode: appdeploy.EnvironmentModeIsolated, alreadyServing: true},
		{name: "shared environment divides nothing", mode: appdeploy.EnvironmentModeShared},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deployments, _, environment, client := newCPUPoolEnvironment(t, tc.mode, milliCPU(2))
			running := addDeployment(t, deployments, environment.ID)
			occupyPool(t, client, running.ID)
			if tc.mode == appdeploy.EnvironmentModeIsolated {
				_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: running.ID, IsolatedCPU: milliCPU(2)}, seedCPUQuota)
				require.NoError(t, err)
			}

			claimant := running
			if tc.alreadyServing {
				current, err := deployments.Get(t.Context(), running.ID)
				require.NoError(t, err)
				claimant = current
			} else {
				claimant = addDeployment(t, deployments, environment.ID)
			}

			err := admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
				DeploymentID:               claimant.ID,
				ExpectedEnvironmentVersion: 1,
				Transition:                 admitCandidateTransition(t, claimant, seedClaimableRevision(t, client, claimant)),
			}, seedCPUQuota)
			require.ErrorIs(t, err, tc.wantErr)
		})
	}
}

// A page of environments costs one query, and it counts the same rows the pool
// bound counts -- parked apps hold nothing and are absent from both.
func TestDeploymentRepo_PoolUsageByEnvironment(t *testing.T) {
	deployments, environments, first, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	second := newEnvironment()
	second.Mode = appdeploy.EnvironmentModeIsolated
	second.Status = appdeploy.EnvironmentStatusReady
	second.CPUPool = milliCPU(4)
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, second, seedCPUQuota))

	running := addDeployment(t, deployments, first.ID)
	occupyPool(t, client, running.ID)
	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: first.ID, DeploymentID: running.ID, IsolatedCPU: milliCPU(3)}, seedCPUQuota)
	require.NoError(t, err)
	addDeployment(t, deployments, first.ID) // parked: created but never claimed
	other := addDeployment(t, deployments, second.ID)
	occupyPool(t, client, other.ID)

	usage, err := deployments.PoolUsageByEnvironment(t.Context(), []uuid.UUID{first.ID, second.ID})
	require.NoError(t, err)
	require.Equal(t, milliCPU(3), usage[first.ID].OccupiedCPU)
	require.Equal(t, 1, usage[first.ID].AppCount, "the parked row holds nothing")
	require.Equal(t, milliCPU(0.5), usage[second.ID].OccupiedCPU)
}

// The bar names the largest few and reads only those, so an environment with
// hundreds of apps costs the same as one with five.
func TestDeploymentRepo_ListLargestPoolShares(t *testing.T) {
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	for _, cpu := range []appdeploy.MilliCPU{milliCPU(1), milliCPU(4), milliCPU(2)} {
		deployment := addDeployment(t, deployments, environment.ID)
		occupyPool(t, client, deployment.ID)
		_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: cpu}, seedCPUQuota)
		require.NoError(t, err)
	}

	shares, err := deployments.ListLargestPoolShares(t.Context(), environment.ID, 2)
	require.NoError(t, err)
	require.Len(t, shares, 2, "only what the bar names is read")
	require.Equal(t, []appdeploy.MilliCPU{milliCPU(4), milliCPU(2)}, []appdeploy.MilliCPU{shares[0].IsolatedCPU, shares[1].IsolatedCPU})
}

// Occupancy has two irreducible spellings -- one in SQL for the sum, one in Go
// for a row already loaded -- and they have to agree over every combination of
// the two pointers that define it.
func TestOccupancyAgreesBetweenSQLAndGo(t *testing.T) {
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(10))
	cases := []struct {
		name      string
		serving   bool
		candidate bool
		want      bool
	}{
		{name: "parked", want: false},
		{name: "serving", serving: true, want: true},
		{name: "deploying", candidate: true, want: true},
		{name: "cutting over", serving: true, candidate: true, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deployment := addDeployment(t, deployments, environment.ID)
			update := client.Deployment.UpdateOneID(deployment.ID)
			if tc.serving {
				update.SetServingRevisionID(uuid.New())
			}
			if tc.candidate {
				update.SetCandidateRevisionID(uuid.New())
			}
			require.NoError(t, update.Exec(t.Context()))

			stored, err := deployments.Get(t.Context(), deployment.ID)
			require.NoError(t, err)
			require.Equal(t, tc.want, stored.OccupiesPool(), "the Go spelling")

			usage, err := deployments.PoolUsageByEnvironment(t.Context(), []uuid.UUID{environment.ID})
			require.NoError(t, err)
			require.Equal(t, tc.want, usage[environment.ID].AppCount == 1, "the SQL spelling")

			require.NoError(t, client.Deployment.DeleteOneID(deployment.ID).Exec(t.Context()))
		})
	}
}

// A pool can only become oversubscribed by accident, but once it has, every app
// in it must still be able to shrink -- otherwise the one change that would fix
// the environment is the one it refuses.
func TestDeploymentRepo_ReductionAdmittedInAnOversubscribedPool(t *testing.T) {
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(2))

	crowded := make([]uuid.UUID, 0, 3)
	for range 3 {
		deployment := addDeployment(t, deployments, environment.ID)
		require.NoError(t, client.Deployment.UpdateOneID(deployment.ID).
			SetIsolatedCPU(milliCPU(1)).
			SetServingRevisionID(uuid.New()).
			Exec(t.Context()))
		crowded = append(crowded, deployment.ID)
	}

	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: crowded[0], IsolatedCPU: milliCPU(0.5)}, seedCPUQuota)
	require.NoError(t, err, "a reduction must be admitted even though the pool is over")

	_, err = setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: crowded[1], IsolatedCPU: milliCPU(1.5)}, seedCPUQuota)
	require.ErrorIs(t, err, biz.ErrEnvironmentCPUPoolExhausted, "a raise is still refused")
}

// The two write paths spell the same intent differently on purpose, so each is
// pinned to what its own request shape can say.

// The resources request carries a whole runner spec, so an absent ceiling means
// none -- otherwise an operator who clears the field can never get back to the
// size their CPU implies.
func TestDeploymentRepo_AbsentCeilingClearsAStoredOne(t *testing.T) {
	deployments, _, environment, _ := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(4))
	deployment := addDeployment(t, deployments, environment.ID)

	stored := int64(1024)
	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: milliCPU(1), MaxMemoryMiB: &stored}, seedCPUQuota)
	require.NoError(t, err)
	after, err := deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Equal(t, &stored, after.MaxMemoryMiB)

	_, err = setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{EnvironmentID: environment.ID, DeploymentID: deployment.ID, IsolatedCPU: milliCPU(1)}, seedCPUQuota)
	require.NoError(t, err)
	after, err = deployments.Get(t.Context(), deployment.ID)
	require.NoError(t, err)
	require.Nil(t, after.MaxMemoryMiB, "an absent ceiling is a choice, not a silence")
}

// The license bound is re-verified at the moments capacity is handed out, not
// only when pools change: the license is signed and the pools are not, so a
// pool edited behind the API's back must not buy new capacity. Apps already
// serving are exempt -- their capacity was already handed out, and blocking
// their redeploys would hold running software hostage to a ledger dispute.
func TestDeploymentRepo_LicenseReverifiedWhenCapacityIsHandedOut(t *testing.T) {
	// The pools were written under a big license and the checks below run under
	// a small one, which is exactly what a ledger edited behind the API's back
	// looks like: pools the license on file could never have admitted.
	const tamperedLicense appdeploy.MilliCPU = appdeploy.MilliCPUPerCore

	cases := []struct {
		name string
		mode appdeploy.EnvironmentMode
	}{
		{name: "isolated", mode: appdeploy.EnvironmentModeIsolated},
		{name: "shared", mode: appdeploy.EnvironmentModeShared},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deployments, _, environment, client := newCPUPoolEnvironment(t, tc.mode, milliCPU(4))

			parked := addDeployment(t, deployments, environment.ID)
			err := admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
				DeploymentID:               parked.ID,
				ExpectedEnvironmentVersion: 1,
				Transition:                 admitCandidateTransition(t, parked, seedClaimableRevision(t, client, parked)),
			}, tamperedLicense)
			require.ErrorIs(t, err, biz.ErrAppRunnerEnvCPULimitExceeded,
				"a claim beginning an occupancy must not be admitted over the license")

			serving := addDeployment(t, deployments, environment.ID)
			occupyPool(t, client, serving.ID)
			current, err := deployments.Get(t.Context(), serving.ID)
			require.NoError(t, err)
			err = admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
				DeploymentID:               current.ID,
				ExpectedEnvironmentVersion: 1,
				Transition:                 admitCandidateTransition(t, current, seedClaimableRevision(t, client, current)),
			}, tamperedLicense)
			require.NoError(t, err, "an app already serving redeploys over the license")
		})
	}
}

// The same re-verification guards a share raise: a tampered pool has room to
// spare by construction, so the pool bound alone would admit anything.
func TestDeploymentRepo_RaiseReverifiesTheLicense(t *testing.T) {
	const tamperedLicense appdeploy.MilliCPU = appdeploy.MilliCPUPerCore
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, milliCPU(100))
	deployment := addDeployment(t, deployments, environment.ID)
	occupyPool(t, client, deployment.ID)

	_, err := setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: environment.ID,
		DeploymentID:  deployment.ID,
		IsolatedCPU:   milliCPU(50),
	}, tamperedLicense)
	require.ErrorIs(t, err, biz.ErrAppRunnerEnvCPULimitExceeded)

	_, err = setDeploymentResourcesInTx(t.Context(), deployments, biz.AllocateDeploymentResourcesCmd{
		EnvironmentID: environment.ID,
		DeploymentID:  deployment.ID,
		IsolatedCPU:   milliCPU(0.3),
	}, tamperedLicense)
	require.NoError(t, err, "a reduction is always admitted; it moves toward every bound")
}

// Pools sized exactly to the license are the steady state of every customer who
// provisioned to what they bought, so the bound has to admit equality. It does
// only because the license check asks whether what is already allocated fits,
// adding nothing; a future reading that adds the claimant's share would refuse
// every fully provisioned cluster's next deploy.
func TestDeploymentRepo_ClaimAdmittedWhenPoolsExactlyFillTheLicense(t *testing.T) {
	const license appdeploy.MilliCPU = 4 * appdeploy.MilliCPUPerCore
	deployments, _, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, license)
	deployment := addDeployment(t, deployments, environment.ID)

	err := admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, seedClaimableRevision(t, client, deployment)),
	}, license)
	require.NoError(t, err)
}

// The license sum must count the same environments the write-time check counts.
// An environment on its way out holds nothing, and counting it would refuse
// every deploy in the cluster until the teardown finished.
func TestDeploymentRepo_LicenseSumIgnoresDepartingEnvironments(t *testing.T) {
	const license appdeploy.MilliCPU = 4 * appdeploy.MilliCPUPerCore
	deployments, environments, environment, client := newCPUPoolEnvironment(t, appdeploy.EnvironmentModeIsolated, license)

	departing := newEnvironment()
	departing.CPUPool = milliCPU(1000)
	departing.Status = appdeploy.EnvironmentStatusDeleting
	require.NoError(t, createEnvironmentInTx(t.Context(), environments, departing, seedCPUQuota))

	deployment := addDeployment(t, deployments, environment.ID)
	err := admitCandidateInTx(t.Context(), deployments, biz.AdmitCandidateCmd{
		DeploymentID:               deployment.ID,
		ExpectedEnvironmentVersion: 1,
		Transition:                 admitCandidateTransition(t, deployment, seedClaimableRevision(t, client, deployment)),
	}, license)
	require.NoError(t, err)
}
