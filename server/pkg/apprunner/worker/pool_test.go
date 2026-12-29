package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type revisionWorkerStats struct {
	Total        int
	Loaded       int
	WorkerLoaded map[int]bool
}

func (p *Pool) revisionWorkerStats(t *testing.T, revisionID string) revisionWorkerStats {
	t.Helper()
	workers := p.publishedWorkers()
	stats := revisionWorkerStats{
		Total:        len(workers),
		WorkerLoaded: make(map[int]bool, len(workers)),
	}
	for _, worker := range workers {
		_, loaded := inspectWorker(t, worker).desired[revisionID]
		stats.WorkerLoaded[worker.id] = loaded
		if loaded {
			stats.Loaded++
		}
	}
	return stats
}

func TestIPCFrameMarshalUsesGraphonRevisionID(t *testing.T) {
	data, err := json.Marshal(loadRevisionData{RevisionID: "ins_123"})
	require.NoError(t, err)
	raw, err := json.Marshal(frameEnvelope{Type: "load_revision", Data: data})
	require.NoError(t, err)
	payload := string(raw)
	require.Contains(t, payload, `"revision_id":"ins_123"`)
	require.NotContains(t, payload, "runtime_revision_id")
}

func TestLoadRevisionFrameUsesLoadPlan(t *testing.T) {
	data, err := json.Marshal(loadRevisionData{LoadPlan: LoadPlan{}})
	require.NoError(t, err)
	require.Contains(t, string(data), `"load_plan":`)
	require.NotContains(t, string(data), `"workload":`)
}

func TestLoadRevisionFrameCarriesWorkflowTemplates(t *testing.T) {
	data, err := json.Marshal(loadRevisionData{
		WorkflowTemplates: []WorkflowTemplateRef{{
			ID:               "template-1",
			SourceAppID:      "app-1",
			SourceWorkflowID: "workflow-1",
			SourceVersion:    "1.0.0",
			DSLPath:          "/dsl/rev-1/templates/template-1.yaml",
		}},
		WorkflowToolBindings: workflowToolBindingRefs([]appdeploy.WorkflowToolBinding{{ToolNodeID: "tool-1", CalleeTemplateID: "template-1"}}),
	})
	require.NoError(t, err)
	payload := string(data)
	require.Contains(t, payload, `"workflow_templates":[{"id":"template-1","source_app_id":"app-1","source_app_name":"","source_workflow_id":"workflow-1","source_version":"1.0.0","dsl_path":"/dsl/rev-1/templates/template-1.yaml"}]`)
	require.Contains(t, payload, `"workflow_tool_bindings":[{"tool_node_id":"tool-1","callee_template_id":"template-1"}]`)

	empty, err := json.Marshal(loadRevisionData{})
	require.NoError(t, err)
	require.NotContains(t, string(empty), "workflow_templates",
		"a revision that calls no workflow keeps the frame it always had")
}

func TestNewManagerUsesForkedWorkerFactory(t *testing.T) {
	mgr := NewPool(Config{WorkerPoolSize: 1, QueueSize: 1})
	require.IsType(t, forkedWorkerFactory{}, mgr.factory)
	require.NotNil(t, mgr.forkServer)
}

func TestPoolSubmitRequiresWorkflowID(t *testing.T) {
	mgr := newTestPool(t, Config{WorkerPoolSize: 1, QueueSize: 1})
	ctx := t.Context()
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	_, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour, TaskID: "task-1", RevisionID: "deployment-1"})
	require.ErrorContains(t, err, "workflow_id is required")
}

