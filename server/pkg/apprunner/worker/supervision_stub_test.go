package worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const idleDeathPythonWorkerScript = `
import argparse
import json
import os
import socket
import struct
import time


def recv_frame(conn):
    header = conn.recv(4)
    if not header:
        raise EOFError("socket closed")
    size = struct.unpack(">I", header)[0]
    payload = b""
    while len(payload) < size:
        chunk = conn.recv(size - len(payload))
        if not chunk:
            raise EOFError("socket closed")
        payload += chunk
    return json.loads(payload.decode("utf-8"))


def send_frame(conn, frame):
    payload = json.dumps(frame, separators=(",", ":")).encode("utf-8")
    conn.sendall(struct.pack(">I", len(payload)) + payload)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--socket", required=True)
    parser.add_argument("--worker-id", required=True)
    args = parser.parse_args()

    conn = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
    for _ in range(50):
        try:
            conn.connect(args.socket)
            break
        except OSError:
            time.sleep(0.02)

    msg = recv_frame(conn)
    if msg.get("type") == "ping":
        send_frame(conn, {"type": "pong", "request_id": msg.get("request_id", "")})
    time.sleep(0.15)
    os._exit(0)


if __name__ == "__main__":
    main()
`

func requireProcessRetired(t *testing.T, pool *Pool) {
	t.Helper()
	require.Eventually(t, func() bool {
		return pool.RunningWorkerCount() == 0
	}, 5*time.Second, time.Millisecond, "the worker must retire the process the run failed on")
}

const stubRevisionGeneration int64 = 7

func loadStubRevision(t *testing.T, mgr *Pool, revisionID string) {
	t.Helper()
	dslPath := filepath.Join(t.TempDir(), "main.yaml")
	require.NoError(t, os.WriteFile(dslPath, []byte("app:\n  name: stub-app\ndependencies: []\nworkflow:\n  graph:\n    nodes:\n      - data:\n          type: start\n"), 0o644))
	require.NoError(t, mgr.LoadRevision(context.Background(), LoadedRevision{
		RevisionID:      revisionID,
		SourceVersionID: "wf_loaded",
		DeploymentID:    "rel_1",
		Generation:      stubRevisionGeneration,
		DSLPath:         dslPath,
	}))
}

func TestPoolStartUsesFactory(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 2), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	require.Equal(t, 2, fw.newCount(), "one factory call per worker, no python3 forked")
	require.Equal(t, 2, mgr.RunningWorkerCount())
	require.Equal(t, 0, mgr.FailedWorkerCount())
}

func TestPoolStartPublishesCompleteWorkerPool(t *testing.T) {
	secondWorkerEntered := make(chan struct{})
	secondWorkerRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(secondWorkerRelease) }) }
	defer release()

	fw := newFakeWorkerFactory()
	fw.onNew = func(call int) {
		if call != 2 {
			return
		}
		close(secondWorkerEntered)
		<-secondWorkerRelease
	}
	mgr := newPoolWithFactory(stubConfig(t, 2), fw)
	startDone := make(chan error, 1)
	go func() {
		startDone <- mgr.Start(context.Background())
	}()

	select {
	case <-secondWorkerEntered:
	case <-time.After(time.Second):
		t.Fatal("second worker construction did not start")
	}
	workerCountDuringStart := mgr.WorkerCount()
	release()

	select {
	case err := <-startDone:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("manager start did not complete")
	}
	defer mgr.Stop()

	require.Zero(t, workerCountDuringStart)
	require.Equal(t, 2, mgr.WorkerCount())
}

func TestPoolStopBeforeStartPreventsStartup(t *testing.T) {
	factory := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)

	require.NoError(t, mgr.StopContext(context.Background()))
	require.ErrorIs(t, mgr.Start(context.Background()), errPoolStopped)
	require.Zero(t, factory.newCount())
}

