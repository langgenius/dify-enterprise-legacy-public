package k8s

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/apprunnerroute"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/biz"
)

type fakeIsolatedDeployments struct {
	biz.DeploymentRepo
	targets []biz.IsolatedDeploymentTarget
	err     error
}

func (f fakeIsolatedDeployments) ActiveIsolatedTargets(context.Context, uuid.UUID) ([]biz.IsolatedDeploymentTarget, error) {
	return f.targets, f.err
}

func isolatedProvisioner(client ProbeClient, reader biz.DeploymentRepo) *BackendProvisioner {
	return newBackendProvisionerForTest(
		func(biz.EnvironmentSpec) (ProbeClient, error) { return client, nil },
		AppRunnerRuntimeConfig{
			ControlEndpoint:      "grpc.example:443",
			Image:                "img",
			PluginManagerBaseURL: "http://plugin-manager:8084",
			PluginDaemonEndpoint: "http://dify-plugin-daemon-svc.dify.svc:5002",
			PluginDaemonKey:      "plugin-daemon-key",
			CodeExecution:        testCodeExecutionConfig(),
		},
		reader,
		newFakeRunnerJoinTokens(),
	)
}

func isolatedSpec(environmentID uuid.UUID) biz.EnvironmentSpec {
	return biz.EnvironmentSpec{
		EnvironmentID: environmentID,
		Name:          "prod",
		Mode:          appdeploy.EnvironmentModeIsolated,
		Namespace:     "ns",
		CPU:           1500,
	}
}

func isolatedTarget() biz.IsolatedDeploymentTarget {
	return biz.IsolatedDeploymentTarget{
		RunnerID:     uuid.New(),
		TenantID:     uuid.New(),
		DeploymentID: uuid.New(),
		AppID:        uuid.New(),
		IsolatedCPU:  appdeploy.MilliCPUPerCore,
	}
}

func TestReconcileIsolatedRunnersAppliesOneRunnerPerDeployment(t *testing.T) {
	environmentID := uuid.New()
	first := isolatedTarget()
	second := isolatedTarget()
	firstName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, first.DeploymentID)
	secondName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, second.DeploymentID)
	client := &fakeProbeClient{
		listNames: []string{firstName, secondName, "apprunner-stale"},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{first, second},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))
	if err != nil {
		t.Fatalf("bootstrap isolated: %v", err)
	}
	if len(client.appliedSpecs) != 2 {
		t.Fatalf("applied specs = %d, want 2", len(client.appliedSpecs))
	}
	byDeployment := make(map[string]AppRunnerApplySpec, len(client.appliedSpecs))
	for _, spec := range client.appliedSpecs {
		byDeployment[spec.Labels[appRunnerLabelDeploymentID]] = spec
	}
	firstSpec := byDeployment[first.DeploymentID.String()]
	secondSpec := byDeployment[second.DeploymentID.String()]
	if firstSpec.Name == secondSpec.Name {
		t.Fatalf("deployments share resource name %q", firstSpec.Name)
	}
	if firstSpec.Labels[appRunnerLabelRunnerID] == secondSpec.Labels[appRunnerLabelRunnerID] {
		t.Fatalf("deployments share runner id %q", firstSpec.Labels[appRunnerLabelRunnerID])
	}
	if len(client.deletedNames) != 1 || client.deletedNames[0] != "apprunner-stale" {
		t.Fatalf("deleted names = %v, want stale runner", client.deletedNames)
	}
}

// A deployment that stopped being a target — undeployed and fully drained —
// has its runner reclaimed by the same sweep that prunes orphans.
func TestReconcileIsolatedRunnersDeletesInactiveDeploymentRunner(t *testing.T) {
	environmentID := uuid.New()
	active := isolatedTarget()
	drainedName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, uuid.New())
	client := &fakeProbeClient{
		listNames: []string{
			apprunnerroute.BuildIsolatedAppRunnerName(environmentID, active.DeploymentID),
			drainedName,
		},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{active},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))
	require.NoError(t, err)
	require.Equal(t, []string{drainedName}, client.deletedNames)
}