func TestPoolSubmitPythonWorkerTask(t *testing.T) {
	mgr := newTestPool(t, Config{
		WorkerPoolSize: 1,
		QueueSize:      1,
	})
	ctx := t.Context()

	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	dslPath := filepath.Join(t.TempDir(), "main.yaml")
	require.NoError(t, os.WriteFile(dslPath, []byte(`app:
  name: test-app
dependencies:
  - type: marketplace
workflow:
  graph:
    nodes:
      - data:
          type: start
      - data:
          type: llm
`), 0o644))

	require.NoError(t, mgr.LoadRevision(ctx, LoadedRevision{
		RevisionID:      "ins_123",
		SourceVersionID: "wf_loaded",
		DeploymentID:    "rel_123",
		DSLPath:         dslPath,
	}))

	exec, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour,
		TaskID:        "task_123",
		WorkflowRunID: "wr_123",
		WorkflowID:    "wf_123",
		RevisionID:    "ins_123",
		Payload: Payload{
			Inputs: map[string]any{"text": "hello"},
		},
	})
	require.NoError(t, err)

	select {
	case outcome := <-exec.Outcome:
		result := outcome.Result
		require.NotNil(t, result)
		require.Equal(t, "wf_123", result.Data.WorkflowID)
		require.Equal(t, "fake graphon response: hello", result.Data.Outputs["text"])
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for result")
	}
}

func TestPoolStartsWorkersFromConfig(t *testing.T) {
	mgr := newTestPool(t, Config{
		WorkerPoolSize: 3,
		QueueSize:      1,
	})
	ctx := t.Context()

	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()
	require.Len(t, mgr.workers, 3)
}

func TestPoolStartContextOwnsWorkerLoops(t *testing.T) {
	mgr := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	cancel()
	done := make(chan struct{})
	go func() {
		mgr.workerWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker loops did not stop with Start context")
	}
}

func TestPoolRejectsSubmitAfterStartContextCanceled(t *testing.T) {
	mgr := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	cancel()
	<-ctx.Done()
	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins_1", WorkflowID: "wf_1"})
	require.ErrorIs(t, err, errPoolStopped)
	require.Nil(t, exec)
}

func TestPoolStartContextCancellationFailsQueuedJobs(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	factory := newFakeWorkerFactory()
	factory.prep = func(_ int, worker *fakeProcess) {
		worker.runTaskEntered = entered
		worker.runTaskRelease = release
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()
	defer close(release)
	loadStubRevision(t, mgr, "ins_1")

	runCtx := t.Context()
	_, err := mgr.Submit(runCtx, RunTask{MaxExecutionTime: time.Hour, TaskID: "running", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("first job did not start")
	}

	queued, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, TaskID: "queued", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	cancel()

	select {
	case outcome := <-queued.Outcome:
		taskErr := outcome.Error
		require.NotNil(t, taskErr)
		require.Equal(t, "worker_manager_stopped", taskErr.Error.Code)
		require.Equal(t, workerUnavailableMessage, taskErr.Error.Message)
	case <-time.After(time.Second):
		t.Fatal("queued job was not completed when Start context was canceled")
	}
}

func TestPoolTaskTimeoutIncludesQueueWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered := make(chan struct{})
		release := make(chan struct{})
		factory := newFakeWorkerFactory()
		factory.prep = func(_ int, worker *fakeProcess) {
			worker.runTaskEntered = entered
			worker.runTaskRelease = release
		}
		mgr := newPoolWithFactory(stubConfig(t, 1), factory)
		require.NoError(t, mgr.Start(context.Background()))
		defer mgr.Stop()
		loadStubRevision(t, mgr, "ins_1")

		running, err := mgr.Submit(context.Background(), RunTask{
			MaxExecutionTime: 50 * time.Millisecond,
			TaskID:           "running",
			WorkflowID:       "wf_1",
			RevisionID:       "ins_1",
		})
		require.NoError(t, err)
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("first job did not start")
		}

		queued, err := mgr.Submit(context.Background(), RunTask{
			MaxExecutionTime: 50 * time.Millisecond,
			TaskID:           "queued",
			WorkflowID:       "wf_1",
			RevisionID:       "ins_1",
		})
		require.NoError(t, err)
		queuedJob := <-mgr.queue
		<-queuedJob.ctx.Done()
		mgr.queue <- queuedJob
		select {
		case outcome := <-running.Outcome:
			require.NotNil(t, outcome.Error)
		case <-time.After(time.Second):
			t.Fatal("first job did not exhaust its run timeout")
		}
		close(release)

		select {
		case outcome := <-queued.Outcome:
			taskErr := outcome.Error
			require.NotNil(t, taskErr)
			require.Equal(t, "request_timeout", taskErr.Error.Code)
		case <-time.After(time.Second):
			t.Fatal("queued job did not exhaust its run timeout")
		}

		worker := factory.worker(0)
		worker.mu.Lock()
		runTaskCalls := worker.runTaskCalls
		worker.mu.Unlock()
		require.Equal(t, 1, runTaskCalls, "expired queued job must not reach the Python worker")
	})
}