func TestPoolStopDuringStartRollsBackUnpublishedWorkers(t *testing.T) {
	secondWorkerEntered := make(chan struct{})
	secondWorkerRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(secondWorkerRelease) }) }
	t.Cleanup(release)

	factory := newFakeWorkerFactory()
	factory.onNew = func(call int) {
		if call != 2 {
			return
		}
		close(secondWorkerEntered)
		<-secondWorkerRelease
	}
	mgr := newPoolWithFactory(stubConfig(t, 2), factory)

	startErrCh := make(chan error, 1)
	go func() {
		startErrCh <- mgr.Start(context.Background())
	}()
	select {
	case <-secondWorkerEntered:
	case <-time.After(time.Second):
		t.Fatal("second worker construction did not start")
	}

	stopErrCh := make(chan error, 1)
	go func() {
		stopErrCh <- mgr.StopContext(context.Background())
	}()
	require.Eventually(t, mgr.lifecycle.shuttingDown, time.Second, time.Millisecond)
	require.Zero(t, mgr.WorkerCount(), "a partial worker pool must not be published")
	release()

	require.ErrorIs(t, <-startErrCh, errPoolStopped)
	require.NoError(t, <-stopErrCh)
	require.Zero(t, mgr.WorkerCount())
	require.Equal(t, 1, factory.worker(0).stops())
	require.Equal(t, 1, factory.worker(1).stops())
}

func TestPoolStartContextCancellationDuringStartRollsBackWorker(t *testing.T) {
	workerEntered := make(chan struct{})
	workerRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(workerRelease) }) }
	t.Cleanup(release)

	factory := newFakeWorkerFactory()
	factory.onNew = func(int) {
		close(workerEntered)
		<-workerRelease
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)
	startCtx, cancelStart := context.WithCancel(context.Background())

	startErrCh := make(chan error, 1)
	go func() {
		startErrCh <- mgr.Start(startCtx)
	}()
	select {
	case <-workerEntered:
	case <-time.After(time.Second):
		t.Fatal("worker construction did not start")
	}

	cancelStart()
	require.Eventually(t, mgr.lifecycle.shuttingDown, time.Second, time.Millisecond)
	release()

	require.ErrorIs(t, <-startErrCh, context.Canceled)
	require.NoError(t, mgr.StopContext(context.Background()))
	require.Zero(t, mgr.WorkerCount())
	require.Equal(t, 1, factory.worker(0).stops())
}

func TestPoolStartFailureRollsBackCreatedWorkers(t *testing.T) {
	factory := newFakeWorkerFactory()
	factory.newErrByCall[2] = errors.New("worker startup failed")
	mgr := newPoolWithFactory(stubConfig(t, 2), factory)

	err := mgr.Start(context.Background())
	require.EqualError(t, err, "worker startup failed")
	require.NoError(t, mgr.StopContext(context.Background()))
	require.Zero(t, mgr.WorkerCount())
	require.Equal(t, 1, factory.worker(0).stops())

	require.Equal(t, err, mgr.Start(context.Background()))
}

func TestPoolStopContextTimeoutDoesNotOwnShutdown(t *testing.T) {
	workerEntered := make(chan struct{})
	workerRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(workerRelease) }) }
	t.Cleanup(release)

	factory := newFakeWorkerFactory()
	factory.onNew = func(int) {
		close(workerEntered)
		<-workerRelease
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)

	startErrCh := make(chan error, 1)
	go func() {
		startErrCh <- mgr.Start(context.Background())
	}()
	select {
	case <-workerEntered:
	case <-time.After(time.Second):
		t.Fatal("worker construction did not start")
	}

	stopCtx, cancelStop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancelStop()
	require.ErrorIs(t, mgr.StopContext(stopCtx), context.DeadlineExceeded)

	release()
	require.ErrorIs(t, <-startErrCh, errPoolStopped)
	require.NoError(t, mgr.StopContext(context.Background()))
	require.Equal(t, 1, factory.worker(0).stops())
}

func TestPoolRestartsWorkerAfterCrash_Stub(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = errors.New("broken pipe")
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour,
		TaskID:     "task_crash",
		WorkflowID: "wf_1",
		RevisionID: "ins_1",
	})
	require.NoError(t, err)
	select {
	case outcome := <-exec.Outcome:
		taskErr := outcome.Error
		require.NotNil(t, taskErr)
		require.NotEmpty(t, taskErr.Error.Code)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for transport error")
	}

	requireProcessRetired(t, mgr)
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, 2, fw.newCount(), "exactly one restart after the crash")
	require.Equal(t, 1, fw.worker(0).stops(), "the dead worker is stopped once")
}