func TestBootstrapIsolatedFailureCarriesDeploymentID(t *testing.T) {
	target := isolatedTarget()
	client := &fakeProbeClient{
		applyErr: errors.New("apply rejected"),
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{target},
	}).ReconcileRunners(t.Context(), isolatedSpec(uuid.New()))
	var provisionErr *biz.IsolatedProvisionError
	if !errors.As(err, &provisionErr) {
		t.Fatalf("error = %v, want IsolatedProvisionError", err)
	}
	if provisionErr.DeploymentID != target.DeploymentID {
		t.Fatalf("deployment id = %s, want %s", provisionErr.DeploymentID, target.DeploymentID)
	}
	if provisionErr.Kind != biz.IsolatedProvisionFailureInternal {
		t.Fatalf("failure kind = %q", provisionErr.Kind)
	}
}

func TestReconcileIsolatedRunnersClassifiesJoinTokenLookupFailure(t *testing.T) {
	tests := map[string]struct {
		err      error
		wantKind biz.IsolatedProvisionFailureKind
	}{
		"forbidden": {
			err:      biz.ErrK8sForbidden,
			wantKind: biz.IsolatedProvisionFailureTargetAccessDenied,
		},
		"unknown join token repository failure is internal": {
			err:      errors.New("join token repository failed"),
			wantKind: biz.IsolatedProvisionFailureInternal,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			target := isolatedTarget()
			client := &fakeProbeClient{joinTokenErr: test.err}

			err := isolatedProvisioner(client, fakeIsolatedDeployments{
				targets: []biz.IsolatedDeploymentTarget{target},
			}).ReconcileRunners(t.Context(), isolatedSpec(uuid.New()))
			var provisionErr *biz.IsolatedProvisionError
			if !errors.As(err, &provisionErr) {
				t.Fatalf("error = %v, want IsolatedProvisionError", err)
			}
			if provisionErr.DeploymentID != target.DeploymentID {
				t.Fatalf("deployment id = %s, want %s", provisionErr.DeploymentID, target.DeploymentID)
			}
			if provisionErr.Kind != test.wantKind {
				t.Fatalf("failure kind = %q, want %q", provisionErr.Kind, test.wantKind)
			}
		})
	}
}

func TestIsolatedApplyFailureKind(t *testing.T) {
	tests := map[string]struct {
		err  error
		want biz.IsolatedProvisionFailureKind
	}{
		"rbac denied": {
			err:  biz.ErrK8sForbidden,
			want: biz.IsolatedProvisionFailureTargetAccessDenied,
		},
		"kubernetes deadline": {
			err:  context.DeadlineExceeded,
			want: biz.IsolatedProvisionFailureTargetUnavailable,
		},
		"platform invariant": {
			err:  errors.New("join-token ownership invariant failed"),
			want: biz.IsolatedProvisionFailureInternal,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, isolatedApplyFailureKind(test.err))
		})
	}
}

func TestValidateIsolatedTarget(t *testing.T) {
	t.Run("missing deployment id", func(t *testing.T) {
		target := isolatedTarget()
		target.DeploymentID = uuid.Nil

		require.Error(t, validateIsolatedTarget(target))
	})

	t.Run("missing tenant id", func(t *testing.T) {
		target := isolatedTarget()
		target.TenantID = uuid.Nil

		require.Error(t, validateIsolatedTarget(target))
	})

	t.Run("missing app id", func(t *testing.T) {
		target := isolatedTarget()
		target.AppID = uuid.Nil

		require.Error(t, validateIsolatedTarget(target))
	})

	t.Run("cpu below minimum", func(t *testing.T) {
		target := isolatedTarget()
		target.IsolatedCPU = appdeploy.MinMilliCPU - 1

		require.Error(t, validateIsolatedTarget(target))
	})
}

