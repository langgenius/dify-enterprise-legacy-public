package apprunner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
	"github.com/stretchr/testify/require"
)

func TestRunnerRunWorkflowUsesLoadedSourceVersion(t *testing.T) {
	exp := installMemLogProvider(t)
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))

	session, err := runner.RunWorkflow(context.Background(), testWorkflowTarget(deployment), testServiceAPIWorkflowRunRequest())
	require.NoError(t, err)
	waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	terminal, err := session.Wait(waitCtx)
	require.NoError(t, err)
	require.Nil(t, terminal.Failure)
	require.Contains(t, string(terminal.Payload), `"workflow_id":"77777777-7777-4777-8777-777777777777"`)
	version, ok := attrString(t, exp.only(t), "dify.workflow.version")
	require.True(t, ok)
	require.Equal(t, "test-version", version)
}

func TestRunnerCancelBeforeRunStartsRefusesThatRun(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))
	target := testWorkflowTarget(deployment)
	req := testServiceAPIWorkflowRunRequest()

	require.NoError(t, runner.CancelWorkflow(target, req.TaskID),
		"cancelling a task that has not arrived is not a missing task")

	_, err := runner.RunWorkflow(context.Background(), target, req)
	requireRunError(t, err, RunFailureRequestCanceled)

	session, err := runner.RunWorkflow(context.Background(), target, req)
	require.NoError(t, err, "the tombstone is spent on the run it refused")
	waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	terminal, err := session.Wait(waitCtx)
	require.NoError(t, err)
	require.Nil(t, terminal.Failure)
}

func TestRunnerRefusesRunsOnceTheQueueIsFull(t *testing.T) {
	cfg := testRunnerConfig(t)
	cfg.Runtime.InflightRequestLimit = 1
	pauseFile := filepath.Join(t.TempDir(), "run-pause")
	t.Setenv("APPRUNNER_TEST_RUN_PAUSE_FILE", pauseFile)
	releaseWorker := func() { require.NoError(t, os.WriteFile(pauseFile, nil, 0o644)) }
	t.Cleanup(releaseWorker)

	runner, cleanup := newStartedTestRunnerWithConfig(t, cfg)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))
	target := testWorkflowTarget(deployment)

	running := testServiceAPIWorkflowRunRequest()
	running.TaskID = "task-running"
	runningSession, err := runner.RunWorkflow(context.Background(), target, running)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, err := os.Stat(pauseFile + ".entered")
		return err == nil
	}, 5*time.Second, 10*time.Millisecond, "the only worker never picked the run up")

	queued := testServiceAPIWorkflowRunRequest()
	queued.TaskID = "task-queued"
	queuedSession, err := runner.RunWorkflow(context.Background(), target, queued)
	require.NoError(t, err, "the queue has room for exactly this one")

	refused := testServiceAPIWorkflowRunRequest()
	refused.TaskID = "task-refused"
	_, err = runner.RunWorkflow(context.Background(), target, refused)
	requireRunError(t, err, RunFailureQueueFull)

	releaseWorker()
	waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, session := range []*RunSession{runningSession, queuedSession} {
		terminal, err := session.Wait(waitCtx)
		require.NoError(t, err)
		require.Nil(t, terminal.Failure)
	}
}

func TestRunnerCancelRejectsUnassignedRevision(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()

	err := runner.CancelWorkflow(WorkflowTarget{
		DeploymentID:  "missing",
		RevisionID:    "missing",
		TenantID:      "tenant",
		AppID:         "app",
		EnvironmentID: "environment",
	}, "task-1")

	requireRunError(t, err, RunFailureServiceNotReady)
}

func TestRunnerRunWorkflowReturnsServiceUnavailableForUnassignedRevision(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()

	_, err := runner.RunWorkflow(context.Background(), WorkflowTarget{DeploymentID: "missing", RevisionID: "missing", TenantID: "tenant", AppID: "app", EnvironmentID: "environment"}, testServiceAPIWorkflowRunRequest())
	requireRunError(t, err, RunFailureServiceNotReady)
}

