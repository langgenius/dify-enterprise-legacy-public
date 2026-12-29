package apprunner

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

const (
	testConversationID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	testMessageID      = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
)

func TestRunWorkflowRejectsRouteThatDoesNotMatchTheRevisionKind(t *testing.T) {
	tests := map[string]struct {
		kind appdeploy.Kind
		chat *ChatRequest
	}{
		"chat route on a workflow revision": {
			kind: appdeploy.KindWorkflow,
			chat: &ChatRequest{Query: "hi"},
		},
		"workflow route on a chatflow revision": {
			kind: appdeploy.KindChatflow,
			chat: nil,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			runner, cleanup := newStartedTestRunner(t)
			defer cleanup()
			deployment := testDeployment(1, "revision-1", "")
			client := runner.controlPlane.(*fakeControlPlane)
			client.bundles[deployment.Serving.RevisionID] = testRevisionBundle(deployment, tt.kind)
			seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
			require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
				testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
			}))

			req := testServiceAPIWorkflowRunRequest()
			req.Chat = tt.chat
			_, err := runner.RunWorkflow(context.Background(), testWorkflowTarget(deployment), req)

			requireRunError(t, err, RunFailureInvalidRequest)
			require.ErrorContains(t, err, "run route does not match the deployed app mode")
			require.Empty(t, client.beginRuns, "a misrouted run never reaches admission")
		})
	}
}

func TestAdmitRunOpensTheConversationTurn(t *testing.T) {
	controlPlane := newFakeControlPlane()
	controlPlane.beginRunChat = &enterpriseclient.ChatTurnContext{
		ConversationID: testConversationID,
		MessageID:      testMessageID,
		DialogueCount:  3,
		History: []enterpriseclient.ChatHistoryTurn{{
			Query:  "who are you",
			Answer: "a bot",
			Files: []enterpriseclient.ChatMessageFile{
				{
					ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", Kind: "upload",
					Name: "note.txt", Extension: ".txt", MIMEType: "text/plain", Size: 4,
					BelongsTo: enterpriseclient.ChatMessageFileBelongsToUser,
				},
				{
					ID: "ffffffff-ffff-4fff-8fff-ffffffffffff", Kind: "tool",
					Name: "chart.png", Extension: ".png", MIMEType: "image/png", Size: 9,
					BelongsTo: enterpriseclient.ChatMessageFileBelongsToAssistant,
				},
			},
		}},
		Variables: []enterpriseclient.ChatVariable{{Name: "topic", ValueType: "string", Data: `"cats"`}},
	}
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)

	admitted, err := runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
		UserID:      "end-user-id",
		TaskID:      "task-1",
		Inputs:      map[string]any{"tone": "warm"},
		Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
		Chat:        &ChatRequest{Query: "hello", ConversationID: testConversationID, ParentMessageID: new(testMessageID)},
	}, time.Minute)
	require.NoError(t, err)

	require.Len(t, controlPlane.beginRuns, 1)
	require.Equal(t, &enterpriseclient.BeginRunChat{
		ConversationID:  testConversationID,
		ParentMessageID: new(testMessageID),
		Query:           "hello",
		Inputs:          map[string]any{"tone": "warm"},
		TaskID:          "task-1",
	}, controlPlane.beginRuns[0].Chat)

	require.Equal(t, &worker.ChatTurn{
		ConversationID: testConversationID,
		MessageID:      testMessageID,
		Query:          "hello",
		DialogueCount:  3,
		History: []worker.ChatHistory{{
			Query:  "who are you",
			Answer: "a bot",
			Files: []worker.ChatHistoryFile{
				{
					RunFile: worker.RunFile{
						ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", Kind: "upload",
						Name: "note.txt", Extension: ".txt", MIMEType: "text/plain", Size: 4,
					},
					BelongsTo: enterpriseclient.ChatMessageFileBelongsToUser,
				},
				{
					RunFile: worker.RunFile{
						ID: "ffffffff-ffff-4fff-8fff-ffffffffffff", Kind: "tool",
						Name: "chart.png", Extension: ".png", MIMEType: "image/png", Size: 9,
					},
					BelongsTo: enterpriseclient.ChatMessageFileBelongsToAssistant,
				},
			},
		}},
		Variables: []worker.ChatVariable{{Name: "topic", ValueType: "string", Data: `"cats"`}},
	}, admitted.chat)
}