// A preparing runner that never comes up is the revision's problem, not the
// environment's: the runner reports its own preparation result, and the reaper
// fails revisions nobody reports on. Reconciling applies and returns.
func TestReconcileIsolatedRunnersSucceedsWithoutWaitingForPods(t *testing.T) {
	target := isolatedTarget()
	client := &fakeProbeClient{}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{target},
	}).ReconcileRunners(t.Context(), isolatedSpec(uuid.New()))
	if err != nil {
		t.Fatalf("reconcile runners: %v", err)
	}
	if len(client.appliedSpecs) != 1 {
		t.Fatalf("applied specs = %d, want 1", len(client.appliedSpecs))
	}
}

func TestReconcileIsolatedRunnersPrunesOrphans(t *testing.T) {
	environmentID := uuid.New()
	client := &fakeProbeClient{
		listNames: []string{"apprunner-orphan"},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))
	if err != nil {
		t.Fatalf("bootstrap isolated: %v", err)
	}
	if len(client.appliedSpecs) != 0 {
		t.Fatalf("applied specs = %d, want 0", len(client.appliedSpecs))
	}
	if len(client.deletedNames) != 1 {
		t.Fatalf("deleted names = %v", client.deletedNames)
	}
}

// An isolated runner is sized by the share its deployment was allocated, not by
// the environment pool that share came out of. Sizing from the pool is how one
// environment's accounting used to be spent once per app.
func TestReconcileIsolatedRunnersSizesRunnersFromTheirDeployment(t *testing.T) {
	environmentID := uuid.New()
	small := isolatedTarget()
	small.IsolatedCPU = 500
	large := isolatedTarget()
	large.IsolatedCPU = 4 * appdeploy.MilliCPUPerCore
	client := &fakeProbeClient{
		listNames: []string{
			apprunnerroute.BuildIsolatedAppRunnerName(environmentID, small.DeploymentID),
			apprunnerroute.BuildIsolatedAppRunnerName(environmentID, large.DeploymentID),
		},
	}

	// The pool is 1.5 — neither runner may inherit it.
	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{small, large},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))
	if err != nil {
		t.Fatalf("reconcile isolated runners: %v", err)
	}

	got := map[string]appdeploy.MilliCPU{}
	for _, spec := range client.appliedSpecs {
		got[spec.Name] = spec.CPU
	}
	want := map[string]appdeploy.MilliCPU{
		apprunnerroute.BuildIsolatedAppRunnerName(environmentID, small.DeploymentID): 500,
		apprunnerroute.BuildIsolatedAppRunnerName(environmentID, large.DeploymentID): 4 * appdeploy.MilliCPUPerCore,
	}
	for name, wantCPU := range want {
		if got[name] != wantCPU {
			t.Fatalf("runner %s cpu = %v, want %v (pool was 1.5)", name, got[name], wantCPU)
		}
	}
}

func appliedNames(client *fakeProbeClient) []string {
	names := make([]string, 0, len(client.appliedSpecs))
	for _, spec := range client.appliedSpecs {
		names = append(names, spec.Name)
	}
	return names
}

func TestReconcileIsolatedRunnersKeepsRunnerOfTargetThatFailsToBuild(t *testing.T) {
	environmentID := uuid.New()
	broken := isolatedTarget()
	healthy := isolatedTarget()
	brokenName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, broken.DeploymentID)
	healthyName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, healthy.DeploymentID)
	client := &fakeProbeClient{
		listNames:          []string{brokenName, healthyName, "apprunner-stale"},
		joinTokenErrByName: map[string]error{brokenName: errors.New("join token secret unreadable")},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{broken, healthy},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))

	failures := biz.IsolatedProvisionErrors(err)
	require.Len(t, failures, 1)
	require.Equal(t, broken.DeploymentID, failures[0].DeploymentID)
	require.Equal(t, biz.IsolatedProvisionFailureInternal, failures[0].Kind)
	require.Equal(t, []string{healthyName}, appliedNames(client))
	require.Equal(t, []string{"apprunner-stale"}, client.deletedNames)
}

