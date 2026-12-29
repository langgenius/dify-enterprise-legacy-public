//go:build !action

package worker

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
	"github.com/stretchr/testify/require"
)

func TestPoolRunsRealGraphonWorkflow(t *testing.T) {
	scriptPath, dslPath, pythonBin := realGraphonAssets(t)
	for _, path := range []string{scriptPath, dslPath, pythonBin} {
		require.FileExists(t, path)
	}
	configureRealGraphonEnvironment(t, pythonBin)

	mgr := NewPool(Config{
		WorkerPoolSize:     1,
		QueueSize:          1,
		PluginDaemon:       "http://127.0.0.1:5002",
		PythonBin:          pythonBin,
		ScriptPath:         scriptPath,
		AllowedScriptRoots: []string{filepath.Dir(scriptPath)},
		StartupTimeout:     10 * time.Second,
		CancelGrace:        time.Second,
	})
	ctx := t.Context()

	require.NoError(t, mgr.Start(ctx))
	defer mgr.Stop()

	require.NoError(t, mgr.LoadRevision(ctx, LoadedRevision{
		RevisionID:      "real-graphon-revision",
		AppID:           "test1-app",
		SourceVersionID: "test1-workflow",
		SourceVersion:   "1.0.0",
		DeploymentID:    "test1-deployment",
		DSLPath:         dslPath,
	}))

	exec, err := mgr.Submit(ctx, RunTask{MaxExecutionTime: time.Hour,
		RequestID:     "real-graphon-request",
		TaskID:        "real-graphon-task",
		WorkflowRunID: "real-graphon-run",
		WorkflowID:    "test1-workflow",
		RevisionID:    "real-graphon-revision",
		ResponseMode:  "blocking",
		UserID:        "user-123",
		UserFrom:      runtimeidentity.UserFromEndUser,
		InvokeFrom:    runtimeidentity.InvokeFromWebApp,
		Payload: Payload{
			Inputs: map[string]any{"query": "hello"},
		},
		RunSecrets: &RunSecrets{
			SecretEnv:   map[string]string{},
			Credentials: []RunCredential{},
		},
	})
	require.NoError(t, err)

	outcome := waitRealGraphonOutcome(t, exec)
	require.Nil(t, outcome.Error)
	require.Equal(t, "succeeded", outcome.Result.Data.Status)
	require.Equal(t, "user-123", outcome.Result.Data.Outputs["z"])
}

// The telemetry sink is attached before Start because each worker captures it
// as it is constructed.
func startRealGraphonManager(t *testing.T, sink BusinessTelemetrySink) (*Pool, context.Context) {
	t.Helper()
	scriptPath, dslPath, pythonBin := realGraphonAssets(t)
	for _, path := range []string{scriptPath, dslPath, pythonBin} {
		require.FileExists(t, path)
	}
	configureRealGraphonEnvironment(t, pythonBin)

	mgr := NewPool(Config{
		WorkerPoolSize:     1,
		QueueSize:          1,
		PluginDaemon:       "http://127.0.0.1:5002",
		PythonBin:          pythonBin,
		ScriptPath:         scriptPath,
		AllowedScriptRoots: []string{filepath.Dir(scriptPath)},
		StartupTimeout:     10 * time.Second,
		CancelGrace:        time.Second,
	})
	if sink != nil {
		mgr.SetTelemetrySink(sink)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	require.NoError(t, mgr.Start(ctx))
	t.Cleanup(mgr.Stop)

	require.NoError(t, mgr.LoadRevision(ctx, LoadedRevision{
		RevisionID:      "real-graphon-revision",
		SourceVersionID: "test1-workflow",
		DeploymentID:    "test1-deployment",
		DSLPath:         dslPath,
	}))
	return mgr, ctx
}

func realGraphonAssets(t *testing.T) (string, string, string) {
	t.Helper()
	pythonBin := os.Getenv("APPRUNNER_REAL_GRAPHON_PYTHON")
	if pythonBin == "" {
		t.Skip("set APPRUNNER_REAL_GRAPHON_PYTHON to a graphon virtualenv python to run the real Graphon integration tests")
	}
	_, testFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate the real Graphon test directory")
	}
	testDir := filepath.Dir(testFile)
	scriptPath := realGraphonAssetPath(
		"APPRUNNER_REAL_GRAPHON_RUNNER_SCRIPT",
		filepath.Join(testDir, "..", "..", "..", "hack", "runtime", "app-runner", "graphon_runner_server.py"),
	)
	dslPath := realGraphonAssetPath(
		"APPRUNNER_REAL_GRAPHON_DSL",
		filepath.Join(testDir, "testdata", "real_graphon_workflow.yml"),
	)
	return filepath.Clean(scriptPath), filepath.Clean(dslPath), pythonBin
}

