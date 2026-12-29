package apprunner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestNewRunSecretsGenerationMatchesRuntimeNeeds(t *testing.T) {
	now := time.Now().UTC()
	generation, err := newRunSecretsSnapshot(
		enterpriseclient.RunSecrets{
			SecretEnv: map[string]string{"API_KEY": "secret"},
			Credentials: []enterpriseclient.Credential{{
				ProviderID: "openai",
				Category:   appdeploy.PluginCategoryModel,
				Payload:    []byte(`{"api_key":"secret"}`),
			}},
		},
		worker.LoadPlan{
			SecretEnvNames: []string{"API_KEY"},
			CredentialSlots: []worker.LoadCredentialSlot{{
				ProviderID: "openai",
				Category:   appdeploy.PluginCategoryModel,
			}},
		},
		now,
		time.Minute,
	)

	require.NoError(t, err)
	require.Equal(t, "secret", generation.SecretEnv["API_KEY"])
	require.Len(t, generation.Credentials, 1)
	require.Equal(t, now.Add(3*time.Minute), generation.ExpiresAt)
}

func TestNewRunSecretsGenerationRejectsIncompleteClosure(t *testing.T) {
	_, err := newRunSecretsSnapshot(
		enterpriseclient.RunSecrets{},
		worker.LoadPlan{SecretEnvNames: []string{"API_KEY"}},
		time.Now(),
		time.Minute,
	)

	require.ErrorContains(t, err, "secret environment closure does not match load plan")
}

func TestNewRunSecretsGenerationRequiresExactClosure(t *testing.T) {
	loadPlan := worker.LoadPlan{
		SecretEnvNames: []string{"TOKEN"},
		CredentialSlots: []worker.LoadCredentialSlot{{
			ProviderID: "provider",
			Category:   appdeploy.PluginCategoryModel,
		}},
	}
	tests := []struct {
		name   string
		mutate func(*enterpriseclient.RunSecrets, *worker.LoadPlan)
		want   string
	}{
		{
			name: "extra secret environment",
			mutate: func(secrets *enterpriseclient.RunSecrets, _ *worker.LoadPlan) {
				secrets.SecretEnv["EXTRA"] = "secret"
			},
			want: "secret environment closure",
		},
		{
			name: "duplicate secret environment in plan",
			mutate: func(_ *enterpriseclient.RunSecrets, loadPlan *worker.LoadPlan) {
				loadPlan.SecretEnvNames = append(loadPlan.SecretEnvNames, "TOKEN")
			},
			want: "duplicate secret environment",
		},
		{
			name: "duplicate credential",
			mutate: func(secrets *enterpriseclient.RunSecrets, _ *worker.LoadPlan) {
				secrets.Credentials = append(secrets.Credentials, secrets.Credentials[0])
			},
			want: "duplicate run credential",
		},
		{
			name: "duplicate credential slot in plan",
			mutate: func(_ *enterpriseclient.RunSecrets, loadPlan *worker.LoadPlan) {
				loadPlan.CredentialSlots = append(loadPlan.CredentialSlots, loadPlan.CredentialSlots[0])
			},
			want: "duplicate load plan credential",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectedSecrets := enterpriseclient.RunSecrets{
				SecretEnv: map[string]string{"TOKEN": "secret"},
				Credentials: []enterpriseclient.Credential{{
					ProviderID: "provider",
					Category:   appdeploy.PluginCategoryModel,
					Payload:    []byte(`{"token":"secret"}`),
				}},
			}
			expectedPlan := worker.LoadPlan{
				SecretEnvNames:  append([]string(nil), loadPlan.SecretEnvNames...),
				CredentialSlots: append([]worker.LoadCredentialSlot(nil), loadPlan.CredentialSlots...),
			}
			tt.mutate(&expectedSecrets, &expectedPlan)

			generation, err := newRunSecretsSnapshot(expectedSecrets, expectedPlan, time.Now(), time.Minute)
			require.ErrorContains(t, err, tt.want)
			require.Nil(t, generation)
		})
	}
}

func TestRefreshRunSecretsUsesRevisionNeeds(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.secrets = enterpriseclient.RunSecrets{SecretEnv: map[string]string{"API_KEY": "secret"}}
	revision := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	entry := &runSecretsEntry{
		revision: revision,
		wake:     make(chan struct{}, 1),
	}

	err := runner.runSecrets.refresh(
		t.Context(),
		revision,
		worker.LoadedRevision{LoadPlan: worker.LoadPlan{SecretEnvNames: []string{"API_KEY"}}},
		entry,
	)

	require.NoError(t, err)
	require.Equal(t, "secret", entry.Load().SecretEnv["API_KEY"])
}

