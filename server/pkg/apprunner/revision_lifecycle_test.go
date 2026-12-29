package apprunner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	kerrors "github.com/go-kratos/kratos/v3/errors"
	appdeployv1 "github.com/langgenius/dify-enterprise/pkg/apis/appdeploy/v1"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestLoadRevisionStoresBundleDSLBeforeWorkerLoad(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	revision := testRevisionLoad(deployment, deployment.Serving.RevisionID, false)

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))

	state, ok := runner.registry.revisionDebugState(deployment.DeploymentID, revision.revision.RevisionID)
	require.True(t, ok)
	require.NotNil(t, state.Prepared)
	require.Equal(t, "test-version", state.Prepared.SourceVersion)
	content, err := os.ReadFile(state.Prepared.DSLPath)
	require.NoError(t, err)
	require.Equal(t, testDebugYAML(), string(content))
}

func TestLoadRevisionRejectsBundleIdentityMismatch(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	client := runner.controlPlane.(*fakeControlPlane)
	client.bundles[deployment.Serving.RevisionID] = enterpriseclient.RevisionBundle{
		TenantID:        deployment.TenantID,
		AppID:           "wrong-app",
		EnvironmentID:   deployment.EnvironmentID,
		DeploymentID:    deployment.DeploymentID,
		RevisionID:      deployment.Serving.RevisionID,
		SourceVersionID: "77777777-7777-4777-8777-777777777777",
		SourceVersion:   "test-version",
		Kind:            appdeploy.KindWorkflow,
		DSL:             []byte(testDebugYAML()),
	}

	err := runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	})

	var runErr *RunError
	require.ErrorAs(t, err, &runErr)
	require.Equal(t, "revision failed to load", runErr.Failure.Message)
	require.NotContains(t, err.Error(), "runtime bundle identity mismatch")
	require.ErrorContains(t, runErr.Cause, "runtime bundle identity mismatch")
	require.ErrorIs(t, err, runErr.Cause)
	requireRunError(t, err, RunFailureServiceNotReady)
}

func TestLoadRevisionRejectsUnknownBundleKindBeforeMaterializingDSL(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	client := runner.controlPlane.(*fakeControlPlane)
	client.bundles[deployment.Serving.RevisionID] = enterpriseclient.RevisionBundle{
		TenantID:        deployment.TenantID,
		AppID:           deployment.AppID,
		EnvironmentID:   deployment.EnvironmentID,
		DeploymentID:    deployment.DeploymentID,
		RevisionID:      deployment.Serving.RevisionID,
		SourceVersionID: "77777777-7777-4777-8777-777777777777",
		SourceVersion:   "test-version",
		Kind:            appdeploy.Kind("rag-pipeline"),
		DSL:             []byte(testDebugYAML()),
	}

	err := runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	})

	var runErr *RunError
	require.ErrorAs(t, err, &runErr)
	require.Equal(t, "revision failed to load", runErr.Failure.Message)
	require.NotContains(t, err.Error(), `unsupported runtime bundle kind "rag-pipeline"`)
	require.ErrorContains(t, runErr.Cause, `unsupported runtime bundle kind "rag-pipeline"`)
	require.ErrorIs(t, err, runErr.Cause)
	requireRunError(t, err, RunFailureServiceNotReady)
	_, statErr := os.Stat(filepath.Join(runner.config.GetDslCache().GetDir(), deployment.Serving.RevisionID, "main.yaml"))
	require.ErrorIs(t, statErr, os.ErrNotExist)
	state, ok := runner.registry.revisionDebugState(deployment.DeploymentID, deployment.Serving.RevisionID)
	require.True(t, ok)
	require.Nil(t, state.Prepared)
	require.Equal(t, FailureStageBundleFetch, state.Failure.Stage)
}

func TestLoadPreparingRevisionQueuesFailure(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "", "revision-1")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	client := runner.controlPlane.(*fakeControlPlane)
	client.fetchErrs[deployment.Preparing.RevisionID] = errors.New("bundle unavailable")

	err := runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Preparing.RevisionID, true),
	})

	require.Error(t, err)
	pending := runner.registry.SnapshotReceipts().results.Preparations
	require.Len(t, pending, 1)
	require.NotNil(t, pending[0].Failure)
	require.Equal(t, appdeploy.PreparationFailureRuntimeUnavailable, *pending[0].Failure)
	require.Equal(t, "bundle unavailable", pending[0].FailureMessage)
	require.Len(t, runner.controller.wake, 1)
}