func TestAdmitRunFailsChatTurnsThatCannotReachTheLedger(t *testing.T) {
	tests := map[string]struct {
		beginErr *enterpriseclient.BeginRunError
		code     RunFailureCode
		message  string
	}{
		"unknown conversation": {
			beginErr: &enterpriseclient.BeginRunError{Kind: enterpriseclient.BeginRunNotFound, Cause: errors.New("no conversation")},
			code:     RunFailureNotFound,
			message:  "conversation was not found",
		},
		"control plane down": {
			beginErr: &enterpriseclient.BeginRunError{Kind: enterpriseclient.BeginRunUnavailable, Cause: errors.New("outage")},
			code:     RunFailureServiceNotReady,
			message:  "conversation service is temporarily unavailable",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			controlPlane.beginRunErr = tt.beginErr
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)

			_, err = runner.admitRun(context.Background(), WorkflowTarget{}, PreparedRevision{}, WorkflowRunRequest{
				UserID:      "end-user-id",
				Attribution: testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "end-user-id", runtimeidentity.UserFromEndUser),
				Chat:        &ChatRequest{Query: "hello"},
			}, time.Minute)

			requireRunError(t, err, tt.code)
			require.Equal(t, tt.message, err.Error())
		})
	}
}

func TestCommitChatTurnReportsEveryTerminalState(t *testing.T) {
	tests := map[string]struct {
		outcome     *worker.Outcome
		wantStatus  string
		wantAnswer  string
		wantError   string
		wantTokens  int64
		wantUsage   map[string]any
		wantUpdates []enterpriseclient.ChatVariable
	}{
		"succeeded": {
			outcome: &worker.Outcome{Result: worker.Result{
				Data: WorkflowRunData{Status: WorkflowStatusSucceeded, Outputs: map[string]any{"answer": "hello"}, TotalTokens: 9},
				Chat: &worker.ChatOutcome{
					Metadata:        map[string]any{"usage": map[string]any{"total_tokens": float64(9)}},
					VariableUpdates: []worker.ChatVariable{{Name: "topic", ValueType: "string", Data: `"cats"`}},
				},
			}},
			wantStatus:  enterpriseclient.ChatTurnStatusNormal,
			wantAnswer:  "hello",
			wantTokens:  9,
			wantUsage:   map[string]any{"total_tokens": float64(9)},
			wantUpdates: []enterpriseclient.ChatVariable{{Name: "topic", ValueType: "string", Data: `"cats"`}},
		},
		"failed": {
			outcome: &worker.Outcome{Result: worker.Result{
				Data: WorkflowRunData{Status: WorkflowStatusFailed, Error: strPtr("node blew up")},
			}},
			wantStatus: enterpriseclient.ChatTurnStatusError,
			wantError:  "node blew up",
		},
		"stopped keeps the partial answer": {
			outcome: &worker.Outcome{Result: worker.Result{
				Data: WorkflowRunData{Status: workflowStatusStopped, Outputs: map[string]any{"answer": "hel"}},
			}},
			wantStatus: enterpriseclient.ChatTurnStatusStopped,
			wantAnswer: "hel",
		},
		"worker never reported a verdict": {
			outcome:    nil,
			wantStatus: enterpriseclient.ChatTurnStatusStopped,
		},
		"transport failure": {
			outcome: &worker.Outcome{Error: &worker.TaskError{
				Error: worker.TaskFailure{Code: "workflow_execute_failed", Message: "worker died"},
			}},
			wantStatus: enterpriseclient.ChatTurnStatusError,
			wantError:  "worker died",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			controlPlane := newFakeControlPlane()
			runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
			require.NoError(t, err)

			require.NoError(t, runner.commitChatTurn(context.Background(), testChatAdmittedRun(), tt.outcome))

			commits := controlPlane.commitChatTurnsSnapshot()
			require.Len(t, commits, 1)
			require.Equal(t, testMessageID, commits[0].MessageID)
			require.Equal(t, tt.wantStatus, commits[0].Status)
			require.Equal(t, tt.wantAnswer, commits[0].Answer)
			require.Equal(t, tt.wantError, commits[0].Error)
			require.Equal(t, tt.wantTokens, commits[0].TotalTokens)
			require.Equal(t, tt.wantUsage, commits[0].Usage)
			require.Equal(t, tt.wantUpdates, commits[0].VariableUpdates)
		})
	}
}