func TestStaleRunFailureDoesNotRetireReplacement(t *testing.T) {
	runEntered := make(chan struct{})
	runRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(runRelease) }) }
	defer release()

	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = errors.New("broken pipe")
			w.runTaskEntered = runEntered
			w.runTaskRelease = runRelease
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	worker := mgr.workers[0]
	exec, err := mgr.Submit(context.Background(), RunTask{
		MaxExecutionTime: time.Hour,
		TaskID:           "task_crash",
		WorkflowID:       "wf_1",
		RevisionID:       "ins_1",
	})
	require.NoError(t, err)

	select {
	case <-runEntered:
	case <-time.After(time.Second):
		t.Fatal("run did not reach the failed worker")
	}
	failedProcess := killWorkerProcess(t, worker, errors.New("reader exited"))
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && fw.newCount() == 2
	}, 5*time.Second, 10*time.Millisecond)
	recovered := workerProcessOf(t, worker)
	require.NotSame(t, failedProcess, recovered)

	release()
	select {
	case outcome := <-exec.Outcome:
		taskErr := outcome.Error
		require.NotNil(t, taskErr)
		require.NotEmpty(t, taskErr.Error.Code)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for transport error")
	}

	require.Same(t, recovered, workerProcessOf(t, worker))
	require.Equal(t, 2, fw.newCount())
	require.Zero(t, fw.worker(1).stops())
}

func TestLocalSendFailureDoesNotRestartWorker_Stub(t *testing.T) {
	runErr := oversizeRunTaskError(t)
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = runErr
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_big", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case outcome := <-exec.Outcome:
		require.NotNil(t, outcome.Error)
		require.Equal(t, "request_too_large", outcome.Error.Error.Code)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for the oversize error")
	}

	require.Equal(t, 0, fw.worker(0).stops(), "a local frame failure must not stop the worker")
	require.Equal(t, 1, fw.newCount(), "a local frame failure must not respawn the worker")
	require.Equal(t, 1, mgr.RunningWorkerCount())
	require.Equal(t, 0, mgr.FailedWorkerCount())
}

func TestReaderExitDisposesDetachedProcess(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	killWorkerProcess(t, mgr.workers[0], errors.New("decode ipc frame: bad json"))

	require.Eventually(t, func() bool {
		return fw.worker(0).stops() == 1
	}, time.Second, time.Millisecond, "whoever detaches the process must dispose it")
	require.Eventually(t, func() bool {
		return fw.newCount() == 2 && mgr.RunningWorkerCount() == 1
	}, 5*time.Second, 10*time.Millisecond)
	require.Equal(t, 1, fw.worker(0).stops(), "the replacement must not stop an already-disposed process")
}

func TestRunFailureReportsWithoutWaitingForRespawn(t *testing.T) {
	spawnRelease := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(spawnRelease) }) }

	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = errors.New("broken pipe")
		}
	}
	fw.onNew = func(call int) {
		if call >= 2 {
			<-spawnRelease
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	defer release()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_crash", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case outcome := <-exec.Outcome:
		require.NotNil(t, outcome.Error)
	case <-time.After(time.Second):
		t.Fatal("the failed run waited on the replacement spawn")
	}

	release()
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 5*time.Second, 10*time.Millisecond, "the supervisor owns the restart")
}

func TestPoolRemoteErrorDoesNotRestart_Stub(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = &remoteTaskError{taskError: TaskError{
				Error: TaskFailure{Code: "workflow_request_error", Message: "boom"},
			}}
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_remote", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case outcome := <-exec.Outcome:
		taskErr := outcome.Error
		require.NotNil(t, taskErr)
		require.Equal(t, "workflow_request_error", taskErr.Error.Code)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for remote error")
	}

	require.Equal(t, 1, fw.newCount(), "remote error must not trigger a restart")
	require.Equal(t, 0, fw.worker(0).stops(), "remote error must not stop the worker")
	require.Equal(t, 1, mgr.RunningWorkerCount())
	require.Equal(t, 0, mgr.FailedWorkerCount())
}

