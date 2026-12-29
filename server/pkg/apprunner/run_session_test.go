package apprunner

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.uber.org/goleak"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/stretchr/testify/require"
)

type testRun struct {
	session   *RunSession
	source    *testEventSource
	outcomes  chan worker.Outcome
	runCtx    context.Context
	runCancel context.CancelCauseFunc
}

type testEventSource struct {
	events    chan worker.Event
	discarded chan struct{}
	discard   sync.Once
}

func newTestEventSource() *testEventSource {
	return &testEventSource{
		events:    make(chan worker.Event, 4),
		discarded: make(chan struct{}),
	}
}

func (s *testEventSource) next(ctx context.Context) (worker.Event, bool) {
	select {
	case event, ok := <-s.events:
		return event, ok
	case <-s.discarded:
		return worker.Event{}, false
	case <-ctx.Done():
		return worker.Event{}, false
	}
}

func (s *testEventSource) discardEvents() {
	s.discard.Do(func() { close(s.discarded) })
}

// released, when set, is closed as the lease lets the revision go.
type testRunOptions struct {
	mode     string
	chat     *worker.ChatTurn
	released chan struct{}
}

func startTestRun(t *testing.T, runner *Runner, mode string) *testRun {
	t.Helper()
	return startTestRunWith(t, runner, testRunOptions{mode: mode})
}

func startTestRunWith(t *testing.T, runner *Runner, opts testRunOptions) *testRun {
	t.Helper()
	source := newTestEventSource()
	outcomes := make(chan worker.Outcome, 1)
	runCtx, runCancel := context.WithCancelCause(t.Context())
	session := newRunSession(recordTestRunID, runCancel)
	target := WorkflowTarget{DeploymentID: "deployment-x", RevisionID: "revision-x"}
	lease := &runLease{
		registry: runner.registry,
		target:   target,
		taskID:   "task-1",
		run: &activeRun{cancel: func(error) {
			if opts.released != nil {
				close(opts.released)
			}
			runCancel(errRunStopped)
		}},
	}
	req := testRecordRequest(t, runtimeidentity.InvokeFromServiceAPI)
	req.ResponseMode = opts.mode
	_, span := otel.Tracer(tracerScope).Start(context.Background(), "test.run")
	go runner.finalizeRun(runCtx, context.WithoutCancel(runCtx), session, runStream{
		nextEvent:     source.next,
		discardEvents: source.discardEvents,
		outcome:       outcomes,
	}, lease, span, admittedRun{
		target:          target,
		req:             req,
		chat:            opts.chat,
		workflowID:      "wf-1",
		workflowVersion: "test-version",
		startedAt:       time.Now(),
	})
	return &testRun{session: session, source: source, outcomes: outcomes, runCtx: runCtx, runCancel: runCancel}
}

func (r *testRun) succeed(payload string) {
	r.outcomes <- worker.Outcome{Result: worker.Result{
		WorkflowRunID: recordTestRunID,
		Data:          WorkflowRunData{Status: WorkflowStatusSucceeded},
		PublicPayload: json.RawMessage(payload),
	}}
	r.closeWorker()
}

func (r *testRun) closeWorker() {
	close(r.outcomes)
	close(r.source.events)
}

func waitTerminal(t *testing.T, session *RunSession) (RunTerminal, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return session.Wait(ctx)
}

func requireChannelClosed(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	default:
		t.Fatal("channel is open")
	}
}

func TestRunSessionPublishesTerminalOnlyAfterEventsClose(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"index":1}`)}
	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"index":2}`)}
	run.succeed(`{"event":"workflow_finished"}`)

	early, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := run.session.Wait(early)
	require.ErrorIs(t, err, context.DeadlineExceeded, "an undelivered event must hold the terminal back")

	delivered := make([]worker.Event, 0, 2)
	for event := range run.session.Events() {
		delivered = append(delivered, event)
	}
	require.Equal(t, []worker.Event{
		{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"index":1}`)},
		{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"index":2}`)},
	}, delivered)

	terminal, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.Equal(t, `{"event":"workflow_finished"}`, string(terminal.Payload))
	require.Nil(t, terminal.Failure)
}

func TestRunSessionHoldsMessageEndBackForTheTerminal(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRunWith(t, runner, testRunOptions{mode: ResponseModeStreaming, chat: testChatTurn()})

	run.source.events <- worker.Event{Kind: "message", PublicPayload: json.RawMessage(`{"event":"message"}`)}
	run.source.events <- worker.Event{Kind: "message_end", PublicPayload: json.RawMessage(`{"event":"message_end"}`)}
	run.succeed(`{"event":"workflow_finished"}`)

	delivered := make([]worker.Event, 0, 1)
	for event := range run.session.Events() {
		delivered = append(delivered, event)
	}
	require.Equal(t, []worker.Event{
		{Kind: "message", PublicPayload: json.RawMessage(`{"event":"message"}`)},
	}, delivered, "message_end is not delivered before the turn is committed")

	terminal, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.JSONEq(t, `{"event":"message_end"}`, string(terminal.Preceding))
	require.JSONEq(t, `{"event":"workflow_finished"}`, string(terminal.Payload))
	require.Nil(t, terminal.Failure)
}