func TestRunnerRunWorkflowRejectsMissingRuntimePolicy(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	runner.runtimePolicy.Store(nil)

	_, err := runner.RunWorkflow(
		context.Background(),
		WorkflowTarget{DeploymentID: "deployment-1", RevisionID: "revision-1"},
		testServiceAPIWorkflowRunRequest(),
	)

	requireRunError(t, err, RunFailureServiceNotReady)
	require.ErrorContains(t, err, "runtime policy is unavailable")
}

func TestRunnerRunWorkflowReturnsServiceUnavailableForAssignedUnreadyRevision(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))

	_, err := runner.RunWorkflow(context.Background(), testWorkflowTarget(deployment), testServiceAPIWorkflowRunRequest())
	requireRunError(t, err, RunFailureServiceNotReady)
}

func TestRunnerRunWorkflowRequiresTaskID(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	req := testServiceAPIWorkflowRunRequest()
	req.TaskID = ""

	_, err := runner.RunWorkflow(context.Background(), WorkflowTarget{
		DeploymentID: "deployment-1",
		RevisionID:   "revision-1",
	}, req)

	requireRunError(t, err, RunFailureInvalidRequest)
	require.ErrorContains(t, err, "task id is required")
}

func TestRunnerRunWorkflowRejectsMismatchedRuntimeIdentity(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))

	for name, mutate := range map[string]func(*WorkflowTarget){
		"tenant":      func(target *WorkflowTarget) { target.TenantID = "other-tenant" },
		"app":         func(target *WorkflowTarget) { target.AppID = "other-app" },
		"environment": func(target *WorkflowTarget) { target.EnvironmentID = "other-environment" },
	} {
		t.Run(name, func(t *testing.T) {
			target := testWorkflowTarget(deployment)
			mutate(&target)
			_, err := runner.RunWorkflow(context.Background(), target, testServiceAPIWorkflowRunRequest())
			requireRunError(t, err, RunFailureInvalidRequest)
		})
	}
}

