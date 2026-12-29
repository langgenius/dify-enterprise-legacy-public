package worker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func cancelTestRC() LoadedRevision {
	rc := sampleRC()
	rc.SourceVersionID = "22222222-2222-4222-8222-222222222222"
	return rc
}

func readRemoteFrame(t *testing.T, conn io.Reader) frameEnvelope {
	t.Helper()
	header := make([]byte, ipcFrameHeaderSize)
	_, err := io.ReadFull(conn, header)
	require.NoError(t, err)
	size := binary.BigEndian.Uint32(header)
	payload := make([]byte, size)
	_, err = io.ReadFull(conn, payload)
	require.NoError(t, err)
	var env frameEnvelope
	require.NoError(t, json.Unmarshal(payload, &env))
	return env
}

type runReturn struct {
	result Result
	err    error
}

func TestRunTaskCancelDrainKeepsTheStoppedTerminal(t *testing.T) {
	sink := &fakeMetricsSink{}
	p, remote, _ := newRouterProcess(t)
	p.metrics = sink

	ctx, cancel := context.WithCancel(context.Background())
	events := newEventQueue()
	returned := make(chan runReturn, 1)
	go func() {
		result, err := p.RunTask(ctx, cancelTestRC(), sampleTask(), events)
		returned <- runReturn{result: result, err: err}
	}()

	run := readRemoteFrame(t, remote)
	require.Equal(t, "run_task", run.Type)

	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_event", RequestID: run.RequestID, Data: json.RawMessage(`{"kind":"text_chunk","public_payload":{}}`)})
	cancel()

	cancelFrame := readRemoteFrame(t, remote)
	require.Equal(t, "cancel_task", cancelFrame.Type)
	require.Equal(t, run.RequestID, cancelFrame.RequestID)

	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_event", RequestID: run.RequestID, Data: json.RawMessage(`{"kind":"text_chunk","public_payload":{}}`)})
	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_result", RequestID: run.RequestID, Data: json.RawMessage(`{"public_payload":{"event":"workflow_finished"},"outcome":{"status":"stopped","error":"Workflow execution aborted by user command"},"effective_inputs":{}}`)})

	select {
	case got := <-returned:
		require.NoError(t, got.err, "the worker's terminal outranks the cancellation")
		require.Equal(t, "stopped", got.result.Data.Status)
		require.Equal(t, `{"event":"workflow_finished"}`, string(got.result.PublicPayload))
	case <-time.After(2 * time.Second):
		t.Fatal("RunTask did not return after the stopped terminal")
	}
	require.Equal(t, 1, sink.cancelCount("graceful"))
	require.Equal(t, 0, sink.cancelCount("escalated"))
}

func TestRunTaskDrainedTimeoutStaysATimeout(t *testing.T) {
	p, remote, _ := newRouterProcess(t)
	p.metrics = &fakeMetricsSink{}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	events := newEventQueue()
	runErr := make(chan error, 1)
	go func() {
		_, err := p.RunTask(ctx, cancelTestRC(), sampleTask(), events)
		runErr <- err
	}()

	run := readRemoteFrame(t, remote)
	require.Equal(t, "run_task", run.Type)
	cancelFrame := readRemoteFrame(t, remote)
	require.Equal(t, "cancel_task", cancelFrame.Type)

	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_result", RequestID: run.RequestID, Data: json.RawMessage(`{"public_payload":{},"outcome":{"status":"stopped"},"effective_inputs":{}}`)})

	select {
	case err := <-runErr:
		require.ErrorIs(t, err, context.DeadlineExceeded)
	case <-time.After(2 * time.Second):
		t.Fatal("RunTask did not return after the terminal")
	}
}

func TestRunTaskDrainedTaskErrorStaysCanceled(t *testing.T) {
	p, remote, _ := newRouterProcess(t)
	p.metrics = &fakeMetricsSink{}

	ctx, cancel := context.WithCancel(context.Background())
	events := newEventQueue()
	runErr := make(chan error, 1)
	go func() {
		_, err := p.RunTask(ctx, cancelTestRC(), sampleTask(), events)
		runErr <- err
	}()

	run := readRemoteFrame(t, remote)
	require.Equal(t, "run_task", run.Type)
	cancel()
	cancelFrame := readRemoteFrame(t, remote)
	require.Equal(t, "cancel_task", cancelFrame.Type)

	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_error", RequestID: run.RequestID, Data: json.RawMessage(`{"error":{"code":"workflow_execute_failed","message":"boom"}}`)})

	select {
	case err := <-runErr:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(2 * time.Second):
		t.Fatal("RunTask did not return after the task_error terminal")
	}
}