func TestRepeatedLoadOfReadyRevisionFetchesOnce(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	revision := testRevisionLoad(deployment, deployment.Serving.RevisionID, false)

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))
	revision.prepared = true
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))

	require.Equal(t, 1, runner.controlPlane.(*fakeControlPlane).fetchCount())
}

func TestRepeatedPreparingLoadFetchesOnceAndKeepsOneReceipt(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "", "revision-1")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	revision := testRevisionLoad(deployment, deployment.Preparing.RevisionID, true)

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))
	revision.prepared = true
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))

	client := runner.controlPlane.(*fakeControlPlane)
	require.Equal(t, 1, client.fetchCount())
	pending := runner.registry.SnapshotReceipts().results.Preparations
	require.Len(t, pending, 1)
	require.Nil(t, pending[0].Failure)
}

func TestPreparingReceiptQueueDoesNotDeadlockRevisionLoad(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	preparing := testDeployment(1, "", "revision-1")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(preparing))

	done := make(chan error, 1)
	go func() {
		done <- runner.loadRevisions(context.Background(), []revisionLoad{
			testRevisionLoad(preparing, preparing.Preparing.RevisionID, true),
		})
	}()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("load deadlocked while queueing its preparation result")
	}
	require.True(t, revisionReady(runner.registry, preparing.DeploymentID, preparing.Preparing.RevisionID))
	require.Len(t, runner.registry.SnapshotReceipts().results.Preparations, 1)
}

func TestServingRevisionDoesNotQueuePreparation(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))

	require.True(t, revisionReady(runner.registry, deployment.DeploymentID, deployment.Serving.RevisionID))
	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations)
}

func TestPreparedRevisionStaysLoadedUntilResultIsReconciled(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "", "revision-1")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))

	err := runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Preparing.RevisionID, true),
	})

	require.NoError(t, err)
	require.True(t, revisionReady(runner.registry, deployment.DeploymentID, deployment.Preparing.RevisionID))
	require.Len(t, runner.registry.SnapshotReceipts().results.Preparations, 1)
}

func TestPreparedRevisionRebindsRunSecretsAfterPromotion(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	preparing := testDeployment(1, "", "revision-1")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(preparing))

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(preparing, preparing.Preparing.RevisionID, true),
	}))
	previousSecrets, err := runner.runSecrets.load(preparing.Preparing.RevisionID)
	require.NoError(t, err)

	serving := testDeployment(2, "revision-1", "")
	client := runner.controlPlane.(*fakeControlPlane)
	client.mu.Lock()
	client.resolveSecretsErr = errors.New("enterprise unavailable")
	client.mu.Unlock()
	require.NoError(t, applyAssignments(t, runner, serving))

	require.Eventually(t, func() bool {
		resolutions := client.secretResolutionsSnapshot()
		return len(resolutions) == 2 && resolutions[1].Generation == serving.Serving.Generation
	}, time.Second, time.Millisecond)
	currentSecrets, err := runner.runSecrets.load(serving.Serving.RevisionID)
	require.NoError(t, err)
	require.Same(t, previousSecrets, currentSecrets)
	require.Equal(t, 1, client.fetchCount())
	require.True(t, revisionReady(runner.registry, serving.DeploymentID, serving.Serving.RevisionID))
}