func TestPoolTasksKeepIndependentExecutionTimeouts(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	factory := newFakeWorkerFactory()
	factory.prep = func(_ int, worker *fakeProcess) {
		worker.runTaskEntered = entered
		worker.runTaskRelease = release
	}
	mgr := newPoolWithFactory(stubConfig(t, 1), factory)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()
	loadStubRevision(t, mgr, "ins_1")

	short, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: 50 * time.Millisecond, TaskID: "short", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("short task did not start")
	}

	long, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: 500 * time.Millisecond, TaskID: "long", WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.NoError(t, err)
	select {
	case outcome := <-short.Outcome:
		require.NotNil(t, outcome.Error)
		require.Equal(t, "request_timeout", outcome.Error.Error.Code)
	case <-time.After(time.Second):
		t.Fatal("short task did not exhaust its execution timeout")
	}

	close(release)
	select {
	case outcome := <-long.Outcome:
		require.Nil(t, outcome.Error)
	case <-time.After(time.Second):
		t.Fatal("long task did not retain its own execution timeout")
	}
}

func TestPoolStartContextCancellationConcurrentWithStop(t *testing.T) {
	mgr := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, mgr.Start(ctx))

	var wg sync.WaitGroup
	var stopErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		cancel()
	}()
	go func() {
		defer wg.Done()
		stopErr = mgr.StopContext(context.Background())
	}()
	wg.Wait()
	require.NoError(t, stopErr)

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins_1", WorkflowID: "wf_1"})
	require.ErrorIs(t, err, errPoolStopped)
	require.Nil(t, exec)
}

func TestPoolLoadRevisionReturnsCanceledContext(t *testing.T) {
	mgr := newTestPool(t, Config{
		WorkerPoolSize: 1,
		QueueSize:      1,
	})
	ctx := t.Context()
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	loadCtx, cancelLoad := context.WithCancel(context.Background())
	cancelLoad()
	err := mgr.LoadRevision(loadCtx, LoadedRevision{
		RevisionID: "ins_123",
		DSLPath:    writeTestDSL(t),
	})
	require.ErrorIs(t, err, context.Canceled)
}

func TestPoolLoadRevisionRollsBackPartialLoad(t *testing.T) {
	factory := newFakeWorkerFactory()
	factory.prep = func(call int, worker *fakeProcess) {
		if call == 2 {
			worker.loadRevisionErr = fmt.Errorf("%w: load rejected", errLoadRejected)
		}
	}
	mgr := newPoolWithFactory(stubConfig(t, 2), factory)
	require.NoError(t, mgr.Start(context.Background()))
	defer mgr.Stop()

	err := mgr.LoadRevision(context.Background(), LoadedRevision{
		RevisionID: "ins_partial",
		DSLPath:    writeTestDSL(t),
	})
	require.ErrorContains(t, err, "load rejected")
	require.Zero(t, mgr.revisionWorkerStats(t, "ins_partial").Loaded)
	for i := range 2 {
		require.Empty(t, factory.worker(i).residentRevisions())
	}
}

func TestPoolSubmitAfterStopReturnsError(t *testing.T) {
	mgr := newTestPool(t, Config{
		WorkerPoolSize: 1,
		QueueSize:      1,
	})
	ctx := t.Context()

	require.NoError(t, mgr.Start(ctx))
	mgr.Stop()
	require.NotPanics(t, func() {
		exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "ins_123", WorkflowID: "wf_1"})
		require.ErrorContains(t, err, "worker pool stopped")
		require.Nil(t, exec)
	})
	require.NotPanics(t, func() {
		mgr.Stop()
	})
}