func TestRunTaskCancelGraceTimeoutEscalates(t *testing.T) {
	sink := &fakeMetricsSink{}
	p, remote, _ := newRouterProcess(t)
	p.metrics = sink
	p.cfg.CancelGrace = 50 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	events := newEventQueue()
	runErr := make(chan error, 1)
	go func() {
		_, err := p.RunTask(ctx, cancelTestRC(), sampleTask(), events)
		runErr <- err
	}()

	run := readRemoteFrame(t, remote)
	require.Equal(t, "run_task", run.Type)
	cancel()

	cancelFrame := readRemoteFrame(t, remote)
	require.Equal(t, "cancel_task", cancelFrame.Type)

	select {
	case err := <-runErr:
		require.ErrorIs(t, err, errCancelGraceTimeout)
	case <-time.After(2 * time.Second):
		t.Fatal("RunTask did not escalate after the grace window")
	}
	require.Equal(t, 1, sink.cancelCount("escalated"))
	require.Equal(t, 0, sink.cancelCount("graceful"))
}

func TestRunTaskCancelGraceIncludesWaitingForCancelWrite(t *testing.T) {
	sink := &fakeMetricsSink{}
	p, remote, _ := newRouterProcess(t)
	p.metrics = sink
	p.cfg.CancelGrace = 50 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	events := newEventQueue()
	runErr := make(chan error, 1)
	go func() {
		_, err := p.RunTask(ctx, cancelTestRC(), sampleTask(), events)
		runErr <- err
	}()

	run := readRemoteFrame(t, remote)
	require.Equal(t, "run_task", run.Type)
	require.NoError(t, p.writeMu.lock(context.Background()))
	t.Cleanup(p.writeMu.unlock)

	startedAt := time.Now()
	cancel()

	select {
	case err := <-runErr:
		require.ErrorIs(t, err, errCancelGraceTimeout)
		require.Less(t, time.Since(startedAt), 500*time.Millisecond)
	case <-time.After(time.Second):
		t.Fatal("RunTask exceeded cancel grace while waiting for the write lock")
	}
	require.Equal(t, 1, sink.cancelCount("escalated"))
	require.Equal(t, 0, sink.cancelCount("graceful"))
}

func TestRestartReasonForRunError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"remote task error", &remoteTaskError{taskError: TaskError{Error: TaskFailure{Code: "workflow_request_error"}}}, ""},
		{"canceled", context.Canceled, ""},
		{"deadline", context.DeadlineExceeded, ""},
		{"cancel grace timeout", errCancelGraceTimeout, "cancel_timeout"},
		{"transport", errors.New("broken pipe"), "transport"},
		{"reader closed", errReaderClosed, "transport"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, restartReasonForRunError(tc.err))
		})
	}
}

func TestCancelGraceTimeoutKeepsDeadlineClassification(t *testing.T) {
	timeoutErr := fmt.Errorf("%w: %w", errCancelGraceTimeout, context.DeadlineExceeded)
	cancelErr := fmt.Errorf("%w: %w", errCancelGraceTimeout, context.Canceled)

	require.Equal(t, "request_timeout", taskErrorCode(timeoutErr))
	require.Equal(t, "request_canceled", taskErrorCode(cancelErr))
	require.Equal(t, "request_timeout", taskErrorFromRunError(RunTask{MaxExecutionTime: time.Hour}, timeoutErr).Error.Code)
	require.Equal(t, "request_canceled", taskErrorFromRunError(RunTask{MaxExecutionTime: time.Hour}, cancelErr).Error.Code)
	require.Equal(t, "cancel_timeout", restartReasonForRunError(timeoutErr))
	require.Equal(t, "cancel_timeout", restartReasonForRunError(cancelErr))
}