func TestPromotedRevisionCredentialGoneFailsCurrentGeneration(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	preparing := testDeployment(1, "", "revision-1")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(preparing))
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(preparing, preparing.Preparing.RevisionID, true),
	}))

	client := runner.controlPlane.(*fakeControlPlane)
	client.mu.Lock()
	client.resolveSecretsErr = kerrors.New(
		422,
		appdeployv1.ErrorReason_APPDEPLOY_CREDENTIAL_GONE.String(),
		"credential no longer exists",
	).GRPCStatus().Err()
	client.mu.Unlock()
	serving := testDeployment(2, "revision-1", "")
	require.NoError(t, applyAssignments(t, runner, serving))

	select {
	case <-runner.runSecrets.failureWake:
	case <-time.After(time.Second):
		t.Fatal("the refresh loop did not report the credential loss")
	}
	failures := runner.runSecrets.drainFailures()
	require.Len(t, failures, 1)
	failure := failures[0]
	require.Equal(t, serving.Serving.Generation, failure.generation,
		"the loss is reported against the generation the revision was promoted to")
	runner.controller.markRevisionFailed(failure)

	state, ok := runner.registry.revisionDebugState(serving.DeploymentID, serving.Serving.RevisionID)
	require.True(t, ok)
	require.Equal(t, RevisionFailed, state.State)
	_, err := runner.runSecrets.load(serving.Serving.RevisionID)
	require.ErrorIs(t, err, errRunSecretsUnavailable)
}

func TestLateFetchCannotCommitOrQueueResultAfterGenerationChanges(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	preparing := testDeployment(1, "", "revision-1")
	serving := testDeployment(2, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(preparing))
	client := runner.controlPlane.(*fakeControlPlane)
	entered := make(chan struct{})
	releaseFetch := make(chan struct{})
	client.beforeFetch = func(enterpriseclient.AssignedRevisionRef) {
		close(entered)
		<-releaseFetch
	}

	loadDone := make(chan error, 1)
	go func() {
		loadDone <- runner.loadRevisions(context.Background(), []revisionLoad{
			testRevisionLoad(preparing, preparing.Preparing.RevisionID, true),
		})
	}()
	<-entered

	applyDone := make(chan error, 1)
	go func() {
		applyDone <- applyRunnerAssignments(runner, deploymentStateFromControlPlane(serving))
	}()
	require.Eventually(t, func() bool {
		servingRevisionID, preparingRevisionID, ok := deploymentActiveRevisionIDs(runner.registry, serving.DeploymentID)
		return ok && servingRevisionID == serving.Serving.RevisionID && preparingRevisionID == ""
	}, time.Second, time.Millisecond)
	close(releaseFetch)

	require.NoError(t, <-loadDone)
	require.NoError(t, <-applyDone)
	require.False(t, revisionReady(runner.registry, serving.DeploymentID, serving.Serving.RevisionID))
	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations)
	_, err := runner.runSecrets.load(serving.Serving.RevisionID)
	require.ErrorIs(t, err, errRunSecretsUnavailable)
}

func TestObsoleteRevisionDoesNotCleanCurrentSameRevision(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	current := testDeployment(2, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(current))
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(current, current.Serving.RevisionID, false),
	}))

	obsolete := current
	obsolete.Serving.Generation = 1
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(obsolete, obsolete.Serving.RevisionID, false),
	}))

	require.True(t, revisionReady(runner.registry, current.DeploymentID, current.Serving.RevisionID))
	_, err := runner.runSecrets.load(current.Serving.RevisionID)
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(runner.config.GetDslCache().GetDir(), current.Serving.RevisionID, "main.yaml"))
	require.NoError(t, err)
}

func TestObsoleteFetchFailureCannotFailCurrentSameRevision(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	first := testDeployment(1, "", "revision-1")
	current := testDeployment(2, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(first))
	client := runner.controlPlane.(*fakeControlPlane)
	client.fetchErrs[first.Preparing.RevisionID] = errors.New("bundle unavailable")
	entered := make(chan struct{})
	releaseFetch := make(chan struct{})
	client.beforeFetch = func(enterpriseclient.AssignedRevisionRef) {
		close(entered)
		<-releaseFetch
	}

	loadDone := make(chan error, 1)
	go func() {
		loadDone <- runner.loadRevisions(context.Background(), []revisionLoad{
			testRevisionLoad(first, first.Preparing.RevisionID, true),
		})
	}()
	<-entered

	applyDone := make(chan error, 1)
	go func() {
		applyDone <- applyRunnerAssignments(runner, deploymentStateFromControlPlane(current))
	}()
	require.Eventually(t, func() bool {
		servingRevisionID, preparingRevisionID, ok := deploymentActiveRevisionIDs(runner.registry, current.DeploymentID)
		return ok && servingRevisionID == current.Serving.RevisionID && preparingRevisionID == ""
	}, time.Second, time.Millisecond)
	close(releaseFetch)

	require.NoError(t, <-loadDone)
	require.NoError(t, <-applyDone)
	client.beforeFetch = nil
	delete(client.fetchErrs, current.Serving.RevisionID)
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(current, current.Serving.RevisionID, false),
	}))
	require.True(t, revisionReady(runner.registry, current.DeploymentID, current.Serving.RevisionID))
	require.Empty(t, runner.registry.SnapshotReceipts().results.Preparations)
}