func TestFinalizeRunCommitsTheChatTurnBeforeItReleasesTheRun(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	controlPlane := runner.controlPlane.(*fakeControlPlane)
	released := make(chan struct{})
	var committedAfterRelease atomic.Bool
	controlPlane.onCommitChatTurn = func() {
		select {
		case <-released:
			committedAfterRelease.Store(true)
		default:
		}
	}
	run := startTestRunWith(t, runner, testRunOptions{
		mode:     ResponseModeStreaming,
		chat:     testChatTurn(),
		released: released,
	})

	run.succeed(`{"event":"workflow_finished"}`)

	_, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.Len(t, controlPlane.commitChatTurnsSnapshot(), 1)
	require.False(t, committedAfterRelease.Load(),
		"the run keeps its revision until the conversation turn is settled")
	requireChannelClosed(t, released)
}

func testChatTurn() *worker.ChatTurn {
	return &worker.ChatTurn{ConversationID: testConversationID, MessageID: testMessageID}
}

func TestRunSessionTerminalIsStableAcrossWaits(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeBlocking)
	run.succeed(`{"event":"workflow_finished"}`)

	first, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	second, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.Equal(t, first, second, "the terminal is decided once")
}

func TestRunSessionBlockingRunDiscardsEvents(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeBlocking)

	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)}
	run.succeed(`{"event":"workflow_finished"}`)

	terminal, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.Equal(t, `{"event":"workflow_finished"}`, string(terminal.Payload))
	_, open := <-run.session.Events()
	require.False(t, open, "a blocking run delivers no events")
	requireChannelClosed(t, run.source.discarded)
}

func TestRunSessionDiscardsEventsAfterCancel(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)}
	run.session.Cancel(errRunStopped)
	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)}
	run.succeed(`{"event":"workflow_finished"}`)

	terminal, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.Equal(t, `{"event":"workflow_finished"}`, string(terminal.Payload))
	require.ErrorIs(t, context.Cause(run.runCtx), errRunStopped)
	requireChannelClosed(t, run.source.discarded)
}

func TestRunSessionContextCancelUnblocksUnreadStream(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)}
	run.runCancel(errRunStopped)
	run.succeed(`{"event":"workflow_finished"}`)

	terminal, err := waitTerminal(t, run.session)
	require.NoError(t, err, "a run cancelled through its context must finalize with no reader")
	require.Equal(t, `{"event":"workflow_finished"}`, string(terminal.Payload))
	requireChannelClosed(t, run.source.discarded)
}

func TestRunSessionCancelIsIdempotent(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.session.Cancel(errRunStopped)
	run.session.Cancel(context.Canceled)
	require.ErrorIs(t, context.Cause(run.runCtx), errRunStopped, "the first cause stands")

	run.succeed(`{}`)
	_, err := waitTerminal(t, run.session)
	require.NoError(t, err)
}

func TestRunSessionWithoutOutcomeReportsNoTerminal(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	exp := installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.closeWorker()

	_, err := waitTerminal(t, run.session)
	require.ErrorIs(t, err, ErrRunNoTerminal)
	status, _ := attrString(t, exp.only(t), "dify.workflow.status")
	require.Equal(t, appdeploy.WorkflowStatusAbandoned, status)
}

func TestRunSessionRecordsRunAfterClientGone(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	exp := installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.session.Cancel(context.Canceled)
	run.source.events <- worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)}
	run.succeed(`{"event":"workflow_finished"}`)

	_, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	status, _ := attrString(t, exp.only(t), "dify.workflow.status")
	require.Equal(t, WorkflowStatusSucceeded, status)
}

func TestRunSessionReportsWorkerFailureAsTerminal(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())
	exp := installMemLogProvider(t)
	runner := newRecordTestRunner(t)
	run := startTestRun(t, runner, ResponseModeStreaming)

	run.outcomes <- worker.Outcome{Error: &worker.TaskError{
		WorkflowRunID: recordTestRunID,
		Error:         worker.TaskFailure{Code: "workflow_execute_failed", Message: "workflow failed"},
	}}
	run.closeWorker()

	terminal, err := waitTerminal(t, run.session)
	require.NoError(t, err)
	require.NotNil(t, terminal.Failure)
	require.Equal(t, RunFailureExecutionFailed, terminal.Failure.Code)
	require.Equal(t, "workflow failed", terminal.Failure.Message)
	status, _ := attrString(t, exp.only(t), "dify.workflow.status")
	require.Equal(t, WorkflowStatusFailed, status)
}