func TestTaskErrorFromRunError(t *testing.T) {
	remoteErr := &remoteTaskError{taskError: TaskError{
		WorkflowRunID: "run-1",
		Error:         TaskFailure{Code: "workflow_request_error", Message: "boom from remote"},
	}}
	cases := []struct {
		name        string
		err         error
		wantCode    string
		wantMessage string
	}{
		{"remote task error passes through verbatim", remoteErr, "workflow_request_error", "boom from remote"},
		{"deadline exceeded maps to request_timeout", context.DeadlineExceeded, "request_timeout", "request timed out"},
		{"canceled maps to request_canceled", context.Canceled, "request_canceled", "request canceled"},
		{"transport error hides the raw message", errors.New("read ipc frame header: EOF"), "workflow_request_error", "workflow request failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := taskErrorFromRunError(RunTask{MaxExecutionTime: time.Hour}, tc.err)
			require.Equal(t, tc.wantCode, got.Error.Code)
			require.Equal(t, tc.wantMessage, got.Error.Message)
		})
	}
}

func TestRestartConcurrency(t *testing.T) {
	cases := map[int]int{
		1:  1,
		2:  1,
		3:  1,
		4:  2,
		8:  2,
		16: 2,
	}
	for poolSize, want := range cases {
		require.Equalf(t, want, restartConcurrency(poolSize), "pool size %d", poolSize)
	}
}

func TestPoolEscalatesCancelTimeout(t *testing.T) {
	sink := &fakeMetricsSink{}
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = errCancelGraceTimeout
		}
	}
	mgr := newPoolWithFactoryAndMetrics(stubConfig(t, 1), fw, sink)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_escalate", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	require.NotNil(t, (<-exec.Outcome).Error)

	requireProcessRetired(t, mgr)
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, 2, fw.newCount(), "grace timeout must restart the worker once")
	require.Equal(t, 1, fw.worker(0).stops(), "the escalated worker is stopped")
	require.Equal(t, 1, sink.restartCount("cancel_timeout"))
}

func TestPoolRestartSemaphoreCaps(t *testing.T) {
	const poolSize = 8
	fw := newFakeWorkerFactory()

	var mu sync.Mutex
	inFlight, maxInFlight := 0, 0
	gate := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(gate) }) }
	defer release()
	fw.onNew = func(call int) {
		if call <= poolSize {
			return
		}
		mu.Lock()
		inFlight++
		if inFlight > maxInFlight {
			maxInFlight = inFlight
		}
		mu.Unlock()
		<-gate
		mu.Lock()
		inFlight--
		mu.Unlock()
	}

	mgr := newPoolWithFactory(stubConfig(t, poolSize), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	for _, worker := range mgr.workers {
		killWorkerProcess(t, worker, errors.New("broken pipe"))
	}

	limit := restartConcurrency(poolSize)
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return inFlight == limit
	}, 5*time.Second, time.Millisecond, "the restart cap must admit exactly its limit before any of them finishes")

	release()

	mu.Lock()
	defer mu.Unlock()
	require.LessOrEqual(t, maxInFlight, limit, "restart concurrency must not exceed the semaphore cap")
}

func TestPoolLoadNotBlockedByRun(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		w.runTaskEntered = entered
		w.runTaskRelease = release
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	defer close(release)
	loadStubRevision(t, mgr, "ins_run")

	_, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_block", WorkflowID: "wf_1", RevisionID: "ins_run"})
	require.NoError(t, err)

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("run never started")
	}

	loadDone := make(chan error, 1)
	go func() {
		dslPath := filepath.Join(t.TempDir(), "main.yaml")
		_ = os.WriteFile(dslPath, []byte("app:\n  name: stub-app\ndependencies: []\nworkflow:\n  graph:\n    nodes:\n      - data:\n          type: start\n"), 0o644)
		loadDone <- mgr.LoadRevision(context.Background(), LoadedRevision{
			RevisionID:      "ins_other",
			SourceVersionID: "wf_other",
			DeploymentID:    "rel_2",
			DSLPath:         dslPath,
		})
	}()

	select {
	case err := <-loadDone:
		require.NoError(t, err, "load must complete while a run holds taskMu")
	case <-time.After(2 * time.Second):
		t.Fatal("LoadRevision blocked behind an in-flight run")
	}
}
