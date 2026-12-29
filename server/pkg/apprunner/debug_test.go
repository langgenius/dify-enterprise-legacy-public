package apprunner

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func newStartedDebugRunner(t *testing.T) (*DebugRunner, func()) {
	t.Helper()
	runner, err := NewDebugRunner(testRunnerConfig(t), testRunnerLogger())
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, runner.StartDebug(ctx))
	return runner, func() {
		cancel()
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		require.NoError(t, runner.Stop(stopCtx))
	}
}

func TestDebugLoadServesRevisionThroughTheControlPlanePath(t *testing.T) {
	runner, cleanup := newStartedDebugRunner(t)
	defer cleanup()

	response, err := runner.DebugLoad(t.Context(), DebugLoadRequest{
		WorkflowID: "debug-workflow",
		YAML:       testDebugYAML(),
	})

	require.NoError(t, err)
	require.Len(t, response.Revisions, 1)
	revisionID := response.Revisions[0].RevisionID
	require.Equal(t, string(RevisionReady), response.Revisions[0].Status)
	require.Equal(t, "debug-workflow", response.Revisions[0].SourceVersionID)
	require.FileExists(t, filepath.Join(runner.config.GetDslCache().GetDir(), revisionID, "main.yaml"))
	_, err = runner.runSecrets.admit(revisionID, time.Now())
	require.NoError(t, err)

	_, err = runner.DebugUnload(t.Context(), DebugUnloadRequest{DeploymentID: response.Revisions[0].DeploymentID})
	require.NoError(t, err)
	require.Empty(t, runner.DebugRevisions().Revisions)
	require.NoDirExists(t, filepath.Join(runner.config.GetDslCache().GetDir(), revisionID))
}

func TestDebugLoadRunsWorkflowOnLoadedRevision(t *testing.T) {
	runner, cleanup := newStartedDebugRunner(t)
	defer cleanup()

	response, err := runner.DebugLoad(t.Context(), DebugLoadRequest{YAML: testDebugYAML()})
	require.NoError(t, err)
	require.Len(t, response.Revisions, 1)
	target, ok := runner.DebugRunTarget(response.Revisions[0].RevisionID)
	require.True(t, ok)

	session, err := runner.RunDebugWorkflow(t.Context(), target, WorkflowRunRequest{ResponseMode: ResponseModeBlocking})

	require.NoError(t, err)
	waitCtx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	terminal, err := session.Wait(waitCtx)
	require.NoError(t, err)
	require.Nil(t, terminal.Failure)
	require.Contains(t, string(terminal.Payload), `"status":"succeeded"`)
}

func TestDebugLoadReplacesSameRevisionAndKeepsDSL(t *testing.T) {
	runner, cleanup := newStartedDebugRunner(t)
	defer cleanup()

	request := DebugLoadRequest{
		DeploymentID: "debug-reload",
		YAML:         testDebugYAML(),
	}
	first, err := runner.DebugLoad(t.Context(), request)
	require.NoError(t, err)
	require.Len(t, first.Revisions, 1)

	second, err := runner.DebugLoad(t.Context(), request)
	require.NoError(t, err)
	require.Len(t, second.Revisions, 1)
	require.Equal(t, first.Revisions[0].RevisionID, second.Revisions[0].RevisionID)
	require.Equal(t, string(RevisionReady), second.Revisions[0].Status)
	require.FileExists(t, filepath.Join(
		runner.config.GetDslCache().GetDir(),
		second.Revisions[0].RevisionID,
		"main.yaml",
	))
}

func TestParseDebugLoadRequestScopesDefaultRevisionIDToDeployment(t *testing.T) {
	first, err := parseDebugLoadRequest(DebugLoadRequest{
		DeploymentID: "debug-one",
		YAML:         testDebugYAML(),
	})
	require.NoError(t, err)
	firstAgain, err := parseDebugLoadRequest(DebugLoadRequest{
		DeploymentID: "debug-one",
		YAML:         testDebugYAML(),
	})
	require.NoError(t, err)
	second, err := parseDebugLoadRequest(DebugLoadRequest{
		DeploymentID: "debug-two",
		YAML:         testDebugYAML(),
	})
	require.NoError(t, err)

	require.Equal(t, first.bundle.RevisionID, firstAgain.bundle.RevisionID)
	require.NotEqual(t, first.bundle.RevisionID, second.bundle.RevisionID)
}