func TestReconcileIsolatedRunnersAppliesTheRestWhenOneApplyFails(t *testing.T) {
	environmentID := uuid.New()
	rejected := isolatedTarget()
	healthy := isolatedTarget()
	rejectedName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, rejected.DeploymentID)
	healthyName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, healthy.DeploymentID)
	client := &fakeProbeClient{
		applyErrByName: map[string]error{rejectedName: biz.ErrK8sForbidden},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{rejected, healthy},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))

	failures := biz.IsolatedProvisionErrors(err)
	require.Len(t, failures, 1)
	require.Equal(t, rejected.DeploymentID, failures[0].DeploymentID)
	require.Equal(t, biz.IsolatedProvisionFailureTargetAccessDenied, failures[0].Kind)
	require.Equal(t, []string{rejectedName, healthyName}, appliedNames(client))
}

func TestReconcileIsolatedRunnersJoinsEveryTargetFailure(t *testing.T) {
	environmentID := uuid.New()
	first := isolatedTarget()
	second := isolatedTarget()
	third := isolatedTarget()
	firstName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, first.DeploymentID)
	thirdName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, third.DeploymentID)
	client := &fakeProbeClient{
		applyErrByName: map[string]error{
			firstName: errors.New("first rejected"),
			thirdName: context.DeadlineExceeded,
		},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{first, second, third},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))

	failures := biz.IsolatedProvisionErrors(err)
	require.Len(t, failures, 2)
	require.Equal(t, first.DeploymentID, failures[0].DeploymentID)
	require.Equal(t, biz.IsolatedProvisionFailureInternal, failures[0].Kind)
	require.Equal(t, third.DeploymentID, failures[1].DeploymentID)
	require.Equal(t, biz.IsolatedProvisionFailureTargetUnavailable, failures[1].Kind)
	require.Len(t, client.appliedSpecs, 3)
}

func TestReconcileIsolatedRunnersKeepsRunnerOfTargetWithoutRunnerID(t *testing.T) {
	environmentID := uuid.New()
	unregistered := isolatedTarget()
	unregistered.RunnerID = uuid.Nil
	healthy := isolatedTarget()
	unregisteredName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, unregistered.DeploymentID)
	healthyName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, healthy.DeploymentID)
	client := &fakeProbeClient{listNames: []string{unregisteredName, healthyName}}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{unregistered, healthy},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))

	failures := biz.IsolatedProvisionErrors(err)
	require.Len(t, failures, 1)
	require.Equal(t, unregistered.DeploymentID, failures[0].DeploymentID)
	require.Equal(t, biz.IsolatedProvisionFailureTargetInvalid, failures[0].Kind)
	require.Empty(t, client.deletedNames)
	require.Equal(t, []string{healthyName}, appliedNames(client))
}

func TestReconcileIsolatedRunnersStopsWhenListingFails(t *testing.T) {
	client := &fakeProbeClient{listErr: errors.New("list timed out")}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{isolatedTarget()},
	}).ReconcileRunners(t.Context(), isolatedSpec(uuid.New()))

	bootstrapErr, ok := biz.AsBootstrapError(err)
	require.True(t, ok, "error = %v, want BootstrapError", err)
	require.Equal(t, biz.BootstrapErrK8sUnreachable, bootstrapErr.Code)
	require.Empty(t, client.deletedNames)
	require.Empty(t, client.appliedSpecs)
}

func TestReconcileIsolatedRunnersAppliesAfterOrphanDeleteFails(t *testing.T) {
	environmentID := uuid.New()
	target := isolatedTarget()
	targetName := apprunnerroute.BuildIsolatedAppRunnerName(environmentID, target.DeploymentID)
	client := &fakeProbeClient{
		listNames:       []string{"apprunner-stale"},
		deleteErrByName: map[string]error{"apprunner-stale": biz.ErrK8sForbidden},
	}

	err := isolatedProvisioner(client, fakeIsolatedDeployments{
		targets: []biz.IsolatedDeploymentTarget{target},
	}).ReconcileRunners(t.Context(), isolatedSpec(environmentID))

	bootstrapErr, ok := biz.AsBootstrapError(err)
	require.True(t, ok, "error = %v, want BootstrapError", err)
	require.Equal(t, biz.BootstrapErrInsufficientRBAC, bootstrapErr.Code)
	require.Empty(t, biz.IsolatedProvisionErrors(err))
	require.Equal(t, []string{targetName}, appliedNames(client))
}