func newBlockedSingleWorkerPool(t *testing.T) (*Pool, chan struct{}) {
	t.Helper()
	cfg := stubConfig(t, 1)
	cfg.QueueSize = 1
	release := make(chan struct{})
	entered := make(chan struct{})
	factory := newFakeWorkerFactory()
	factory.prep = func(_ int, w *fakeProcess) {
		w.runTaskEntered = entered
		w.runTaskRelease = release
	}
	mgr := newPoolWithFactory(cfg, factory)
	require.NoError(t, mgr.Start(context.Background()))
	require.NoError(t, mgr.LoadRevision(context.Background(), LoadedRevision{
		RevisionID: "busy",
		DSLPath:    writeTestDSL(t),
	}))
	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "busy", WorkflowID: "wf_1"})
	require.NoError(t, err)
	require.NotNil(t, exec)
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("worker never entered run task")
	}
	return mgr, release
}

func TestPoolSubmitAgainstFullQueue(t *testing.T) {
	tests := []struct {
		name      string
		ctx       func() context.Context
		wantErrIs error
	}{
		{"context already canceled", func() context.Context {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx
		}, context.Canceled},
		{"context still live", context.Background, ErrQueueFull},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mgr, release := newBlockedSingleWorkerPool(t)
			defer mgr.Stop()
			defer close(release)

			exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "queued", WorkflowID: "wf_1"})
			require.NoError(t, err)
			require.NotNil(t, exec)

			exec, err = mgr.Submit(tc.ctx(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "blocked", WorkflowID: "wf_1"})
			require.ErrorIs(t, err, tc.wantErrIs)
			require.Nil(t, exec)
		})
	}
}

func TestPoolStopDrainsQueuedJobs(t *testing.T) {
	mgr, release := newBlockedSingleWorkerPool(t)

	exec, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, RevisionID: "queued", WorkflowID: "wf_1"})
	require.NoError(t, err)
	require.NotNil(t, exec)

	stopErrCh := make(chan error, 1)
	go func() {
		stopErrCh <- mgr.StopContext(context.Background())
	}()
	require.Eventually(t, mgr.lifecycle.shuttingDown, time.Second, time.Millisecond)
	close(release)

	select {
	case outcome := <-exec.Outcome:
		taskErr := outcome.Error
		require.NotNil(t, taskErr)
		require.Equal(t, "worker_manager_stopped", taskErr.Error.Code)
		require.Equal(t, workerUnavailableMessage, taskErr.Error.Message)
	case <-time.After(2 * time.Second):
		t.Fatal("queued job was not completed during stop")
	}
	_, open := exec.NextEvent(t.Context())
	require.False(t, open, "a stopped stream closes its events channel")
	require.NoError(t, <-stopErrCh)
}

func TestPoolSubmitDuringStopEitherRejectsOrTerminatesStream(t *testing.T) {
	const submitters = 4
	const submitsEach = 50
	mgr := newPoolWithFactory(stubConfig(t, 2), newFakeWorkerFactory())
	require.NoError(t, mgr.Start(context.Background()))

	type submitResult struct {
		stream *RunStream
		err    error
	}
	results := make(chan submitResult, submitters*submitsEach)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for submitter := range submitters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := range submitsEach {
				stream, err := mgr.Submit(context.Background(), RunTask{
					MaxExecutionTime: time.Hour,
					TaskID:           fmt.Sprintf("task-%d-%d", submitter, i),
					WorkflowID:       "wf_1",
					RevisionID:       "unloaded",
				})
				results <- submitResult{stream: stream, err: err}
			}
		}()
	}
	stopped := make(chan error, 1)
	close(start)
	go func() { stopped <- mgr.StopContext(context.Background()) }()
	wg.Wait()
	require.NoError(t, <-stopped)
	close(results)

	for result := range results {
		if result.err != nil {
			require.Nil(t, result.stream, "a rejected submit must not also hand out a stream")
			continue
		}
		require.NotNil(t, result.stream, "an accepted submit must hand out a stream")
		for {
			if _, ok := result.stream.NextEvent(t.Context()); !ok {
				break
			}
		}
		_, ok := <-result.stream.Outcome
		require.True(t, ok, "an accepted stream must always reach a terminal outcome")
	}
}

