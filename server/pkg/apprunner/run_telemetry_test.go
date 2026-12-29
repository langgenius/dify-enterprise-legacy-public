package apprunner

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/log/global"
	sdklog "go.opentelemetry.io/otel/sdk/log"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

const recordTestRunID = "22222222-2222-4222-8222-222222222222"

type memLogExporter struct {
	mu      sync.Mutex
	records []sdklog.Record
}

func (e *memLogExporter) Export(_ context.Context, records []sdklog.Record) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range records {
		e.records = append(e.records, records[i].Clone())
	}
	return nil
}

func (e *memLogExporter) Shutdown(context.Context) error   { return nil }
func (e *memLogExporter) ForceFlush(context.Context) error { return nil }

func (e *memLogExporter) only(t *testing.T) sdklog.Record {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	require.Len(t, e.records, 1)
	return e.records[0]
}

func (e *memLogExporter) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.records)
}

func installMemLogProvider(t *testing.T) *memLogExporter {
	t.Helper()
	exp := &memLogExporter{}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewSimpleProcessor(exp)))
	prev := global.GetLoggerProvider()
	global.SetLoggerProvider(lp)
	t.Cleanup(func() {
		_ = lp.Shutdown(context.Background())
		global.SetLoggerProvider(prev)
	})
	return exp
}

func attrString(t *testing.T, rec sdklog.Record, key string) (string, bool) {
	t.Helper()
	var value string
	var found bool
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		if string(kv.Key) == key {
			value, found = kv.Value.AsString(), true
			return false
		}
		return true
	})
	return value, found
}

func newRecordTestRunner(t *testing.T) *Runner {
	t.Helper()
	runner, err := newRunner(testRunnerConfig(t), testRunnerLogger(), newFakeControlPlane())
	require.NoError(t, err)
	return runner
}

func testRecordRequest(t *testing.T, invokeFrom runtimeidentity.InvokeFrom) WorkflowRunRequest {
	t.Helper()
	userFrom := runtimeidentity.UserFromEndUser
	if invokeFrom == runtimeidentity.InvokeFromDebugger {
		userFrom = runtimeidentity.UserFromAccount
	}
	authType := runtimeidentity.UserAuthType("")
	if invokeFrom == runtimeidentity.InvokeFromWebApp {
		authType = runtimeidentity.UserAuthTypePublic
	}
	attribution, err := NewWorkflowRunAttribution("user-1", userFrom, invokeFrom, authType)
	require.NoError(t, err)
	return WorkflowRunRequest{
		ResponseMode: ResponseModeStreaming,
		UserID:       "user-1",
		Attribution:  attribution,
	}
}