func TestCommitChatTurnRecordsRetirementCancellationAsStopped(t *testing.T) {
	controlPlane := newFakeControlPlane()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	record := testChatAdmittedRun()
	record.canceledBy = errRevisionRetired
	outcome := &worker.Outcome{Error: &worker.TaskError{
		Error: worker.TaskFailure{Code: "workflow_execute_failed", Message: "worker stopped"},
	}}

	require.NoError(t, runner.commitChatTurn(context.Background(), record, outcome))

	commits := controlPlane.commitChatTurnsSnapshot()
	require.Len(t, commits, 1)
	require.Equal(t, enterpriseclient.ChatTurnStatusStopped, commits[0].Status)
	require.Empty(t, commits[0].Error)
}

func TestCommitChatTurnRecordsBothSidesOfTheTurnsFiles(t *testing.T) {
	controlPlane := newFakeControlPlane()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	record := testChatAdmittedRun()
	record.fileContext = &worker.RunFiles{Files: []worker.RunFile{{
		ID: "11111111-1111-4111-8111-111111111111", Kind: "upload",
		Name: "note.txt", Extension: ".txt", MIMEType: "text/plain", Size: 4,
	}}}

	require.NoError(t, runner.commitChatTurn(context.Background(), record, &worker.Outcome{Result: worker.Result{
		Data: WorkflowRunData{Status: WorkflowStatusSucceeded},
		Chat: &worker.ChatOutcome{Files: []worker.RunFile{{
			ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", Kind: "tool",
			Name: "chart.png", Extension: ".png", MIMEType: "image/png", Size: 12,
		}}},
	}}))

	commits := controlPlane.commitChatTurnsSnapshot()
	require.Len(t, commits, 1)
	require.Equal(t, []enterpriseclient.ChatMessageFile{
		{
			ID: "11111111-1111-4111-8111-111111111111", Kind: "upload", Name: "note.txt",
			Extension: ".txt", MIMEType: "text/plain", Size: 4,
			BelongsTo: enterpriseclient.ChatMessageFileBelongsToUser,
		},
		{
			ID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee", Kind: "tool", Name: "chart.png",
			Extension: ".png", MIMEType: "image/png", Size: 12,
			BelongsTo: enterpriseclient.ChatMessageFileBelongsToAssistant,
		},
	}, commits[0].Files)
}

func TestRunWorkflowClosesTheMessageWhenTheRunNeverReachesTheWorker(t *testing.T) {
	runner, cleanup := newStartedTestRunner(t)
	defer cleanup()
	deployment := testDeployment(1, "revision-1", "")
	controlPlane := runner.controlPlane.(*fakeControlPlane)
	controlPlane.bundles[deployment.Serving.RevisionID] = testRevisionBundle(deployment, appdeploy.KindChatflow)
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(context.Background(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))
	req := testServiceAPIWorkflowRunRequest()
	req.Chat = &ChatRequest{Query: "hello"}
	runner.workers.Stop()

	_, err := runner.RunWorkflow(context.Background(), testWorkflowTarget(deployment), req)

	requireRunError(t, err, RunFailureServiceNotReady)
	require.Eventually(t, func() bool {
		commits := controlPlane.commitChatTurnsSnapshot()
		return len(commits) == 1 &&
			commits[0].MessageID == testMessageID &&
			commits[0].Status == enterpriseclient.ChatTurnStatusError &&
			commits[0].Error == "workflow submission failed"
	}, 2*time.Second, 10*time.Millisecond, "the message BeginRun opened is never closed")
}