func TestReplayFailureEvictsRevisionAndRecoversWorker(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		switch call {
		case 1:
			w.runTaskErr = errors.New("broken pipe")
		case 2:
			w.loadRevisionErrByID["ins_1"] = fmt.Errorf("%w: bad dsl", errLoadRejected)
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")
	loadStubRevision(t, mgr, "ins_2")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_crash", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	require.NotNil(t, (<-exec.Outcome).Error)

	requireProcessRetired(t, mgr)
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 5*time.Second, 10*time.Millisecond, "worker must recover despite the poison revision")
	rejections := mgr.DrainRevisionRejections()
	require.Len(t, rejections, 1)
	require.Equal(t, "ins_1", rejections[0].RevisionID)
	require.Equal(t, stubRevisionGeneration, rejections[0].Generation,
		"the controller can only fence the failure if it knows which generation produced it")
	require.True(t, fw.worker(1).residentRevisions()["ins_2"], "surviving revision must be replayed")

	exec, err = mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_evicted", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	outcome := <-exec.Outcome
	require.NotNil(t, outcome.Error)
	require.Equal(t, "revision_not_loaded", outcome.Error.Error.Code)

	exec, err = mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_survivor", WorkflowID: "wf_1", RevisionID: "ins_2"})
	require.NoError(t, err)
	outcome = <-exec.Outcome
	require.Nil(t, outcome.Error, "surviving revision must keep serving")
}

func TestRevisionRejectionReportingNeverBlocksThePool(t *testing.T) {
	const condemned = 200
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call != 2 {
			return
		}
		for i := range condemned {
			w.loadRevisionErrByID[fmt.Sprintf("ins_%d", i)] = fmt.Errorf("%w: bad dsl", errLoadRejected)
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	for i := range condemned {
		loadStubRevision(t, mgr, fmt.Sprintf("ins_%d", i))
	}

	killWorkerProcess(t, mgr.workers[0], errors.New("broken pipe"))
	requireProcessRetired(t, mgr)
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1
	}, 5*time.Second, 10*time.Millisecond, "the worker recovers without waiting on a rejection consumer")

	dslPath := writeTestDSL(t)
	loadDone := make(chan error, 1)
	go func() {
		loadDone <- mgr.LoadRevision(context.Background(), LoadedRevision{
			RevisionID:      "ins_fresh",
			SourceVersionID: "wf_loaded",
			DeploymentID:    "rel_1",
			DSLPath:         dslPath,
		})
	}()
	select {
	case err := <-loadDone:
		require.NoError(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("unread rejections held the worker up")
	}

	rejections := mgr.DrainRevisionRejections()
	require.Len(t, rejections, condemned, "every rejection survives an absent consumer")
	mgr.reportRevisionRejection(rejections[0])
	mgr.reportRevisionRejection(rejections[0])
	require.Len(t, mgr.DrainRevisionRejections(), 1, "repeated reports of one revision generation coalesce")
}

func TestDirectLoadRejectionEntersTheStoreWithItsGeneration(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.loadRevisionErrByID["ins_1"] = fmt.Errorf("%w: bad dsl", errLoadRejected)
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	err := mgr.LoadRevision(context.Background(), LoadedRevision{
		RevisionID:      "ins_1",
		SourceVersionID: "wf_loaded",
		DeploymentID:    "rel_1",
		Generation:      stubRevisionGeneration,
		DSLPath:         writeTestDSL(t),
	})
	require.ErrorIs(t, err, errLoadRejected)

	rejections := mgr.DrainRevisionRejections()
	require.Len(t, rejections, 1, "a rejection answered to its caller still reaches the store")
	require.Equal(t, "ins_1", rejections[0].RevisionID)
	require.Equal(t, "rel_1", rejections[0].DeploymentID)
	require.Equal(t, stubRevisionGeneration, rejections[0].Generation,
		"the controller can only fence the failure if it knows which generation produced it")
	require.ErrorIs(t, rejections[0].Err, errLoadRejected)
}

