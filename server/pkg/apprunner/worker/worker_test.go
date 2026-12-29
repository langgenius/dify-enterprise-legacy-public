package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStaleCompletionsAreIgnored(t *testing.T) {
	pool := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())
	worker := pool.workers[0]
	retired := newWorkerProcess("process-1", newFakeProcess())
	current := newWorkerProcess("process-2", newFakeProcess())
	worker.adopt(current, map[string]struct{}{})

	loadCompleted{handle: retired.handle, revisionID: "ins_1"}.apply(worker)
	require.Empty(t, worker.loadedRevisions,
		"a load the retired process answered says nothing about what the replacement holds")

	runCompleted{handle: retired.handle, job: newQueuedJob("task_stale"), restartReason: "transport"}.apply(worker)
	require.Same(t, current, worker.process,
		"a run that failed on the retired process must not cost the replacement its life")
	require.Equal(t, workerRunning, worker.lifecycle)
}

func TestRetireRecordsRestartReason(t *testing.T) {
	cases := []struct {
		name    string
		trigger func(w *worker, process *workerProcess)
		want    string
	}{
		{
			name: "load failure",
			trigger: func(w *worker, process *workerProcess) {
				loadCompleted{handle: process.handle, revisionID: "ins_1", err: errors.New("broken pipe")}.apply(w)
			},
			want: "load_failed",
		},
		{
			name: "unload failure",
			trigger: func(w *worker, process *workerProcess) {
				unloadCompleted{handle: process.handle, revisionID: "ins_1", err: errors.New("broken pipe")}.apply(w)
			},
			want: "unload_failed",
		},
		{
			name: "run transport failure",
			trigger: func(w *worker, process *workerProcess) {
				runCompleted{handle: process.handle, job: newQueuedJob("task"), restartReason: "transport"}.apply(w)
			},
			want: "transport",
		},
		{
			name: "run cancel grace timeout",
			trigger: func(w *worker, process *workerProcess) {
				runCompleted{handle: process.handle, job: newQueuedJob("task"), restartReason: "cancel_timeout"}.apply(w)
			},
			want: "cancel_timeout",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink := &fakeMetricsSink{}
			pool := newPoolWithFactoryAndMetrics(stubConfig(t, 1), newFakeWorkerFactory(), sink)
			worker := pool.workers[0]
			process := newWorkerProcess("process-1", newFakeProcess())
			worker.adopt(process, map[string]struct{}{"ins_1": {}})

			tc.trigger(worker, process)

			require.Nil(t, worker.process, "the failing path must retire the process")
			require.Equal(t, map[string]int{tc.want: 1}, sink.restartReasons())
		})
	}
}

func TestProcessExitRecordsRestart(t *testing.T) {
	sink := &fakeMetricsSink{}
	mgr := newPoolWithFactoryAndMetrics(stubConfig(t, 1), newFakeWorkerFactory(), sink)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	killWorkerProcess(t, mgr.workers[0], errors.New("python died"))

	require.Eventually(t, func() bool {
		return sink.restartCount("process_exit") == 1
	}, time.Second, time.Millisecond, "a process that dies on its own must count as a restart")
}

func TestRetireWhileShuttingDownRecordsNoRestart(t *testing.T) {
	sink := &fakeMetricsSink{}
	pool := newPoolWithFactoryAndMetrics(stubConfig(t, 1), newFakeWorkerFactory(), sink)
	worker := pool.workers[0]
	worker.adopt(newWorkerProcess("process-1", newFakeProcess()), map[string]struct{}{})
	pool.lifecycle.requestStop()

	worker.retire("process_exit", errors.New("broken pipe"))

	require.Equal(t, workerStopping, worker.observedLifecycle())
	require.Empty(t, sink.restartReasons(), "no replacement follows a shutdown retirement")
}

func TestRepeatedRetireRecordsOneRestart(t *testing.T) {
	sink := &fakeMetricsSink{}
	pool := newPoolWithFactoryAndMetrics(stubConfig(t, 1), newFakeWorkerFactory(), sink)
	worker := pool.workers[0]
	worker.adopt(newWorkerProcess("process-1", newFakeProcess()), map[string]struct{}{})

	worker.retire("process_exit", errors.New("broken pipe"))
	worker.retire("process_exit", errors.New("broken pipe"))

	require.Equal(t, map[string]int{"process_exit": 1}, sink.restartReasons())
}

func TestLoadTimeoutRetiresProcess(t *testing.T) {
	release := make(chan struct{})
	fw := newFakeWorkerFactory()
	fw.prep = func(call int, process *fakeProcess) {
		if call == 1 {
			process.loadRevisionRelease = release
		}
	}
	cfg := stubConfig(t, 1)
	cfg.StartupTimeout = 50 * time.Millisecond
	mgr := newPoolWithFactory(cfg, fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	defer close(release)

	err := loadRevisionOnPool(t, mgr, "ins_1")
	require.Error(t, err)
	require.NotErrorIs(t, err, errLoadRejected, "an unknown result must stay retryable, not condemn the revision")
	require.Equal(t, 1, fw.worker(0).stops(), "a load whose result is unknown must retire the process")

	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && fw.newCount() == 2 &&
			fw.worker(1).residentRevisions()["ins_1"]
	}, 5*time.Second, 10*time.Millisecond, "the replacement replays the revision the timed-out load recorded")
}

func TestSubmitNeverSpawnsProcess(t *testing.T) {
	fw := newFakeWorkerFactory()
	mgr := newPoolWithFactory(stubConfig(t, 1), fw)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	killWorkerProcess(t, mgr.workers[0], errors.New("broken pipe"))
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 0
	}, time.Second, time.Millisecond)

	spawnsBeforeSubmit := fw.newCount()
	for range 3 {
		_, err := mgr.Submit(context.Background(), RunTask{
			MaxExecutionTime: time.Hour,
			TaskID:           "task",
			WorkflowID:       "wf_1",
			RevisionID:       "ins_1",
		})
		require.NoError(t, err)
	}
	require.Equal(t, spawnsBeforeSubmit, fw.newCount(), "a submit must never spawn a process")
	require.Equal(t, 3, len(mgr.queue), "the jobs wait for a worker instead")
}