func TestRunWorkflowClosesTheMessageWhenStoredFileValidationFails(t *testing.T) {
	uploadID := "11111111-1111-4111-8111-111111111111"
	runner, cleanup := newStartedTestRunner(t)
	t.Cleanup(cleanup)
	deployment := testDeployment(1, "revision-1", "")
	controlPlane := runner.controlPlane.(*fakeControlPlane)
	bundle := testRevisionBundle(deployment, appdeploy.KindChatflow)
	bundle.FilePolicy = &appdeploy.FilePolicy{
		Enabled:           true,
		ImageNumberLimits: 3,
		AllowedTypes:      []string{"custom"},
		AllowedExtensions: []string{".zip"},
	}
	controlPlane.bundles[deployment.Serving.RevisionID] = bundle
	controlPlane.beginRunContext = &enterpriseclient.RunFileContext{
		Grant: "grant-token",
		Files: []enterpriseclient.RunFile{{
			ID:        uploadID,
			Kind:      enterpriseclient.RunFileKindUpload,
			Extension: ".exe",
			MIMEType:  "application/octet-stream",
		}},
	}
	seedDeploymentState(t, runner, deploymentStateFromControlPlane(deployment))
	require.NoError(t, runner.loadRevisions(t.Context(), []revisionLoad{
		testRevisionLoad(deployment, deployment.Serving.RevisionID, false),
	}))
	request := testServiceAPIWorkflowRunRequest()
	request.Chat = &ChatRequest{Query: "hello"}
	request.Files = []any{testRunFile(uploadID, "custom", localFileTransfer)}

	session, err := runner.RunWorkflow(t.Context(), testWorkflowTarget(deployment), request)

	require.Nil(t, session)
	requireRunError(t, err, RunFailureInvalidRequest)
	require.EqualError(t, err, "file extension is not allowed")
	require.Len(t, controlPlane.beginRuns, 1)
	require.Zero(t, runner.registry.TotalInflight(), "the lease is released before the error returns")
	require.Eventually(t, func() bool {
		return len(controlPlane.commitChatTurnsSnapshot()) == 1
	}, 2*time.Second, 10*time.Millisecond, "the message BeginRun opened is never closed")
	commits := controlPlane.commitChatTurnsSnapshot()
	require.Len(t, commits, 1)
	require.Equal(t, testMessageID, commits[0].MessageID)
	require.Equal(t, enterpriseclient.ChatTurnStatusError, commits[0].Status)
	require.Equal(t, "file extension is not allowed", commits[0].Error)
}

func TestCommitChatTurnRetriesTransientFailuresUntilItLands(t *testing.T) {
	controlPlane := newFakeControlPlane()
	controlPlane.commitChatErrs = []error{transientCommitError(), transientCommitError()}
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	slept := stubChatCommitSleep(runner)
	outcome := chatSuccessOutcome()

	require.NoError(t, runner.commitChatTurn(context.Background(), testChatAdmittedRun(), outcome))

	require.Len(t, controlPlane.commitChatTurnsSnapshot(), 3)
	require.Equal(t, []time.Duration{chatCommitInitialBackoff, 2 * chatCommitInitialBackoff}, *slept,
		"each retry waits longer than the one before it")
	terminal, err := newRunTerminal(outcome, testChatAdmittedRun(), nil, nil)
	require.NoError(t, err)
	require.Nil(t, terminal.Failure)
}

func TestCommitChatTurnFailsTheTurnOnceTheRetryBudgetRunsOut(t *testing.T) {
	controlPlane := newFakeControlPlane()
	controlPlane.commitChatErr = transientCommitError()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	slept := stubChatCommitSleep(runner)
	outcome := chatSuccessOutcome()

	commitErr := runner.commitChatTurn(context.Background(), testChatAdmittedRun(), outcome)

	require.Error(t, commitErr)
	require.Equal(t, []time.Duration{
		500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second,
		5 * time.Second, 5 * time.Second, 5 * time.Second, 5 * time.Second,
	}, *slept, "the backoff doubles up to its cap and stops inside the budget")
	var waited time.Duration
	for _, backoff := range *slept {
		waited += backoff
	}
	require.LessOrEqual(t, waited, chatCommitBudget)
	require.Len(t, controlPlane.commitChatTurnsSnapshot(), len(*slept)+1)

	terminal, err := newRunTerminal(outcome, testChatAdmittedRun(), commitErr, json.RawMessage(`{"event":"message_end"}`))
	require.NoError(t, err)
	require.NotNil(t, terminal.Failure)
	require.Equal(t, RunFailureChatTurnNotPersisted, terminal.Failure.Code)
	require.Equal(t, DifyInternalErrorMessage, terminal.Failure.Message)
	require.Nil(t, terminal.Payload, "an answer no conversation kept is not delivered as one")
	require.Nil(t, terminal.Preceding, "message_end would claim the answer was saved")
}