func TestReplayTransportFailureKeepsRevisionAndBacksOff(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		switch call {
		case 1:
			w.runTaskErr = errors.New("broken pipe")
		case 2:
			w.loadRevisionErr = errors.New("write ipc frame: pipe closed")
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_crash", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	require.NotNil(t, (<-exec.Outcome).Error)

	require.Eventually(t, func() bool {
		return mgr.FailedWorkerCount() == 1
	}, time.Second, 5*time.Millisecond, "transport failure during replay must fail the worker, not the revision")
	require.Eventually(t, func() bool {
		return fw.newCount() >= 2 && fw.worker(1).stops() == 1
	}, 5*time.Second, 10*time.Millisecond, "the proc that failed replay transport must be stopped")

	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 5*time.Second, 10*time.Millisecond, "the restart retry must recover the worker")
	require.Empty(t, mgr.DrainRevisionRejections(), "a transport failure must not condemn the revision")
	require.True(t, fw.worker(2).residentRevisions()["ins_1"], "the intent set must be retained across the failed attempt")
}

func loadRevisionOnPool(t *testing.T, mgr *Pool, revisionID string) error {
	t.Helper()
	return mgr.LoadRevision(context.Background(), LoadedRevision{
		RevisionID:      revisionID,
		SourceVersionID: "wf_loaded",
		DeploymentID:    "rel_1",
		DSLPath:         writeTestDSL(t),
	})
}

func TestLoadRevisionSurvivesOneWorkerTransportFailure(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 2 {
			w.loadRevisionErr = errors.New("write ipc frame: pipe closed")
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 2), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	require.NoError(t, loadRevisionOnPool(t, mgr, "ins_1"),
		"one worker's transport failure must not condemn the revision")
	require.True(t, fw.worker(0).residentRevisions()["ins_1"], "the healthy worker keeps serving")
	require.Empty(t, fw.worker(0).unloadCalls, "a transport failure must not unload the healthy worker")
	require.Equal(t, 1, fw.worker(1).stops(), "the process that failed transport is retired before the load returns")

	require.Eventually(t, func() bool {
		return fw.newCount() == 3 && mgr.RunningWorkerCount() == 2
	}, 5*time.Second, 10*time.Millisecond, "the supervisor must recover the failed worker")
	require.True(t, fw.worker(2).residentRevisions()["ins_1"], "the recovered worker replays the revision")
}

func TestLoadRevisionFailureRetiresProcessBeforeReporting(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.loadRevisionErr = errors.New("write ipc frame: pipe closed")
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	failedProcess := fw.worker(0)
	err := loadRevisionOnPool(t, mgr, "ins_1")
	require.Error(t, err)
	require.Equal(t, 1, failedProcess.stops(), "the failed process is disposed before the load reports")
	require.Nil(t, inspectWorker(t, mgr.workers[0]).process, "the failed process must be detached already")
}

func TestLoadRevisionAllWorkersDownIsTransient(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(_ int, w *fakeProcess) {
		w.loadRevisionErr = errors.New("write ipc frame: pipe closed")
	}
	mgr := newPoolWithFactory(stubConfig(t, 2), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	err := loadRevisionOnPool(t, mgr, "ins_1")
	require.Error(t, err)
	require.NotErrorIs(t, err, errLoadRejected, "a transport failure must stay retryable")
}

func TestLoadRevisionLocalFrameCondemnsWithoutQuarantiningWorker(t *testing.T) {
	loadErr := oversizeLoadRevisionError(t)
	fw := newFakeWorkerFactory()
	fw.prep = func(_ int, w *fakeProcess) {
		w.loadRevisionErr = loadErr
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	err := loadRevisionOnPool(t, mgr, "ins_big")
	require.Error(t, err)
	require.ErrorIs(t, err, errLocalFrame, "an oversize load frame is our fault, not the worker's")
	require.NotErrorIs(t, err, errLoadRejected)

	require.Equal(t, 0, fw.worker(0).stops(), "a local frame failure must not stop a healthy worker")
	require.Equal(t, 1, fw.newCount(), "a local frame failure must not respawn the worker")
	require.Equal(t, 1, mgr.RunningWorkerCount())
	require.Equal(t, 0, mgr.FailedWorkerCount())
	require.Zero(t, mgr.revisionWorkerStats(t, "ins_big").Loaded, "the poison revision must not linger in the replay set")
	require.Contains(t, fw.worker(0).unloadCalls, "ins_big", "a local frame failure condemns the revision, unloading it everywhere")
}

func TestReplayLocalFrameEvictsRevisionAndRecoversWorker(t *testing.T) {
	loadErr := oversizeLoadRevisionError(t)
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = errors.New("broken pipe")
			return
		}
		w.loadRevisionErrByID["ins_1"] = loadErr
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")
	loadStubRevision(t, mgr, "ins_2")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_crash", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	require.NotNil(t, (<-exec.Outcome).Error)

	requireProcessRetired(t, mgr)
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 5*time.Second, 10*time.Millisecond, "worker must recover past the unloadable oversize revision, not crash-loop")
	rejections := mgr.DrainRevisionRejections()
	require.Len(t, rejections, 1, "the oversize revision is condemned on replay")
	require.Equal(t, "ins_1", rejections[0].RevisionID)
	require.True(t, fw.worker(1).residentRevisions()["ins_2"], "the surviving revision must still be replayed")

	exec, err = mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_evicted", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	outcome := <-exec.Outcome
	require.NotNil(t, outcome.Error)
	require.Equal(t, "revision_not_loaded", outcome.Error.Error.Code)

	exec, err = mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_survivor", WorkflowID: "wf_1", RevisionID: "ins_2"})
	require.NoError(t, err)
	require.Nil(t, (<-exec.Outcome).Error, "surviving revision must keep serving")
}