func TestPoolRestartsWorkerAfterCrash(t *testing.T) {
	mgr := newTestPool(t, Config{
		WorkerPoolSize: 1,
		QueueSize:      2,
	})
	ctx := t.Context()
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	dslPath := writeTestDSL(t)
	require.NoError(t, mgr.LoadRevision(ctx, LoadedRevision{
		RevisionID:      "ins_123",
		SourceVersionID: "wf_loaded",
		DeploymentID:    "rel_123",
		DSLPath:         dslPath,
	}))

	crashExec, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour,
		TaskID:        "task_crash",
		WorkflowRunID: "wr_crash",
		WorkflowID:    "wf_123",
		RevisionID:    "ins_123",
		Payload:       Payload{Inputs: map[string]any{"crash": true}},
	})
	require.NoError(t, err)
	taskErr := awaitOutcome(t, crashExec, "crash error").Error
	require.NotNil(t, taskErr)
	require.NotEmpty(t, taskErr.Error.Message)

	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, outcomeWait, 20*time.Millisecond)

	exec, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour,
		TaskID:        "task_after_crash",
		WorkflowRunID: "wr_after_crash",
		WorkflowID:    "wf_123",
		RevisionID:    "ins_123",
		Payload:       Payload{Inputs: map[string]any{"text": "after"}},
	})
	require.NoError(t, err)
	result := awaitOutcome(t, exec, "result after restart").Result
	require.NotNil(t, result)
	require.Equal(t, "fake graphon response: after", result.Data.Outputs["text"])
}

func TestPoolEvictsRevisionAfterRestartReloadFailure(t *testing.T) {
	mgr := newTestPool(t, Config{
		WorkerPoolSize: 1,
		QueueSize:      2,
	})
	ctx := t.Context()
	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	dslPath := writeTestDSL(t)
	require.NoError(t, mgr.LoadRevision(ctx, LoadedRevision{
		RevisionID:      "ins_123",
		SourceVersionID: "wf_loaded",
		DeploymentID:    "rel_123",
		DSLPath:         dslPath,
	}))
	require.NoError(t, os.Remove(dslPath))

	crashExec, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour,
		TaskID:        "task_crash",
		WorkflowRunID: "wr_crash",
		WorkflowID:    "wf_123",
		RevisionID:    "ins_123",
		Payload:       Payload{Inputs: map[string]any{"crash": true}},
	})
	require.NoError(t, err)
	require.NotNil(t, awaitOutcome(t, crashExec, "crash error").Error)
	require.Eventually(t, func() bool {
		return mgr.RunningWorkerCount() == 1 && mgr.FailedWorkerCount() == 0
	}, outcomeWait, 20*time.Millisecond, "worker must recover after evicting the unreplayable revision")

	exec, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour,
		TaskID:        "task_evicted",
		WorkflowRunID: "wr_evicted",
		WorkflowID:    "wf_123",
		RevisionID:    "ins_123",
	})
	require.NoError(t, err)
	taskErr := awaitOutcome(t, exec, "evicted-revision error").Error
	require.NotNil(t, taskErr)
	require.Equal(t, "revision_not_loaded", taskErr.Error.Code)
}