func TestCommitChatTurnDoesNotRetryARejectionTheControlPlaneDecided(t *testing.T) {
	controlPlane := newFakeControlPlane()
	controlPlane.commitChatErr = status.Error(codes.NotFound, "message is gone")
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	slept := stubChatCommitSleep(runner)
	outcome := chatSuccessOutcome()

	commitErr := runner.commitChatTurn(context.Background(), testChatAdmittedRun(), outcome)

	require.Error(t, commitErr)
	require.Len(t, controlPlane.commitChatTurnsSnapshot(), 1)
	require.Empty(t, *slept)
	terminal, err := newRunTerminal(outcome, testChatAdmittedRun(), commitErr, nil)
	require.NoError(t, err)
	require.Equal(t, RunFailureChatTurnNotPersisted, terminal.Failure.Code)
}

func TestCommitChatTurnLeavesAWorkflowRunAlone(t *testing.T) {
	controlPlane := newFakeControlPlane()
	controlPlane.commitChatErr = transientCommitError()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), controlPlane)
	require.NoError(t, err)
	record := testChatAdmittedRun()
	record.chat = nil

	require.NoError(t, runner.commitChatTurn(context.Background(), record, chatSuccessOutcome()))
	require.Empty(t, controlPlane.commitChatTurnsSnapshot())
}

func chatSuccessOutcome() *worker.Outcome {
	return &worker.Outcome{Result: worker.Result{
		Data: WorkflowRunData{Status: WorkflowStatusSucceeded, Outputs: map[string]any{"answer": "hello"}},
	}}
}

func transientCommitError() error {
	return status.Error(codes.Unavailable, "control plane is down")
}

func stubChatCommitSleep(runner *Runner) *[]time.Duration {
	slept := make([]time.Duration, 0)
	runner.chatCommitSleep = func(backoff time.Duration) { slept = append(slept, backoff) }
	return &slept
}

func TestChatBlockingPayloadReplacesTheWorkflowBody(t *testing.T) {
	record := testChatAdmittedRun()
	outcome := &worker.Outcome{Result: worker.Result{
		WorkflowRunID: "run-1",
		Data: WorkflowRunData{
			Status: WorkflowStatusSucceeded, Outputs: map[string]any{"answer": "hello"}, CreatedAt: 1723,
		},
		Chat:          &worker.ChatOutcome{Metadata: map[string]any{"usage": map[string]any{"total_tokens": float64(9)}}},
		PublicPayload: json.RawMessage(`{"event":"workflow_finished"}`),
	}}

	terminal, err := newRunTerminal(outcome, record, nil, nil)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(terminal.Payload, &got))
	require.Equal(t, map[string]any{
		"event":           "message",
		"task_id":         "task-1",
		"id":              testMessageID,
		"message_id":      testMessageID,
		"conversation_id": testConversationID,
		"mode":            "advanced-chat",
		"answer":          "hello",
		"metadata":        map[string]any{"usage": map[string]any{"total_tokens": float64(9)}},
		"created_at":      float64(1723),
	}, got)
}