func TestLoadRevisionSingleWorkerTransportIsRetryableAndReplays(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.loadRevisionErr = errors.New("write ipc frame: pipe closed")
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	err := loadRevisionOnPool(t, mgr, "ins_1")
	require.Error(t, err)
	require.NotErrorIs(t, err, errLoadRejected, "a pure transport failure stays retryable")
	require.NotErrorIs(t, err, errLocalFrame)

	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0 &&
			fw.newCount() >= 2 && fw.worker(1).residentRevisions()["ins_1"]
	}, 5*time.Second, 10*time.Millisecond, "the restart replay re-loads the revision without condemning it")
	require.Empty(t, mgr.DrainRevisionRejections(), "a transport failure must never condemn the revision")
}

func TestDownWorkerWithExpiredBackoffDoesNotDrainQueue(t *testing.T) {
	fw := newFakeWorkerFactory()
	for call := 3; call <= 40; call++ {
		fw.newErrByCall[call] = errors.New("python persistently unavailable")
	}
	mgr := newPoolWithFactory(stubConfig(t, 2), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	broken := mgr.workers[1]
	killWorkerProcess(t, broken, errors.New("broken pipe"))

	for i := range 6 {
		exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour,
			TaskID:     fmt.Sprintf("task_%d", i),
			WorkflowID: "wf_1",
			RevisionID: "ins_1",
		})
		require.NoError(t, err)
		select {
		case outcome := <-exec.Outcome:
			require.Nil(t, outcome.Error, "a process-less worker must never fail user jobs, spawning or backing off")
		case <-time.After(time.Second):
			t.Fatal("job was not served while a worker is down")
		}
	}
	require.Zero(t, fw.worker(1).runs(), "the down worker must not have taken any job")
}

func TestExecuteFailsExpiredJobBeforeTouchingWorker(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Millisecond))
	expired := &job{
		ctx:     ctx,
		cancel:  cancel,
		task:    RunTask{MaxExecutionTime: time.Hour, TaskID: "task_expired", WorkflowID: "wf_1", RevisionID: "ins_1"},
		events:  newEventQueue(),
		outcome: make(chan Outcome, 1),
	}
	mgr.execute(0, workerProcessOf(t, mgr.workers[0]), &LoadedRevision{RevisionID: "ins_1"}, expired)

	outcome := <-expired.outcome
	require.NotNil(t, outcome.Error)
	require.Equal(t, "request_timeout", outcome.Error.Error.Code)
	require.Zero(t, fw.worker(0).runs(), "an expired job must never reach the worker")
}