func TestParseDebugLoadRequestHidesValidationCause(t *testing.T) {
	tests := map[string]struct {
		request DebugLoadRequest
		message string
		cause   string
	}{
		"workflow yaml": {
			request: DebugLoadRequest{YAML: "app: ["},
			message: "debug workflow yaml is invalid",
			cause:   "parse yaml",
		},
		"credentials": {
			request: DebugLoadRequest{
				YAML:        testDebugYAML(),
				Credentials: map[string]any{"secret-token": []any{}},
			},
			message: "debug credentials are invalid",
			cause:   "unsupported debug credential group \"secret-token\"",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := parseDebugLoadRequest(tt.request)

			var runErr *RunError
			require.ErrorAs(t, err, &runErr)
			requireRunError(t, err, RunFailureInvalidRequest)
			require.Equal(t, tt.message, runErr.Failure.Message)
			require.NotContains(t, err.Error(), tt.cause)
			require.ErrorContains(t, runErr.Cause, tt.cause)
			require.ErrorIs(t, err, runErr.Cause)
		})
	}
}

func TestDebugLoadRejectsRevisionOwnedByAnotherDeployment(t *testing.T) {
	runner, cleanup := newStartedDebugRunner(t)
	defer cleanup()

	first, err := runner.DebugLoad(t.Context(), DebugLoadRequest{
		DeploymentID: "debug-one",
		RevisionID:   "shared-debug-revision",
		YAML:         testDebugYAML(),
	})
	require.NoError(t, err)
	require.Len(t, first.Revisions, 1)

	_, err = runner.DebugLoad(t.Context(), DebugLoadRequest{
		DeploymentID: "debug-two",
		RevisionID:   "shared-debug-revision",
		YAML:         testDebugYAML(),
	})
	var runErr *RunError
	require.ErrorAs(t, err, &runErr)
	require.Equal(t, "deployment state conflicts with the requested assignment", runErr.Failure.Message)
	require.NotContains(t, err.Error(), errRevisionOwnedByAnotherDeployment.Error())
	require.ErrorIs(t, err, errRevisionOwnedByAnotherDeployment)
	requireRunError(t, err, RunFailureServiceNotReady)
	require.Len(t, runner.DebugRevisions().Revisions, 1)
	require.Equal(t, "debug-one", runner.DebugRevisions().Revisions[0].DeploymentID)
}

func TestDebugLoadReportsInvalidDSLAndCleansUp(t *testing.T) {
	runner, cleanup := newStartedDebugRunner(t)
	defer cleanup()

	const (
		deploymentID = "debug-failure"
		revisionID   = "debug-failure-revision"
	)
	loadDone := make(chan error, 1)
	go func() {
		// The fake worker rejects a DSL without a top-level `app:` key.
		_, err := runner.DebugLoad(t.Context(), DebugLoadRequest{
			DeploymentID: deploymentID,
			RevisionID:   revisionID,
			YAML:         "\"app\":\n  name: test-app\n",
		})
		loadDone <- err
	}()

	select {
	case err := <-loadDone:
		var runErr *RunError
		require.ErrorAs(t, err, &runErr)
		require.Equal(t, "revision failed to load", runErr.Failure.Message)
		require.NotContains(t, err.Error(), "dsl app.name is required")
		require.ErrorContains(t, runErr.Cause, "dsl app.name is required")
		require.ErrorIs(t, err, runErr.Cause)
		requireRunError(t, err, RunFailureServiceNotReady)
	case <-time.After(5 * time.Second):
		t.Fatal("DebugLoad cleanup deadlocked")
	}

	require.Empty(t, runner.DebugRevisions().Revisions)
	_, ok := runner.registry.revisionDebugState(deploymentID, revisionID)
	require.False(t, ok)
	_, err := runner.runSecrets.admit(revisionID, time.Now())
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(runner.config.GetDslCache().GetDir(), revisionID))

	response, err := runner.DebugLoad(t.Context(), DebugLoadRequest{
		DeploymentID: deploymentID,
		RevisionID:   revisionID,
		YAML:         testDebugYAML(),
	})
	require.NoError(t, err)
	require.Len(t, response.Revisions, 1)
}

