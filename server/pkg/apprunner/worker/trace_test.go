package worker

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestWorkerSpanTree(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	prev := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { otel.SetTracerProvider(prev) })

	mgr := newTestPool(t, Config{
		WorkerPoolSize:        1,
		QueueSize:             1,
		RuntimeSignalsEnabled: true,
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

	parentCtx, parentSpan := otel.Tracer("test").Start(context.Background(), "test.caller")

	exec, err := mgr.Submit(parentCtx, RunTask{MaxExecutionTime: time.Hour,
		TaskID:        "task_123",
		WorkflowRunID: "wr_123",
		WorkflowID:    "wf_123",
		RevisionID:    "ins_123",
		Payload: Payload{
			Inputs: map[string]any{"text": "hello"},
		},
	})
	require.NoError(t, err)

	eventCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	for {
		if _, ok := exec.NextEvent(eventCtx); !ok {
			break
		}
	}
	require.NoError(t, eventCtx.Err(), "timed out waiting for the run to finish")
	parentSpan.End()
	require.NoError(t, tp.ForceFlush(ctx))

	spans := recorder.Ended()
	byName := make(map[string]sdktrace.ReadOnlySpan, len(spans))
	for _, s := range spans {
		byName[s.Name()] = s
	}

	for _, name := range []string{
		"test.caller",
		"apprunner.worker.submit",
		"apprunner.worker.queue_wait",
		"apprunner.worker.execute",
		"apprunner.ipc.run_task",
	} {
		require.Contains(t, byName, name, "expected span %q to be recorded", name)
	}

	caller := byName["test.caller"]
	submit := byName["apprunner.worker.submit"]
	queueWait := byName["apprunner.worker.queue_wait"]
	execute := byName["apprunner.worker.execute"]
	runTask := byName["apprunner.ipc.run_task"]

	requireParent(t, submit, caller)
	requireParent(t, queueWait, caller)
	requireParent(t, execute, caller)
	requireParent(t, runTask, execute)

	require.False(t, queueWait.EndTime().After(execute.StartTime()),
		"queue_wait should end before execute starts")
}

func requireParent(t *testing.T, child, parent sdktrace.ReadOnlySpan) {
	t.Helper()
	require.Equal(t, parent.SpanContext().SpanID(), child.Parent().SpanID(),
		"span %q should be a child of %q", child.Name(), parent.Name())
	require.Equal(t, parent.SpanContext().TraceID(), child.SpanContext().TraceID(),
		"span %q should share trace with %q", child.Name(), parent.Name())
}