func TestEmitRunTelemetryUsesSupervisorRunID(t *testing.T) {
	cases := []struct {
		name       string
		outcome    runOutcome
		wantStatus string
		wantRunID  string
	}{
		{
			name: "error terminal uses supervisor run id",
			outcome: runOutcome{
				Outcome: &worker.Outcome{Error: &worker.TaskError{
					WorkflowRunID: "worker-error-id",
					Error:         worker.TaskFailure{Message: "boom"},
				}},
				RunID: recordTestRunID,
			},
			wantStatus: WorkflowStatusFailed,
			wantRunID:  recordTestRunID,
		},
		{
			name: "success terminal ignores worker run id",
			outcome: runOutcome{
				Outcome: &worker.Outcome{Result: worker.Result{
					WorkflowRunID: "worker-result-id",
					Data:          WorkflowRunData{ID: "worker-data-id", Status: WorkflowStatusSucceeded},
				}},
				RunID: recordTestRunID,
			},
			wantStatus: WorkflowStatusSucceeded,
			wantRunID:  recordTestRunID,
		},
		{
			name:       "abandoned run keeps the threaded run id",
			outcome:    runOutcome{RunID: recordTestRunID},
			wantStatus: appdeploy.WorkflowStatusAbandoned,
			wantRunID:  recordTestRunID,
		},
		{
			name: "no id anywhere stays empty",
			outcome: runOutcome{
				Outcome: &worker.Outcome{Error: &worker.TaskError{
					Error: worker.TaskFailure{Message: "boom"},
				}},
			},
			wantStatus: WorkflowStatusFailed,
			wantRunID:  "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exp := installMemLogProvider(t)
			runner := newRecordTestRunner(t)

			runner.emitRunTelemetry(context.Background(), admittedRun{
				target:          WorkflowTarget{DeploymentID: "deployment-x", RevisionID: "revision-x"},
				req:             testRecordRequest(t, runtimeidentity.InvokeFromServiceAPI),
				appName:         "test-app",
				workspaceName:   "test-workspace",
				workflowVersion: "test-version",
			}, tc.outcome)
			if tc.wantRunID == "" {
				require.Zero(t, exp.count())
				return
			}

			rec := exp.only(t)
			gotStatus, _ := attrString(t, rec, "dify.workflow.status")
			require.Equal(t, tc.wantStatus, gotStatus)
			gotRunID, _ := attrString(t, rec, "dify.workflow.run_id")
			require.Equal(t, tc.wantRunID, gotRunID)
			gotVersion, _ := attrString(t, rec, "dify.workflow.version")
			require.Equal(t, "test-version", gotVersion)
			gotAppName, _ := attrString(t, rec, "dify.app.name")
			require.Equal(t, "test-app", gotAppName)
			gotWorkspaceName, _ := attrString(t, rec, "dify.workspace.name")
			require.Equal(t, "test-workspace", gotWorkspaceName)

			wantTrace, wantSpan, err := difyid.SpanContext(tc.wantRunID)
			require.NoError(t, err)
			require.Equal(t, wantTrace, rec.TraceID(),
				"failed-run event must share the deterministic trace of its node children")
			require.Equal(t, wantSpan, rec.SpanID())
		})
	}
}

func TestEmitRunTelemetrySkipsDebuggerRuns(t *testing.T) {
	exp := installMemLogProvider(t)
	runner := newRecordTestRunner(t)

	runner.emitRunTelemetry(context.Background(), admittedRun{
		target:          WorkflowTarget{DeploymentID: "deployment-x", RevisionID: "revision-x"},
		req:             testRecordRequest(t, runtimeidentity.InvokeFromDebugger),
		workflowVersion: "test-version",
	}, runOutcome{RunID: recordTestRunID})

	require.Zero(t, exp.count())
}

func TestMessageDurationsUseOnlyChatStreamBoundaries(t *testing.T) {
	first := int64(1_400_000_000)
	last := int64(2_200_000_000)
	timings, ok := messageDurations(runOutcome{
		Outcome: &worker.Outcome{Result: worker.Result{Chat: &worker.ChatOutcome{
			RequestStartedAtUnixNano:  1_000_000_000,
			RequestFinishedAtUnixNano: 2_500_000_000,
			FirstOutputAtUnixNano:     &first,
			LastOutputAtUnixNano:      &last,
		}}},
	})

	require.True(t, ok)
	require.InDelta(t, 1.5, timings.duration, 1e-9)
	require.NotNil(t, timings.timeToFirstToken)
	require.InDelta(t, 0.4, *timings.timeToFirstToken, 1e-9)
	require.NotNil(t, timings.streamingDuration)
	require.InDelta(t, 0.8, *timings.streamingDuration, 1e-9)
}

func TestMessageDurationsDoNotUseIncompleteTokenBoundaries(t *testing.T) {
	timings, ok := messageDurations(runOutcome{
		Outcome: &worker.Outcome{Result: worker.Result{Chat: &worker.ChatOutcome{
			RequestStartedAtUnixNano:  1_000_000_000,
			RequestFinishedAtUnixNano: 2_500_000_000,
		}}},
	})

	require.True(t, ok)
	require.InDelta(t, 1.5, timings.duration, 1e-9)
	require.Nil(t, timings.timeToFirstToken)
	require.Nil(t, timings.streamingDuration)

	startedAt := time.Unix(10, 0)
	timings, ok = messageDurations(runOutcome{
		Outcome:    &worker.Outcome{Error: &worker.TaskError{}},
		StartedAt:  startedAt,
		FinishedAt: startedAt.Add(2 * time.Second),
	})
	require.True(t, ok)
	require.InDelta(t, 2, timings.duration, 1e-9)
	require.Nil(t, timings.timeToFirstToken)
	require.Nil(t, timings.streamingDuration)
}