func realGraphonAssetPath(environmentVariable, defaultPath string) string {
	if value := os.Getenv(environmentVariable); value != "" {
		return value
	}
	return defaultPath
}

func configureRealGraphonEnvironment(t *testing.T, pythonBin string) {
	t.Helper()
	graphonDir := filepath.Clean(filepath.Join(filepath.Dir(pythonBin), "..", ".."))
	t.Setenv("APPRUNNER_GRAPHON_DIR", graphonDir)
	if os.Getenv("APPRUNNER_SLIM_BINARY") != "" {
		return
	}
	slimBinary := filepath.Join(filepath.Dir(graphonDir), "slim")
	if _, err := os.Stat(slimBinary); err == nil {
		t.Setenv("APPRUNNER_SLIM_BINARY", slimBinary)
	}
}

func realGraphonTask() RunTask {
	return RunTask{MaxExecutionTime: time.Hour,
		RequestID:     "real-graphon-request",
		TaskID:        "real-graphon-task",
		WorkflowRunID: "real-graphon-run",
		WorkflowID:    "test1-workflow",
		RevisionID:    "real-graphon-revision",
		ResponseMode:  "blocking",
		UserID:        "user-123",
		UserFrom:      runtimeidentity.UserFromEndUser,
		InvokeFrom:    runtimeidentity.InvokeFromWebApp,
		Payload:       Payload{Inputs: map[string]any{"query": "hello"}},
		RunSecrets: &RunSecrets{
			SecretEnv:   map[string]string{},
			Credentials: []RunCredential{},
		},
	}
}

func waitRealGraphonOutcome(t *testing.T, stream *RunStream) Outcome {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for {
		if _, ok := stream.NextEvent(ctx); !ok {
			break
		}
	}
	require.NoError(t, ctx.Err(), "timed out waiting for real Graphon workflow events")
	select {
	case outcome, ok := <-stream.Outcome:
		require.True(t, ok, "real Graphon workflow ended without an outcome")
		return outcome
	case <-ctx.Done():
		t.Fatal("timed out waiting for real Graphon workflow result")
		return Outcome{}
	}
}

func TestPoolRunsRealGraphonUnloadedRevision(t *testing.T) {
	mgr, ctx := startRealGraphonManager(t, nil)

	task := realGraphonTask()
	task.RevisionID = "revision-that-was-never-loaded"
	exec, err := mgr.Submit(ctx, task)
	require.NoError(t, err)

	outcome := waitRealGraphonOutcome(t, exec)
	require.NotNil(t, outcome.Error)
	require.Equal(t, "real-graphon-run", outcome.Error.WorkflowRunID)
	require.Equal(t, "revision_not_loaded", outcome.Error.Error.Code)
}

type recordingTelemetrySink struct {
	mu     sync.Mutex
	events []telemetry.NodeExecutionEvent
}

func (s *recordingTelemetrySink) EmitWorkflowRunEvent(context.Context, telemetry.WorkflowRunEvent) error {
	return nil
}

func (s *recordingTelemetrySink) EmitNodeExecutionEvent(_ context.Context, event telemetry.NodeExecutionEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func (s *recordingTelemetrySink) snapshot() []telemetry.NodeExecutionEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]telemetry.NodeExecutionEvent(nil), s.events...)
}

func TestPoolRunsRealGraphonEmitsNodeTelemetry(t *testing.T) {
	sink := &recordingTelemetrySink{}
	mgr, ctx := startRealGraphonManager(t, sink)

	exec, err := mgr.Submit(ctx, realGraphonTask())
	require.NoError(t, err)

	outcome := waitRealGraphonOutcome(t, exec)
	require.Nil(t, outcome.Error)

	require.Eventually(t, func() bool {
		return len(sink.snapshot()) > 0
	}, 5*time.Second, 20*time.Millisecond, "no node telemetry reached the sink")

	for _, event := range sink.snapshot() {
		require.NotEmpty(t, event.NodeExecID)
		require.Equal(t, "real-graphon-run", event.RunID)
		require.Equal(t, "test1-workflow", event.WorkflowID)
	}
}