func TestFailedChatBlockingRunReturnsAnError(t *testing.T) {
	failure := "model credentials are invalid"
	outcome := &worker.Outcome{Result: worker.Result{
		WorkflowRunID: "run-1",
		Data:          WorkflowRunData{Status: WorkflowStatusFailed, Error: &failure},
		PublicPayload: json.RawMessage(`{"data":{"status":"failed"}}`),
	}}
	for _, mode := range []string{ResponseModeBlocking, ResponseModeStreaming} {
		t.Run(mode, func(t *testing.T) {
			record := testChatAdmittedRun()
			record.req.ResponseMode = mode
			terminal, err := newRunTerminal(outcome, record, nil, nil)
			require.NoError(t, err)
			if mode == ResponseModeStreaming {
				require.Nil(t, terminal.Failure)
				require.Equal(t, outcome.Result.PublicPayload, terminal.Payload)
				return
			}
			require.NotNil(t, terminal.Failure)
			require.Equal(t, RunFailureCode("invalid_param"), terminal.Failure.Code)
			require.Equal(t, "Run failed: model credentials are invalid", terminal.Failure.Message)
			require.Empty(t, terminal.Payload)
			require.Equal(t, WorkflowStatusFailed, outcome.Result.Data.Status)
			require.Equal(t, failure, *outcome.Result.Data.Error)
		})
	}
	record := testChatAdmittedRun()
	record.chat = nil
	terminal, err := newRunTerminal(outcome, record, nil, nil)
	require.NoError(t, err)
	require.Nil(t, terminal.Failure)
	require.Equal(t, outcome.Result.PublicPayload, terminal.Payload)
}

func TestChatBlockingPayloadStripsTheUsageForAWebApp(t *testing.T) {
	record := testChatAdmittedRun()
	record.req.Attribution = testWorkflowRunAttribution(t, runtimeidentity.InvokeFromWebApp, "test-user", runtimeidentity.UserFromEndUser)
	chat := &worker.ChatOutcome{Metadata: map[string]any{"usage": map[string]any{"total_tokens": float64(9)}}}
	outcome := &worker.Outcome{Result: worker.Result{
		Data: WorkflowRunData{Status: WorkflowStatusSucceeded, Outputs: map[string]any{"answer": "hello"}},
		Chat: chat,
	}}

	terminal, err := newRunTerminal(outcome, record, nil, nil)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(terminal.Payload, &got))
	require.Equal(t, map[string]any{}, got["metadata"])
	require.Equal(t, map[string]any{"usage": map[string]any{"total_tokens": float64(9)}}, chat.Metadata,
		"the ledger commit still reads the usage the body no longer reports")
}

func TestChatStreamingKeepsTheWorkersOwnTerminalFrame(t *testing.T) {
	record := testChatAdmittedRun()
	record.req.ResponseMode = ResponseModeStreaming
	outcome := &worker.Outcome{Result: worker.Result{
		Data:          WorkflowRunData{Status: WorkflowStatusSucceeded},
		PublicPayload: json.RawMessage(`{"event":"workflow_finished"}`),
	}}

	terminal, err := newRunTerminal(outcome, record, nil, nil)
	require.NoError(t, err)
	require.JSONEq(t, `{"event":"workflow_finished"}`, string(terminal.Payload))
}

func testChatAdmittedRun() admittedRun {
	req := testServiceAPIWorkflowRunRequest()
	req.Chat = &ChatRequest{Query: "hello"}
	return admittedRun{
		target: WorkflowTarget{DeploymentID: "deployment-1", RevisionID: "revision-1"},
		req:    req,
		chat: &worker.ChatTurn{
			ConversationID: testConversationID,
			MessageID:      testMessageID,
			Query:          "hello",
		},
	}
}

func testRevisionBundle(
	deployment enterpriseclient.DeploymentAssignment,
	kind appdeploy.Kind,
) enterpriseclient.RevisionBundle {
	return enterpriseclient.RevisionBundle{
		TenantID:        deployment.TenantID,
		AppID:           deployment.AppID,
		EnvironmentID:   deployment.EnvironmentID,
		DeploymentID:    deployment.DeploymentID,
		RevisionID:      deployment.Serving.RevisionID,
		SourceVersionID: "77777777-7777-4777-8777-777777777777",
		SourceVersion:   "test-version",
		Kind:            kind,
		DSL:             []byte(testDebugYAML()),
	}
}

func strPtr(value string) *string { return &value }