func TestRunSecretsStoreRejectsExpiredGeneration(t *testing.T) {
	store := newAdmissionOnlyStore()
	entry := store.reset("revision-1")
	entry.Store(&worker.RunSecrets{ExpiresAt: time.Now().Add(-time.Second)})

	_, err := store.admit("revision-1", time.Now())

	require.ErrorIs(t, err, errRunSecretsExpired)
}

func TestRunSecretsStoreReplacesGenerationAtomically(t *testing.T) {
	store := newAdmissionOnlyStore()
	now := time.Now()
	first := &worker.RunSecrets{
		SecretEnv:   map[string]string{"A": "first", "B": "first"},
		Credentials: []worker.RunCredential{{Payload: []byte(`{"token":"first"}`)}},
		ExpiresAt:   now.Add(time.Minute),
	}
	second := &worker.RunSecrets{
		SecretEnv:   map[string]string{"A": "second", "B": "second"},
		Credentials: []worker.RunCredential{{Payload: []byte(`{"token":"second"}`)}},
		ExpiresAt:   now.Add(time.Minute),
	}
	store.reset("revision-1").Store(first)
	captured, err := store.admit("revision-1", now)
	require.NoError(t, err)

	var wg sync.WaitGroup
	inconsistent := make(chan string, 1)
	for range 32 {
		wg.Go(func() {
			for range 1_000 {
				generation, err := store.admit("revision-1", now)
				if err != nil {
					select {
					case inconsistent <- err.Error():
					default:
					}
					return
				}
				marker := generation.SecretEnv["A"]
				if marker != generation.SecretEnv["B"] || !strings.Contains(string(generation.Credentials[0].Payload), marker) {
					select {
					case inconsistent <- marker:
					default:
					}
					return
				}
			}
		})
	}
	store.slot("revision-1").Store(second)
	wg.Wait()
	select {
	case marker := <-inconsistent:
		require.Fail(t, "observed partial generation", marker)
	default:
	}
	require.Same(t, first, captured)
	current, err := store.admit("revision-1", now)
	require.NoError(t, err)
	require.Same(t, second, current)
}

func TestRunSecretsEntryRebindsToNewerGenerationAndWakesRefresh(t *testing.T) {
	deployment := testDeployment(1, "revision-1", "")
	current := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	entry := &runSecretsEntry{
		revision: current,
		wake:     make(chan struct{}, 1),
	}
	next := current
	next.Generation++

	require.NoError(t, entry.rebind(next))
	require.Equal(t, next, entry.currentRevision())
	select {
	case <-entry.wake:
	default:
		t.Fatal("rebind did not wake refresh")
	}

	require.NoError(t, entry.rebind(next))
	select {
	case <-entry.wake:
		t.Fatal("same generation woke refresh")
	default:
	}
}

func TestRunSecretsEntryRejectsInvalidRebind(t *testing.T) {
	deployment := testDeployment(2, "revision-1", "")
	current := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	tests := map[string]enterpriseclient.AssignedRevisionRef{
		"identity change": {
			TenantID:      current.TenantID,
			AppID:         current.AppID,
			EnvironmentID: current.EnvironmentID,
			DeploymentID:  current.DeploymentID,
			RevisionID:    "revision-2",
			Generation:    current.Generation + 1,
		},
		"generation moves backwards": {
			TenantID:      current.TenantID,
			AppID:         current.AppID,
			EnvironmentID: current.EnvironmentID,
			DeploymentID:  current.DeploymentID,
			RevisionID:    current.RevisionID,
			Generation:    current.Generation - 1,
		},
	}
	for name, next := range tests {
		t.Run(name, func(t *testing.T) {
			entry := &runSecretsEntry{
				revision: current,
				wake:     make(chan struct{}, 1),
			}

			require.Error(t, entry.rebind(next))
			require.Equal(t, current, entry.currentRevision())
		})
	}
}

func TestStartRunSecretsRefreshFailureKeepsReplacementEntry(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	client := runner.controlPlane.(*fakeControlPlane)
	client.resolveSecretsErr = errors.New("resolve secrets failed")
	started := make(chan struct{})
	release := make(chan struct{})
	client.beforeResolveSecrets = func(enterpriseclient.AssignedRevisionRef) {
		close(started)
		<-release
	}
	deployment := testDeployment(1, "revision-1", "")
	revision := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)

	failed := make(chan error, 1)
	go func() {
		failed <- runner.startRunSecretsRefresh(context.Background(), revision, worker.LoadedRevision{})
	}()
	<-started
	replacement, replacementCtx, err := runner.runSecrets.begin(context.Background(), revision)
	require.NoError(t, err)
	defer runner.runSecrets.done()
	close(release)

	require.Error(t, <-failed)
	require.Same(t, replacement, runner.runSecrets.slot(revision.RevisionID))
	require.NoError(t, replacementCtx.Err())
}