func TestRunWorkflowReleasesTheRunOnEveryFailureBeforeSubmit(t *testing.T) {
	chat := &ChatRequest{Query: "hello"}
	expireSecrets := func(_ *testing.T, runner *Runner, revisionID string) {
		runner.runSecrets.reset(revisionID).Store(&worker.RunSecrets{ExpiresAt: time.Now().Add(-time.Second)})
	}
	stopWorkers := func(_ *testing.T, runner *Runner, _ string) { runner.workers.Stop() }
	tests := map[string]struct {
		kind    appdeploy.Kind
		chat    *ChatRequest
		arrange func(t *testing.T, runner *Runner, revisionID string)
		// wantAbandon is the error the message BeginRun opened is closed with;
		// empty means no message was opened, so no commit may follow.
		wantAbandon string
		wantCode    RunFailureCode
	}{
		"route does not match the revision": {
			kind:     appdeploy.KindChatflow,
			wantCode: RunFailureInvalidRequest,
		},
		"begin run fails": {
			kind: appdeploy.KindChatflow,
			chat: chat,
			arrange: func(_ *testing.T, runner *Runner, _ string) {
				runner.controlPlane.(*fakeControlPlane).beginRunErr = &enterpriseclient.BeginRunError{
					Kind:  enterpriseclient.BeginRunUnavailable,
					Cause: errors.New("outage"),
				}
			},
			wantCode: RunFailureServiceNotReady,
		},
		"secrets expired on a chat turn": {
			kind:        appdeploy.KindChatflow,
			chat:        chat,
			arrange:     expireSecrets,
			wantAbandon: "run secrets have expired",
			wantCode:    RunFailureServiceNotReady,
		},
		"secrets missing on a chat turn": {
			kind: appdeploy.KindChatflow,
			chat: chat,
			arrange: func(_ *testing.T, runner *Runner, revisionID string) {
				runner.runSecrets.remove(revisionID)
			},
			wantAbandon: "run secrets are unavailable",
			wantCode:    RunFailureServiceNotReady,
		},
		"submit fails on a chat turn": {
			kind:        appdeploy.KindChatflow,
			chat:        chat,
			arrange:     stopWorkers,
			wantAbandon: "workflow submission failed",
			wantCode:    RunFailureServiceNotReady,
		},
		"secrets expired on a workflow run": {
			kind:     appdeploy.KindWorkflow,
			arrange:  expireSecrets,
			wantCode: RunFailureServiceNotReady,
		},
		"submit fails on a workflow run": {
			kind:     appdeploy.KindWorkflow,
			arrange:  stopWorkers,
			wantCode: RunFailureServiceNotReady,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			runner, cleanup := newStartedTestRunner(t)
			defer cleanup()
			deployment := testDeployment(1, "revision-1", "")
			controlPlane := runner.controlPlane.(*fakeControlPlane)
			controlPlane.bundles[deployment.Serving.RevisionID] = testRevisionBundle(deployment, tt.kind)
			seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
			require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
				testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
			}))
			if tt.arrange != nil {
				tt.arrange(t, runner, deployment.Serving.RevisionID)
			}
			req := testServiceAPIWorkflowRunRequest()
			req.Chat = tt.chat

			_, err := runner.RunWorkflow(context.Background(), testWorkflowTarget(deployment), req)

			requireRunError(t, err, tt.wantCode)
			require.Zero(t, runner.registry.TotalInflight(), "the lease is released before the error returns")
			if tt.wantAbandon == "" {
				require.Empty(t, controlPlane.commitChatTurnsSnapshot())
				return
			}
			require.Eventually(t, func() bool {
				return len(controlPlane.commitChatTurnsSnapshot()) == 1
			}, 2*time.Second, 10*time.Millisecond, "the message BeginRun opened is never closed")
			commits := controlPlane.commitChatTurnsSnapshot()
			require.Len(t, commits, 1)
			require.Equal(t, testMessageID, commits[0].MessageID)
			require.Equal(t, enterpriseclient.ChatTurnStatusError, commits[0].Status)
			require.Equal(t, tt.wantAbandon, commits[0].Error)
		})
	}
}

func testServiceAPIWorkflowRunRequest() WorkflowRunRequest {
	attribution, err := NewWorkflowRunAttribution("test-user", runtimeidentity.UserFromEndUser, runtimeidentity.InvokeFromServiceAPI, "")
	if err != nil {
		panic(err)
	}
	return WorkflowRunRequest{
		ResponseMode: ResponseModeBlocking,
		UserID:       "test-user",
		TaskID:       "task-1",
		Attribution:  attribution,
	}
}