func TestFailedLoadCancelsTheRunsOnTheRevisionItTearsDown(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))
	runContext, cancel := context.WithCancel(t.Context())
	lease, err := runner.registry.OpenRun(testWorkflowTarget(deployment), "task-1", func(error) { cancel() })
	require.NoError(t, err)
	t.Cleanup(lease.Close)
	runner.runSecrets.remove(deployment.Serving.RevisionID)

	rebound := testRevisionLoad(deployment, deployment.Serving.RevisionID, false)
	rebound.prepared = true
	err = runner.loadRevisions(t.Context(), []revisionLoad{rebound})

	requireRunError(t, err, RunFailureServiceNotReady)
	require.ErrorIs(t, runContext.Err(), context.Canceled,
		"the run holding the revision is cancelled before its worker is taken away")
}

func TestPrepareFailureStages(t *testing.T) {
	for _, stage := range []FailureStage{
		FailureStageBundleFetch,
		FailureStageDSLMaterialize,
		FailureStageSecretPrepare,
		FailureStageGraphonLoad,
	} {
		require.True(t, isPrepareFailureStage(stage))
	}
	require.False(t, isPrepareFailureStage(FailureStageReconcile))
}

func testRevisionLoad(
	deployment enterpriseclient.DeploymentAssignment,
	revisionID string,
	preparing bool,
) revisionLoad {
	assignment := deployment.Serving
	if preparing {
		assignment = deployment.Preparing
	}
	return revisionLoad{
		revision:  assignedRevisionRef(deployment, revisionID, assignment.Generation),
		preparing: preparing,
	}
}

func TestLoadRevisionKeepsTheBundleFilePolicy(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	client := runner.controlPlane.(*fakeControlPlane)
	client.bundles[deployment.Serving.RevisionID] = enterpriseclient.RevisionBundle{
		TenantID:        deployment.TenantID,
		AppID:           deployment.AppID,
		EnvironmentID:   deployment.EnvironmentID,
		DeploymentID:    deployment.DeploymentID,
		RevisionID:      deployment.Serving.RevisionID,
		SourceVersionID: "77777777-7777-4777-8777-777777777777",
		SourceVersion:   "test-version",
		Kind:            appdeploy.KindWorkflow,
		DSL:             []byte(testDebugYAML()),
		FilePolicy:      &appdeploy.FilePolicy{Enabled: true, NumberLimits: 4, ImageNumberLimits: 4},
	}
	revision := testRevisionLoad(deployment, deployment.Serving.RevisionID, false)

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))

	state, ok := runner.registry.revisionDebugState(deployment.DeploymentID, revision.revision.RevisionID)
	require.True(t, ok)
	require.NotNil(t, state.Prepared)
	require.Equal(t,
		&appdeploy.FilePolicy{Enabled: true, NumberLimits: 4, ImageNumberLimits: 4},
		state.Prepared.FilePolicy,
	)
}

func TestFailLoadWakesTheControllerOnlyForAServingReload(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "revision-2")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	drainControllerWake(runner)

	report, err := runner.failLoad(
		t.Context(),
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
		FailureStageGraphonLoad,
		time.Now(),
		errors.New("graphon refused the dsl"),
	)
	require.Error(t, err)
	require.Nil(t, report)
	select {
	case <-runner.controller.wake:
	default:
		t.Fatal("a serving reload failure did not wake the reconcile loop")
	}
	require.Equal(t, RevisionFailed, revisionStateOf(runner.registry, deployment.DeploymentID, deployment.Serving.RevisionID))

	report, err = runner.failLoad(
		t.Context(),
		testRevisionLoad(deployment, deployment.Preparing.RevisionID, true),
		FailureStageGraphonLoad,
		time.Now(),
		errors.New("graphon refused the dsl"),
	)
	require.Error(t, err)
	require.NotNil(t, report)
	select {
	case <-runner.controller.wake:
		t.Fatal("a preparing failure wakes through its queued receipt, not failLoad")
	default:
	}
}