func TestRefreshRunSecretsDoesNotStoreResultForReboundRevision(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	current := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	entry := &runSecretsEntry{
		revision: current,
		wake:     make(chan struct{}, 1),
	}
	previous := &worker.RunSecrets{ExpiresAt: time.Now().Add(time.Minute)}
	entry.Store(previous)

	client := runner.controlPlane.(*fakeControlPlane)
	started := make(chan struct{})
	release := make(chan struct{})
	client.beforeResolveSecrets = func(enterpriseclient.AssignedRevisionRef) {
		close(started)
		<-release
	}
	done := make(chan error, 1)
	go func() {
		done <- runner.runSecrets.refresh(t.Context(), current, worker.LoadedRevision{}, entry)
	}()
	<-started
	next := current
	next.Generation++
	require.NoError(t, entry.rebind(next))
	close(release)

	require.NoError(t, <-done)
	require.Same(t, previous, entry.Load())
}

func TestRefreshRunSecretsFailurePreservesGeneration(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.resolveSecretsErr = errors.New("enterprise unavailable")
	revision := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	entry := &runSecretsEntry{
		revision: revision,
		wake:     make(chan struct{}, 1),
	}
	generation := &worker.RunSecrets{ExpiresAt: time.Now().Add(time.Minute)}
	entry.Store(generation)

	err := runner.runSecrets.refresh(
		t.Context(),
		revision,
		worker.LoadedRevision{},
		entry,
	)

	require.Error(t, err)
	require.Same(t, generation, entry.Load())
}

func TestRefreshRunSecretsCredentialGoneClearsGeneration(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.resolveSecretsErr = kerrors.New(
		422,
		appdeployv1.ErrorReason_APPDEPLOY_CREDENTIAL_GONE.String(),
		"credential no longer exists",
	).GRPCStatus().Err()
	revision := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	entry := &runSecretsEntry{
		revision: revision,
		wake:     make(chan struct{}, 1),
	}
	entry.Store(&worker.RunSecrets{ExpiresAt: time.Now().Add(time.Minute)})

	err := runner.runSecrets.refresh(
		t.Context(),
		revision,
		worker.LoadedRevision{},
		entry,
	)

	require.Error(t, err)
	require.True(t, enterpriseclient.IsCredentialGone(err))
	require.Nil(t, entry.Load())
}

func TestRefreshLoopReportsCredentialLoss(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.resolveSecretsErr = kerrors.New(
		422,
		appdeployv1.ErrorReason_APPDEPLOY_CREDENTIAL_GONE.String(),
		"credential no longer exists",
	).GRPCStatus().Err()
	revision := assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation)
	entry, loopCtx, err := runner.runSecrets.begin(t.Context(), revision)
	require.NoError(t, err)
	entry.wake <- struct{}{}
	stopped := make(chan struct{})
	go func() {
		runner.runSecrets.refreshLoop(loopCtx, worker.LoadedRevision{}, entry)
		close(stopped)
	}()

	<-runner.runSecrets.failureWake
	failures := runner.runSecrets.drainFailures()
	runner.runSecrets.stop()
	<-stopped

	require.Len(t, failures, 1)
	failure := failures[0]
	require.Equal(t, deployment.DeploymentID, failure.deploymentID)
	require.Equal(t, deployment.Serving.RevisionID, failure.revisionID)
	require.Equal(t, deployment.Serving.Generation, failure.generation)
	require.Equal(t, FailureStageSecretPrepare, failure.stage)
	require.True(t, enterpriseclient.IsCredentialGone(failure.err))
}

func TestRunSecretsFailureReportsSurviveAnAbsentConsumer(t *testing.T) {
	store := newRunSecretsStore(nil, nil, defaultRunSecretsRefreshInterval)
	const reported = 200
	for i := range reported {
		store.reportFailure(revisionFailure{
			deploymentID: "deployment-1",
			revisionID:   fmt.Sprintf("revision-%d", i),
			generation:   3,
			stage:        FailureStageSecretPrepare,
			err:          errors.New("credential no longer exists"),
		})
	}
	store.reportFailure(revisionFailure{
		deploymentID: "deployment-1",
		revisionID:   "revision-0",
		generation:   3,
		stage:        FailureStageSecretPrepare,
		err:          errors.New("credential still gone"),
	})

	failures := store.drainFailures()
	require.Len(t, failures, reported, "repeated reports of one revision generation coalesce, the rest all survive")
	require.Empty(t, store.drainFailures())
}

func TestRunSecretsRefreshIntervals(t *testing.T) {
	require.Equal(t, time.Minute, runSecretsRefreshInterval(0))
	require.Equal(t, 30*time.Second, runSecretsRefreshInterval(30))
	interval := time.Minute
	require.Equal(t, 48*time.Second, jitteredRunSecretsInterval(interval, 0))
	require.Equal(t, 54*time.Second, jitteredRunSecretsInterval(interval, 0.5))
	require.Equal(t, time.Minute, jitteredRunSecretsInterval(interval, 1))
}