func newQueuedJob(taskID string) *job {
	ctx, cancel := context.WithCancel(context.Background())
	return &job{
		ctx:        ctx,
		cancel:     cancel,
		task:       RunTask{MaxExecutionTime: time.Hour, TaskID: taskID, WorkflowID: "wf_1", RevisionID: "ins_1"},
		events:     newEventQueue(),
		outcome:    make(chan Outcome, 1),
		enqueuedAt: time.Now(),
	}
}

func TestJobsWaitInQueueWhileEveryWorkerIsDown(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.newErrByCall[2] = errors.New("python persistently unavailable")
	cfg := stubConfig(t, 1)
	cfg.QueueSize = 1
	mgr := newPoolWithFactory(cfg, fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	killWorkerProcess(t, mgr.workers[0], errors.New("broken pipe"))
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 0
	}, time.Second, time.Millisecond)

	queued, err := mgr.Submit(context.Background(), RunTask{
		MaxExecutionTime: 300 * time.Millisecond,
		TaskID:           "task_queued",
		WorkflowID:       "wf_1",
		RevisionID:       "ins_1",
	})
	require.NoError(t, err)
	_, err = mgr.Submit(context.Background(), RunTask{
		MaxExecutionTime: 300 * time.Millisecond,
		TaskID:           "task_overflow",
		WorkflowID:       "wf_1",
		RevisionID:       "ins_1",
	})
	require.ErrorIs(t, err, ErrQueueFull, "a full queue refuses the submit instead of failing the queued job")
	require.Equal(t, 1, len(mgr.queue), "a job nobody can serve stays queued")

	select {
	case outcome := <-queued.Outcome:
		require.NotNil(t, outcome.Error)
		require.Equal(t, "request_timeout", outcome.Error.Error.Code,
			"a job that outlives its deadline in the queue is a timeout, not a worker failure")
	case <-time.After(5 * time.Second):
		t.Fatal("the queued job never reached its deadline")
	}
	require.Zero(t, fw.totalRuns(), "an expired job must never reach a python process")
}

func TestBackoffWorkerDoesNotDrainQueue(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 2), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	broken := mgr.workers[1]
	killWorkerProcess(t, broken, errors.New("broken pipe"))

	for i := range 6 {
		exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour,
			TaskID:     fmt.Sprintf("task_%d", i),
			WorkflowID: "wf_1",
			RevisionID: "ins_1",
		})
		require.NoError(t, err)
		select {
		case outcome := <-exec.Outcome:
			require.Nil(t, outcome.Error, "job must be served by the healthy worker, not failed by the backing-off one")
		case <-time.After(time.Second):
			t.Fatal("job was not served while a worker is backing off")
		}
	}
}

func TestUnloadFailureReplacesWorkerProcess(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	fw.worker(0).setUnloadErr(errors.New("unload timed out"))
	mgr.UnloadRevision("ins_1")

	require.Equal(t, 1, fw.worker(0).stops(), "process with resident secrets must be replaced")
	require.Eventually(t, func() bool {
		return fw.newCount() == 2 && mgr.RunningWorkerCount() == 1
	}, 3*time.Second, 10*time.Millisecond)
	require.False(t, fw.worker(1).residentRevisions()["ins_1"], "replacement must not replay the unloaded revision")
}

func TestUnloadFailureRetiresProcessBeforeReturning(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	failedProcess := fw.worker(0)
	failedProcess.setUnloadErr(errors.New("unload timed out"))

	mgr.UnloadRevision("ins_1")

	require.Equal(t, 1, failedProcess.stops(), "the process that failed the purge is disposed before the unload returns")
	require.Nil(t, inspectWorker(t, mgr.workers[0]).process, "the failed process must be detached already")
}

func TestPoolRestartProcessStartFailure_Stub(t *testing.T) {
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		if call == 1 {
			w.runTaskErr = errors.New("broken pipe")
		}
	}
	fw.newErrByCall[2] = errors.New("python not found")

	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_crash", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	require.NotNil(t, (<-exec.Outcome).Error)

	require.Eventually(t, func() bool {
		return mgr.FailedWorkerCount() == 1 && mgr.RunningWorkerCount() == 0 && fw.newCount() == 2
	}, 5*time.Second, 10*time.Millisecond)
}