func TestValidateWorkerConfigRejectsUnsafeScriptPath(t *testing.T) {
	pythonBin, err := exec.LookPath("python3")
	require.NoError(t, err)

	root := t.TempDir()
	scriptPath := filepath.Join(root, "worker.py")
	require.NoError(t, os.WriteFile(scriptPath, []byte("print('ok')\n"), 0o644))

	require.NoError(t, validateWorkerConfig(Config{
		PythonBin:          pythonBin,
		ScriptPath:         scriptPath,
		AllowedScriptRoots: []string{root},
	}))

	require.ErrorContains(t, validateWorkerConfig(Config{
		PythonBin:          pythonBin,
		ScriptPath:         scriptPath,
		AllowedScriptRoots: []string{t.TempDir()},
	}), "outside allowed roots")

	require.NoError(t, os.Chmod(scriptPath, 0o666))
	require.ErrorContains(t, validateWorkerConfig(Config{
		PythonBin:  pythonBin,
		ScriptPath: scriptPath,
	}), "world-writable")

	require.NoError(t, os.Chmod(scriptPath, 0o644))
	outsideRoot := t.TempDir()
	outsideScript := filepath.Join(outsideRoot, "worker.py")
	require.NoError(t, os.WriteFile(outsideScript, []byte("print('ok')\n"), 0o644))
	linkPath := filepath.Join(root, "worker-link.py")
	require.NoError(t, os.Symlink(outsideScript, linkPath))
	require.ErrorContains(t, validateWorkerConfig(Config{
		PythonBin:          pythonBin,
		ScriptPath:         linkPath,
		AllowedScriptRoots: []string{root},
	}), "symlink")

	err = validateScriptOwner(fakeFileInfo{sys: &syscall.Stat_t{Uid: uint32(os.Getuid() + 1)}})
	require.ErrorContains(t, err, "owner")
}

func TestPoolRejectsInvalidWorkerPoolSize(t *testing.T) {
	mgr := NewPool(Config{
		WorkerPoolSize: 0,
		QueueSize:      1,
	})

	err := mgr.Start(context.Background())
	require.ErrorContains(t, err, "worker_pool_size must be > 0")
}

func TestPoolRejectsMissingCancelGrace(t *testing.T) {
	cfg := stubConfig(t, 1)
	cfg.CancelGrace = 0
	mgr := newPoolWithFactory(cfg, newFakeWorkerFactory())

	err := mgr.Start(context.Background())
	require.ErrorContains(t, err, "cancel_grace must be > 0")
}

func TestPoolStartTwiceAfterFailureReturnsSameError(t *testing.T) {
	mgr := NewPool(Config{WorkerPoolSize: 0, QueueSize: 1})

	first := mgr.Start(context.Background())
	require.ErrorContains(t, first, "worker_pool_size must be > 0")

	second := mgr.Start(context.Background())
	require.Equal(t, first, second)
}

func TestPoolSubmitBeforeStartIsRejected(t *testing.T) {
	mgr := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())

	_, err := mgr.Submit(context.Background(), RunTask{MaxExecutionTime: time.Hour, WorkflowID: "wf_1", RevisionID: "ins_1"})
	require.Error(t, err)
}

func TestPoolSubmitRejectsMissingExecutionTimeout(t *testing.T) {
	mgr := newPoolWithFactory(stubConfig(t, 1), newFakeWorkerFactory())
	require.NoError(t, mgr.Start(t.Context()))
	t.Cleanup(mgr.Stop)

	_, err := mgr.Submit(t.Context(), RunTask{WorkflowID: "wf_1", RevisionID: "ins_1"})

	require.ErrorContains(t, err, "max_execution_time must be greater than zero")
}

// outcomeWait bounds a wait for something that must eventually arrive. It is
// not a latency assertion: a worker restart costs a one-second backoff plus a
// python spawn, and on a loaded machine that stretches past a few seconds with
// nothing wrong.
const outcomeWait = 15 * time.Second

func awaitOutcome(t *testing.T, stream *RunStream, what string) Outcome {
	t.Helper()
	select {
	case outcome := <-stream.Outcome:
		return outcome
	case <-time.After(outcomeWait):
		t.Fatalf("timed out waiting for %s", what)
		return Outcome{}
	}
}

func newTestPool(t *testing.T, cfg Config) *Pool {
	t.Helper()

	pythonBin, err := exec.LookPath("python3")
	require.NoError(t, err)

	scriptPath := filepath.Join(t.TempDir(), "fake_graphon_worker.py")
	require.NoError(t, os.WriteFile(scriptPath, []byte(fakePythonWorkerScript), 0o644))

	cfg.PythonBin = pythonBin
	cfg.ScriptPath = scriptPath
	cfg.StartupTimeout = 2 * time.Second
	cfg.CancelGrace = time.Second
	cfg.PluginDaemon = "http://127.0.0.1:5002"
	return newPoolWithTestPythonProcessFactory(cfg)
}