func TestNewWorkflowRunAttributionRequiresDifyIdentityConsistency(t *testing.T) {
	tests := []struct {
		name         string
		userID       string
		userFrom     runtimeidentity.UserFrom
		invokeFrom   runtimeidentity.InvokeFrom
		userAuthType runtimeidentity.UserAuthType
		wantErr      string
	}{
		{
			name:       "service api end-user",
			userID:     "user-1",
			userFrom:   runtimeidentity.UserFromEndUser,
			invokeFrom: runtimeidentity.InvokeFromServiceAPI,
		},
		{
			name:         "web app end-user",
			userID:       "end-user-1",
			userFrom:     runtimeidentity.UserFromEndUser,
			invokeFrom:   runtimeidentity.InvokeFromWebApp,
			userAuthType: runtimeidentity.UserAuthTypeExternal,
		},
		{
			name:       "debugger account",
			userID:     "account-1",
			userFrom:   runtimeidentity.UserFromAccount,
			invokeFrom: runtimeidentity.InvokeFromDebugger,
		},
		{
			name:         "missing user id",
			userFrom:     runtimeidentity.UserFromEndUser,
			invokeFrom:   runtimeidentity.InvokeFromWebApp,
			userAuthType: runtimeidentity.UserAuthTypePublic,
			wantErr:      "workflow run user_id is required",
		},
		{
			name:         "production rejects account",
			userID:       "account-1",
			userFrom:     runtimeidentity.UserFromAccount,
			invokeFrom:   runtimeidentity.InvokeFromWebApp,
			userAuthType: runtimeidentity.UserAuthTypePublic,
			wantErr:      "production workflow run must use an end-user",
		},
		{
			name:       "debugger rejects end-user",
			userID:     "end-user-1",
			userFrom:   runtimeidentity.UserFromEndUser,
			invokeFrom: runtimeidentity.InvokeFromDebugger,
			wantErr:    "debugger workflow run must use an account",
		},
		{
			name:       "web app requires an auth type",
			userID:     "end-user-1",
			userFrom:   runtimeidentity.UserFromEndUser,
			invokeFrom: runtimeidentity.InvokeFromWebApp,
			wantErr:    "web-app workflow run must carry an auth type",
		},
		{
			name:         "auth type is web-app only",
			userID:       "user-1",
			userFrom:     runtimeidentity.UserFromEndUser,
			invokeFrom:   runtimeidentity.InvokeFromServiceAPI,
			userAuthType: runtimeidentity.UserAuthTypePublic,
			wantErr:      "workflow run auth type is web-app only",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewWorkflowRunAttribution(tt.userID, tt.userFrom, tt.invokeFrom, tt.userAuthType)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestWorkflowRunAttributionInvokedByMatchesDify(t *testing.T) {
	tests := []struct {
		name         string
		userID       string
		userFrom     runtimeidentity.UserFrom
		invokeFrom   runtimeidentity.InvokeFrom
		userAuthType runtimeidentity.UserAuthType
	}{
		{
			name:       "end user",
			userID:     "end-user-1",
			userFrom:   runtimeidentity.UserFromEndUser,
			invokeFrom: runtimeidentity.InvokeFromServiceAPI,
		},
		{
			name:       "account",
			userID:     "account-1",
			userFrom:   runtimeidentity.UserFromAccount,
			invokeFrom: runtimeidentity.InvokeFromDebugger,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attribution, err := NewWorkflowRunAttribution(tt.userID, tt.userFrom, tt.invokeFrom, tt.userAuthType)
			require.NoError(t, err)
			require.Equal(t, "user:"+tt.userID, attribution.invokedBy())
		})
	}
}

func TestRunOutcomeUsesSupervisorIdentity(t *testing.T) {
	for name, outcome := range map[string]runOutcome{
		"success": {
			Outcome: &worker.Outcome{Result: worker.Result{
				WorkflowRunID: "worker-result-run",
				Data: WorkflowRunData{
					ID:         "worker-data-run",
					WorkflowID: "worker-workflow",
					Status:     WorkflowStatusSucceeded,
				},
			}},
			RunID:      "supervisor-run",
			WorkflowID: "supervisor-workflow",
		},
		"error": {
			Outcome: &worker.Outcome{Error: &worker.TaskError{
				WorkflowRunID: "worker-error-run",
				Error:         worker.TaskFailure{Message: "boom"},
			}},
			RunID:      "supervisor-run",
			WorkflowID: "supervisor-workflow",
		},
		"abandoned": {
			RunID:      "supervisor-run",
			WorkflowID: "supervisor-workflow",
		},
		"retired": {
			CanceledBy: errRevisionRetired,
			RunID:      "supervisor-run",
			WorkflowID: "supervisor-workflow",
		},
	} {
		t.Run(name, func(t *testing.T) {
			data := outcome.workflowRun()
			require.Equal(t, "supervisor-run", data.ID)
			require.Equal(t, "supervisor-workflow", data.WorkflowID)
		})
	}
}

func TestRunOutcomeRecordsRetirementCancellationAsStopped(t *testing.T) {
	status := (runOutcome{CanceledBy: errRevisionRetired}).workflowRun().Status

	require.Equal(t, workflowStatusStopped, status)
}