func TestDebugUnloadRejectsActiveRun(t *testing.T) {
	runner, cleanup := newStartedDebugRunner(t)
	defer cleanup()

	response, err := runner.DebugLoad(t.Context(), DebugLoadRequest{
		WorkflowID: "debug-workflow",
		YAML:       testDebugYAML(),
	})
	require.NoError(t, err)
	require.Len(t, response.Revisions, 1)

	target, ok := runner.DebugRunTarget(response.Revisions[0].RevisionID)
	require.True(t, ok)
	run, err := runner.registry.OpenRun(target, "debug-active-run", func(error) {})
	require.NoError(t, err)
	defer run.Close()

	_, err = runner.DebugUnload(t.Context(), DebugUnloadRequest{DeploymentID: target.DeploymentID})
	requireRunError(t, err, RunFailureServiceNotReady)
	require.Len(t, runner.DebugRevisions().Revisions, 1)

	run.Close()
	remaining, err := runner.DebugUnload(t.Context(), DebugUnloadRequest{DeploymentID: target.DeploymentID})
	require.NoError(t, err)
	require.Empty(t, remaining.Revisions)
}

func TestDebugLoadCleanupKeepsConcurrentReplacement(t *testing.T) {
	plane := newLocalControlPlane()
	first := enterpriseclient.RevisionBundle{DeploymentID: "debug-app", RevisionID: "revision-1"}
	second := enterpriseclient.RevisionBundle{DeploymentID: "debug-app", RevisionID: "revision-2"}
	plane.put(first, enterpriseclient.RunSecrets{})
	plane.put(second, enterpriseclient.RunSecrets{})

	plane.removeIfRevision(first.DeploymentID, first.RevisionID)

	response, err := plane.Reconcile(t.Context(), enterpriseclient.AppliedRunnerState{}, enterpriseclient.RunnerReceiptBatch{})
	require.NoError(t, err)
	require.Len(t, response.Assignments.Deployments, 1)
	require.Equal(t, second.RevisionID, response.Assignments.Deployments[0].Serving.RevisionID)

	plane.removeIfRevision(second.DeploymentID, second.RevisionID)

	response, err = plane.Reconcile(t.Context(), enterpriseclient.AppliedRunnerState{}, enterpriseclient.RunnerReceiptBatch{})
	require.NoError(t, err)
	require.Empty(t, response.Assignments.Deployments)
}

func TestDebugLoadRejectsUnsafeRevisionID(t *testing.T) {
	_, err := parseDebugLoadRequest(DebugLoadRequest{
		RevisionID: "../evil",
		YAML:       testDebugYAML(),
	})

	require.ErrorContains(t, err, "revision_id")
}

func TestDebugDeploymentIDRejectsUnsafeExplicitValues(t *testing.T) {
	cases := []string{
		"../evil",
		"debug/evil",
		`debug\evil`,
		"..",
		"   ",
	}

	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			deploymentID, err := debugDeploymentID(raw, "test-app")

			require.Error(t, err)
			require.Empty(t, deploymentID)
			require.Contains(t, err.Error(), "deployment_id")
		})
	}
}

func TestDebugDeploymentIDAllowsDefaultAndSafeExplicitValues(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		idSegment string
		want      string
	}{
		{
			name:      "default",
			raw:       "",
			idSegment: "test-app",
			want:      "debug-test-app",
		},
		{
			name:      "debug prefix",
			raw:       "debug-my-app",
			idSegment: "ignored",
			want:      "debug-my-app",
		},
		{
			name:      "simple app id",
			raw:       "app-123",
			idSegment: "ignored",
			want:      "app-123",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			deploymentID, err := debugDeploymentID(tc.raw, tc.idSegment)

			require.NoError(t, err)
			require.Equal(t, tc.want, deploymentID)
		})
	}
}