func TestPoolRetriesFailedWorkerUntilRecovered(t *testing.T) {
	factory := newFakeWorkerFactory()
	factory.newErrByCall[2] = errors.New("fork-server unavailable")
	factory.newErrByCall[3] = errors.New("fork-server still unavailable")
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	killWorkerProcess(t, mgr.workers[0], errors.New("broken pipe"))
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 0
	}, time.Second, time.Millisecond, "the worker must observe its process dying")

	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, 15*time.Second, 10*time.Millisecond)
	require.Equal(t, 4, factory.newCount())
}

func TestPoolStopDuringRestartDoesNotLeakWorker(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})

	fw := newFakeWorkerFactory()
	fw.prep = func(call int, w *fakeProcess) {
		switch call {
		case 1:
			w.runTaskErr = errors.New("broken pipe")
		case 2:
			w.loadRevisionEntered = entered
			w.loadRevisionRelease = release
		}
	}

	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	loadStubRevision(t, mgr, "ins_1")

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "task_crash", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)

	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("restart never entered the reload window")
	}
	require.Equal(t, workerStarting, mgr.workers[0].observedLifecycle(),
		"window invariant: no process installed mid-restart")

	stopReturned := make(chan struct{})
	go func() {
		mgr.Stop()
		close(stopReturned)
	}()

	require.Eventually(t, func() bool {
		return mgr.lifecycle.shuttingDown()
	}, 2*time.Second, time.Millisecond, "StopContext should set stopped before releasing reload")

	close(release)

	select {
	case <-stopReturned:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return after releasing the restart")
	}

	select {
	case outcome := <-exec.Outcome:
		require.NotNil(t, outcome.Error)
	case <-time.After(time.Second):
	}

	restarted := fw.worker(1)
	require.Equal(t, 2, fw.newCount(), "exactly one restart")
	require.Equal(t, 1, restarted.stops(), "the restarted process must be stopped, not leaked")
	require.Equal(t, workerStopped, mgr.workers[0].observedLifecycle(), "no live process may survive Stop")
}

func TestWorkerDetectsIdleDeath(t *testing.T) {
	pythonBin, err := exec.LookPath("python3")
	require.NoError(t, err)

	scriptPath := filepath.Join(t.TempDir(), "idle_death_worker.py")
	require.NoError(t, os.WriteFile(scriptPath, []byte(idleDeathPythonWorkerScript), 0o644))

	mgr := newPoolWithTestPythonProcessFactory(Config{
		WorkerPoolSize: 1,
		QueueSize:      1,
		PythonBin:      pythonBin,
		ScriptPath:     scriptPath,
		StartupTimeout: 3 * time.Second,
		CancelGrace:    time.Second,
		PluginDaemon:   "http://127.0.0.1:5002",
	})
	ctx := t.Context()
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	require.Equal(t, 1, mgr.RunningWorkerCount())

	require.Eventually(t, func() bool {
		return mgr.FailedWorkerCount() == 1 && mgr.RunningWorkerCount() == 0
	}, 2*time.Second, 10*time.Millisecond, "idle death must be discovered without a user request")
}

func TestWorkerTransitionsMaintainConsistentState(t *testing.T) {
	pool := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())
	worker := pool.workers[0]
	process := newWorkerProcess("fake-process-1", newFakeProcess())

	worker.adopt(process, map[string]struct{}{"ins_1": {}})
	require.Same(t, process, worker.process)
	require.Equal(t, workerRunning, worker.observedLifecycle())

	worker.retire("process_exit", errors.New("broken pipe"))
	require.Nil(t, worker.process)
	require.Empty(t, worker.loadedRevisions, "a retired process holds nothing")
	require.Equal(t, workerBackoff, worker.observedLifecycle())
}

func stubConfig(t *testing.T, poolSize int32) Config {
	t.Helper()
	scriptPath := filepath.Join(t.TempDir(), "stub_worker.py")
	require.NoError(t, os.WriteFile(scriptPath, []byte("print('stub')\n"), 0o644))
	return Config{
		WorkerPoolSize: poolSize,
		QueueSize:      4,
		PythonBin:      "python3",
		ScriptPath:     scriptPath,
		StartupTimeout: time.Second,
		CancelGrace:    time.Second,
	}
}