func writeTestDSL(t *testing.T) string {
	t.Helper()

	dslPath := filepath.Join(t.TempDir(), "main.yaml")
	require.NoError(t, os.WriteFile(dslPath, []byte(`app:
  name: test-app
dependencies: []
workflow:
  graph:
    nodes:
      - data:
          type: start
`), 0o644))
	return dslPath
}

type fakeFileInfo struct {
	sys any
}

func (f fakeFileInfo) Name() string       { return "worker.py" }
func (f fakeFileInfo) Size() int64        { return 1 }
func (f fakeFileInfo) Mode() os.FileMode  { return 0o644 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return false }
func (f fakeFileInfo) Sys() any           { return f.sys }

const fakePythonWorkerScript = `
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

    loaded = {}
    while True:
        msg = recv_frame(conn)
        typ = msg.get("type")
        request_id = msg.get("request_id", "")
        data = msg.get("data") or {}
        if typ == "ping":
            send_frame(conn, {"type": "pong", "request_id": request_id})
        elif typ == "load_revision":
            if not os.path.exists(data.get("dsl_path", "")):
                send_frame(conn, {"type": "load_result", "request_id": request_id, "data": {"success": False, "error": {"kind": "runtime_unavailable", "message": "dsl missing"}}})
                continue
            loaded[data["revision_id"]] = {"deployment_id": data.get("deployment_id", "")}
            send_frame(conn, {"type": "load_result", "request_id": request_id, "data": {"success": True}})
        elif typ == "unload_revision":
            loaded.pop(data.get("revision_id", ""), None)
            send_frame(conn, {"type": "ack", "request_id": request_id})
        elif typ == "run_task":
            revision_id = data.get("revision_id", "")
            inputs = data.get("payload", {}).get("inputs", {})
            if inputs.get("crash"):
                os._exit(2)
            text = inputs.get("text") or inputs.get("query") or inputs.get("prompt") or ""
            output = "fake graphon response: " + text if text else "fake graphon response"
            now = int(time.time())
            send_frame(conn, {
                "type": "task_event",
                "request_id": request_id,
                "data": {
                    "kind": "workflow_started",
                    "public_payload": {
                        "event": "workflow_started",
                        "task_id": data.get("task_id", ""),
                        "workflow_run_id": data.get("workflow_run_id", ""),
                        "data": {"id": data.get("workflow_run_id", ""), "created_at": now},
                    },
                },
            })
            send_frame(conn, {
                "type": "task_event",
                "request_id": request_id,
                "data": {
                    "kind": "text_chunk",
                    "public_payload": {
                        "event": "text_chunk",
                        "task_id": data.get("task_id", ""),
                        "workflow_run_id": data.get("workflow_run_id", ""),
                        "data": {"text": output, "from_variable_selector": ["fake", "text"]},
                    },
                },
            })
            send_frame(conn, {
                "type": "task_result",
                "request_id": request_id,
                "data": {
                    "effective_inputs": {},
                    "public_payload": {
                        "task_id": data.get("task_id", ""),
                        "workflow_run_id": data.get("workflow_run_id", ""),
                        "data": {
                            "id": data.get("workflow_run_id", ""),
                            "workflow_id": data.get("workflow_id", ""),
                            "status": "succeeded",
                            "outputs": {"text": output},
                            "error": None,
                            "elapsed_time": 0,
                            "total_tokens": 0,
                            "total_steps": 1,
                            "created_at": now,
                            "finished_at": now,
                        },
                    },
                    "outcome": {
                        "id": data.get("workflow_run_id", ""),
                        "workflow_id": data.get("workflow_id", ""),
                        "status": "succeeded",
                        "outputs": {
                            "text": output,
                            "loaded_deployment_id": loaded.get(revision_id, {}).get("deployment_id", ""),
                        },
                        "error": None,
                        "elapsed_time": 0,
                        "total_tokens": 0,
                        "total_steps": 1,
                        "created_at": now,
                        "finished_at": now,
                    },
                },
            })
        elif typ == "cancel_task":
            send_frame(conn, {"type": "ack", "request_id": request_id})


if __name__ == "__main__":
    main()
`