func drainControllerWake(runner *Runner) {
	select {
	case <-runner.controller.wake:
	default:
	}
}

func TestLoadRevisionMaterializesTheBundleWorkflowTemplates(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	templateDSL := []byte("app:\n  name: order\n")
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      "app-1",
		SourceWorkflowID: "workflow-1",
		SourceVersion:    "v1",
		DSL:              templateDSL,
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	bundle := testRevisionBundle(deployment, appdeploy.KindWorkflow)
	bundle.WorkflowTemplates = []appdeploy.WorkflowTemplate{template}
	bundle.WorkflowToolBindings = []appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-1", CalleeTemplateID: template.ID}}
	runner.controlPlane.(*fakeControlPlane).bundles[deployment.Serving.RevisionID] = bundle
	revision := testRevisionLoad(deployment, deployment.Serving.RevisionID, false)

	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{revision}))

	state, ok := runner.registry.revisionDebugState(deployment.DeploymentID, revision.revision.RevisionID)
	require.True(t, ok)
	require.NotNil(t, state.Prepared)
	// A template lives under its own revision, so unloading takes it along.
	path := filepath.Join(filepath.Dir(state.Prepared.DSLPath), "templates", template.ID+".yaml")
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, templateDSL, content)
}

func TestLoadedRevisionCarriesTheBundleWorkflowDependencies(t *testing.T) {
	runner := newRuntimeReconcileTestRunner(t)
	deployment := testDeployment(1, "revision-1", "")
	template := appdeploy.WorkflowTemplate{
		SourceAppID:      "app-1",
		SourceWorkflowID: "workflow-1",
		SourceVersion:    "v1",
		DSL:              []byte("app:\n  name: order\n"),
	}
	template.DSLHash = template.ComputeDSLHash()
	template.ID = appdeploy.NewWorkflowTemplateID(template.SourceAppID, template.SourceWorkflowID, template.DSLHash)
	bindings := []appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-1", CalleeTemplateID: template.ID}}
	bundle := testRevisionBundle(deployment, appdeploy.KindWorkflow)
	bundle.WorkflowTemplates = []appdeploy.WorkflowTemplate{template}
	bundle.WorkflowToolBindings = bindings
	runner.controlPlane.(*fakeControlPlane).bundles[deployment.Serving.RevisionID] = bundle

	loadedRevision, _, err := runner.fetchLoadedRevision(
		t.Context(),
		assignedRevisionRef(deployment, deployment.Serving.RevisionID, deployment.Serving.Generation),
	)

	require.NoError(t, err)
	require.Equal(t, bundle.SourceVersion, loadedRevision.SourceVersion)
	require.Equal(t, bindings, loadedRevision.WorkflowToolBindings)
	require.Len(t, loadedRevision.WorkflowTemplates, 1)
	require.Equal(t, template.ID, loadedRevision.WorkflowTemplates[0].ID)
	require.FileExists(t, loadedRevision.WorkflowTemplates[0].DSLPath)
}

func TestUnloadRevisionRemovesItsWorkflowTemplates(t *testing.T) {
	store := newDSLStore(t.TempDir())
	path, err := store.WriteTemplate("revision-1", "template-1", []byte("app:\n"))
	require.NoError(t, err)

	require.NoError(t, store.Remove("revision-1"))

	require.NoFileExists(t, path)
}

func TestDSLStoreRejectsATemplateKeyThatEscapesTheRevision(t *testing.T) {
	store := newDSLStore(t.TempDir())

	_, err := store.WriteTemplate("revision-1", "../escape", []byte("app:\n"))

	require.ErrorIs(t, err, errInvalidDSLKey)
}
