package worker

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

func newRouterProcess(t *testing.T) (*pythonProcess, net.Conn, chan error) {
	t.Helper()
	local, remote := net.Pipe()
	exited := make(chan error, 1)
	p := &pythonProcess{
		id:            0,
		cfg:           Config{CancelGrace: time.Second},
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		conn:          local,
		pending:       newPendingTable(),
		telemetryCh:   make(chan businessTelemetryEvent, telemetryBuffer),
		metrics:       noopWorkerMetrics{},
		telemetrySink: noopBusinessTelemetrySink{},
	}
	p.onReaderExit = func(err error) { exited <- err }
	go p.readLoop()
	go p.telemetryLoop()
	t.Cleanup(func() { _ = remote.Close(); _ = local.Close() })
	return p, remote, exited
}

func writeRemoteFrame(t *testing.T, conn net.Conn, env frameEnvelope) {
	t.Helper()
	require.NoError(t, writeRemoteFrameErr(conn, env))
}

func TestRouterRoutesByRequestID(t *testing.T) {
	p, remote, _ := newRouterProcess(t)

	chA, ok := p.pending.register("req-a", controlBuffer, nil)
	require.True(t, ok)
	chB, ok := p.pending.register("req-b", controlBuffer, nil)
	require.True(t, ok)

	writeRemoteFrame(t, remote, frameEnvelope{Type: "pong", RequestID: "req-b"})
	writeRemoteFrame(t, remote, frameEnvelope{Type: "pong", RequestID: "req-a"})

	select {
	case env := <-chB:
		require.Equal(t, "req-b", env.RequestID)
	case <-time.After(time.Second):
		t.Fatal("req-b response not routed")
	}
	select {
	case env := <-chA:
		require.Equal(t, "req-a", env.RequestID)
	case <-time.After(time.Second):
		t.Fatal("req-a response not routed")
	}
}

func TestRouterDropsLateResponse(t *testing.T) {
	sink := &fakeMetricsSink{}
	p, remote, _ := newRouterProcess(t)
	p.metrics = sink

	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_result", RequestID: "req-gone"})
	ch, ok := p.pending.register("req-live", controlBuffer, nil)
	require.True(t, ok)
	writeRemoteFrame(t, remote, frameEnvelope{Type: "pong", RequestID: "req-live"})

	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("live response not routed after a stale frame")
	}
	require.Eventually(t, func() bool {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		return sink.staleFrames == 1
	}, time.Second, 5*time.Millisecond, "stale frame must be counted")
}

func TestRouterUnknownTypeStillRoutesByRequestID(t *testing.T) {
	p, remote, _ := newRouterProcess(t)

	ch, ok := p.pending.register("req-x", controlBuffer, nil)
	require.True(t, ok)
	writeRemoteFrame(t, remote, frameEnvelope{Type: "surprise", RequestID: "req-x"})
	select {
	case env := <-ch:
		require.Equal(t, "surprise", env.Type)
	case <-time.After(time.Second):
		t.Fatal("frame with known request_id not routed")
	}
}

func TestRouterTelemetryRoutedToConsumer(t *testing.T) {
	p, remote, _ := newRouterProcess(t)
	emitted := make(chan string, 1)
	p.telemetrySink = fakeTelemetrySink{emitNode: func(_ context.Context, ev telemetry.NodeExecutionEvent) error {
		emitted <- ev.NodeExecID
		return nil
	}}
	_, ok := p.pending.register("run-t", runStreamBuffer, p.telemetryHandler(sampleRC(), sampleTask()))
	require.True(t, ok)

	nd, err := json.Marshal(map[string]any{
		"trace_run_id":     "11111111-1111-4111-8111-111111111111",
		"workflow_run_id":  "11111111-1111-4111-8111-111111111111",
		"workflow_id":      "workflow-task",
		"workflow_version": "1.0.0",
		"app_id":           "app-task",
		"node_exec_id":     "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		"node_index":       1,
		"node_type":        "llm",
		"status":           "succeeded",
	})
	require.NoError(t, err)
	writeRemoteFrame(t, remote, frameEnvelope{Type: "node_telemetry", RequestID: "run-t", Data: nd})

	select {
	case execID := <-emitted:
		require.Equal(t, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", execID)
	case <-time.After(time.Second):
		t.Fatal("telemetry frame not dispatched to the consumer")
	}
}

func TestRouterUnblocksOnDeregisterMidSend(t *testing.T) {
	sink := &fakeMetricsSink{}
	p, remote, _ := newRouterProcess(t)
	p.metrics = sink

	ch, ok := p.pending.register("req-slow", 1, nil)
	require.True(t, ok)
	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_event", RequestID: "req-slow"})
	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_event", RequestID: "req-slow"})

	require.Eventually(t, func() bool { return len(ch) == 1 }, time.Second, 5*time.Millisecond)
	p.pending.deregister("req-slow")

	live, ok := p.pending.register("req-live", controlBuffer, nil)
	require.True(t, ok)
	writeRemoteFrame(t, remote, frameEnvelope{Type: "pong", RequestID: "req-live"})
	select {
	case <-live:
	case <-time.After(2 * time.Second):
		t.Fatal("reader stalled after a consumer deregistered mid-send")
	}
}

func writeRemoteFrameErr(conn net.Conn, env frameEnvelope) error {
	payload, err := json.Marshal(env)
	if err != nil {
		return err
	}
	header := make([]byte, ipcFrameHeaderSize)
	binary.BigEndian.PutUint32(header, uint32(len(payload)))
	_, err = conn.Write(append(header, payload...))
	return err
}

// Feeding response frames before the outbound run_task frame is fully read races
// the pending-table registration, and the router drops them as stale.
func drainOutboundFrame(t *testing.T, remote net.Conn) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		header := make([]byte, ipcFrameHeaderSize)
		if _, err := io.ReadFull(remote, header); err != nil {
			return
		}
		payload := make([]byte, binary.BigEndian.Uint32(header))
		_, _ = io.ReadFull(remote, payload)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("run_task frame was not written")
	}
}

func TestRunTaskSlowConsumerReceivesEveryEventWithoutBlockingReader(t *testing.T) {
	const eventCount = 742
	p, remote, _ := newRouterProcess(t)

	events := newEventQueue()
	runDone := make(chan error, 1)
	ctx := t.Context()
	go func() {
		_, err := p.RunTask(ctx, LoadedRevision{RevisionID: "rev_1"}, RunTask{MaxExecutionTime: time.Hour,
			RequestID:  "run-slow",
			TaskID:     "task_1",
			WorkflowID: "wf_1",
			RevisionID: "rev_1",
		}, events)
		runDone <- err
	}()

	drainOutboundFrame(t, remote)

	fed := make(chan error, 1)
	go func() {
		for sequence := range eventCount {
			eventData, err := json.Marshal(taskEventData{
				Kind:          "text_chunk",
				PublicPayload: json.RawMessage(fmt.Sprintf(`{"sequence":%d}`, sequence)),
			})
			if err != nil {
				fed <- err
				return
			}
			if err := writeRemoteFrameErr(remote, frameEnvelope{Type: "task_event", RequestID: "run-slow", Data: eventData}); err != nil {
				fed <- err
				return
			}
		}
		fed <- writeRemoteFrameErr(remote, frameEnvelope{Type: "task_result", RequestID: "run-slow", Data: []byte(`{"public_payload":{},"outcome":{"status":"succeeded"},"effective_inputs":{}}`)})
	}()

	select {
	case err := <-fed:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("reader stalled behind a slow event consumer")
	}
	select {
	case err := <-runDone:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("RunTask did not reach the terminal frame")
	}
	events.Close()
	for sequence := range eventCount {
		event, ok := events.Next(t.Context())
		require.True(t, ok)
		require.Equal(t, "text_chunk", event.Kind)
		require.JSONEq(t, fmt.Sprintf(`{"sequence":%d}`, sequence), string(event.PublicPayload))
	}
	_, ok := events.Next(t.Context())
	require.False(t, ok)
}

func TestRunTaskOverEventBudgetStillReturnsTerminalResult(t *testing.T) {
	sink := &fakeMetricsSink{}
	p, remote, _ := newRouterProcess(t)
	p.metrics = sink

	events := newEventQueue()
	runDone := make(chan error, 1)
	go func() {
		_, err := p.RunTask(t.Context(), LoadedRevision{RevisionID: "rev_1"}, RunTask{MaxExecutionTime: time.Hour,
			RequestID:  "run-budget",
			TaskID:     "task_1",
			WorkflowID: "wf_1",
			RevisionID: "rev_1",
		}, events)
		runDone <- err
	}()

	drainOutboundFrame(t, remote)

	chunk := eventPayloadOfSize(256 << 10)
	eventData, err := json.Marshal(taskEventData{Kind: "text_chunk", PublicPayload: chunk})
	require.NoError(t, err)

	fed := make(chan error, 1)
	go func() {
		for range maxQueuedEventBytes/len(chunk) + 2 {
			if err := writeRemoteFrameErr(remote, frameEnvelope{Type: "task_event", RequestID: "run-budget", Data: eventData}); err != nil {
				fed <- err
				return
			}
		}
		fed <- writeRemoteFrameErr(remote, frameEnvelope{Type: "task_result", RequestID: "run-budget", Data: []byte(`{"public_payload":{},"outcome":{"status":"succeeded"},"effective_inputs":{}}`)})
	}()

	select {
	case err := <-fed:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("reader stalled behind an over-budget event stream")
	}
	select {
	case err := <-runDone:
		require.NoError(t, err, "an over-budget run must still deliver its result")
	case <-time.After(5 * time.Second):
		t.Fatal("RunTask did not reach the terminal frame")
	}

	_, delivered := events.Next(t.Context())
	require.False(t, delivered, "an over-budget run stops delivering events")
	sink.mu.Lock()
	defer sink.mu.Unlock()
	require.Equal(t, 1, sink.framesDropped["event_budget"])
}

func TestDecodeLoadResultFailsClosed(t *testing.T) {
	tests := []struct {
		name         string
		env          frameEnvelope
		wantErr      bool
		wantRejected bool
		wantKind     appdeploy.PreparationFailureKind
	}{
		{name: "success", env: frameEnvelope{Type: "load_result", Data: []byte(`{"success":true}`)}},
		{name: "revision invalid", env: frameEnvelope{Type: "load_result", Data: []byte(`{"success":false,"error":{"kind":"revision_invalid","message":"bad dsl"}}`)}, wantErr: true, wantRejected: true, wantKind: appdeploy.PreparationFailureRevisionInvalid},
		{name: "missing failure kind", env: frameEnvelope{Type: "load_result", Data: []byte(`{"success":false,"error":{"message":"bad dsl"}}`)}, wantErr: true, wantKind: appdeploy.PreparationFailureInternal},
		{name: "unknown failure kind", env: frameEnvelope{Type: "load_result", Data: []byte(`{"success":false,"error":{"kind":"new_kind","message":"bad dsl"}}`)}, wantErr: true, wantKind: appdeploy.PreparationFailureInternal},
		{name: "missing success", env: frameEnvelope{Type: "load_result", Data: []byte(`{"message":"loaded"}`)}, wantErr: true},
		{name: "empty object", env: frameEnvelope{Type: "load_result", Data: []byte(`{}`)}, wantErr: true},
		{name: "no data", env: frameEnvelope{Type: "load_result"}, wantErr: true},
		{name: "task_error", env: frameEnvelope{Type: "task_error"}, wantErr: true},
		{name: "unexpected type", env: frameEnvelope{Type: "pong"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := decodeLoadResult(tt.env)
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Equal(t, tt.wantRejected, errors.Is(err, errLoadRejected),
				"only an explicit refusal may condemn the revision")
			if tt.wantKind != "" {
				kind, ok := LoadFailureKindOf(err)
				require.True(t, ok)
				require.Equal(t, tt.wantKind, kind)
			}
		})
	}
}

func TestUnloadRevisionAcceptsOnlyAck(t *testing.T) {
	tests := []struct {
		name      string
		frameType string
		wantErr   bool
	}{
		{name: "ack", frameType: "ack"},
		{name: "load_result", frameType: "load_result", wantErr: true},
		{name: "pong", frameType: "pong", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, remote, _ := newRouterProcess(t)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- p.UnloadRevision(ctx, "rev_1") }()
			drainOutboundFrame(t, remote)

			p.pending.mu.Lock()
			var requestID string
			for id := range p.pending.pending {
				requestID = id
			}
			p.pending.mu.Unlock()
			writeRemoteFrame(t, remote, frameEnvelope{Type: tt.frameType, RequestID: requestID})

			select {
			case err := <-done:
				if tt.wantErr {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("UnloadRevision did not return")
			}
		})
	}
}

func TestRunTaskRejectsTaskResultWithoutStatus(t *testing.T) {
	tests := []struct {
		name    string
		data    json.RawMessage
		wantErr bool
	}{
		{name: "status", data: []byte(`{"public_payload":{},"outcome":{"status":"succeeded"},"effective_inputs":{}}`)},
		{name: "missing data", data: []byte(`{}`), wantErr: true},
		{name: "empty run data", data: []byte(`{"outcome":{}}`), wantErr: true},
		{name: "blank status", data: []byte(`{"outcome":{"status":" "}}`), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, remote, _ := newRouterProcess(t)
			done := make(chan error, 1)
			go func() {
				_, err := p.RunTask(context.Background(), LoadedRevision{RevisionID: "rev_1"}, RunTask{MaxExecutionTime: time.Hour,
					RequestID:  "run-status",
					TaskID:     "task_1",
					WorkflowID: "wf_1",
					RevisionID: "rev_1",
				}, newEventQueue())
				done <- err
			}()
			drainOutboundFrame(t, remote)
			writeRemoteFrame(t, remote, frameEnvelope{Type: "task_result", RequestID: "run-status", Data: tt.data})

			select {
			case err := <-done:
				if !tt.wantErr {
					require.NoError(t, err)
					return
				}
				require.Error(t, err)
				require.Equal(t, "transport", restartReasonForRunError(err),
					"a worker speaking a malformed result must be replaced")
			case <-time.After(5 * time.Second):
				t.Fatal("RunTask did not return")
			}
		})
	}
}

func TestRunTaskSendsTheStepLimitToTheEngine(t *testing.T) {
	p, remote, _ := newRouterProcess(t)
	done := make(chan error, 1)
	go func() {
		_, err := p.RunTask(context.Background(), LoadedRevision{RevisionID: "rev_1"}, RunTask{MaxExecutionTime: time.Hour,
			MaxExecutionSteps: 12,
			RequestID:         "run-steps",
			TaskID:            "task_1",
			WorkflowID:        "wf_1",
			RevisionID:        "rev_1",
		}, newEventQueue())
		done <- err
	}()

	run := readRemoteFrame(t, remote)
	var data struct {
		MaxExecutionSteps int64 `json:"max_execution_steps"`
	}
	require.NoError(t, json.Unmarshal(run.Data, &data))
	require.Equal(t, int64(12), data.MaxExecutionSteps)

	writeRemoteFrame(t, remote, frameEnvelope{Type: "task_result", RequestID: "run-steps",
		Data: json.RawMessage(`{"public_payload":{},"outcome":{"status":"succeeded"},"effective_inputs":{}}`)})
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("RunTask did not return")
	}
}

func oversizeRunTaskError(t *testing.T) error {
	t.Helper()
	p, _, _ := newRouterProcess(t)
	_, err := p.RunTask(context.Background(), LoadedRevision{RevisionID: "rev_1"}, RunTask{
		MaxExecutionTime: time.Hour,
		RequestID:        "run-oversize",
		TaskID:           "task_1",
		WorkflowID:       "wf_1",
		RevisionID:       "rev_1",
		Payload:          Payload{Inputs: map[string]any{"text": strings.Repeat("a", ipcMaxFrameSize)}},
	}, newEventQueue())
	require.Error(t, err)
	return err
}

func oversizeLoadRevisionError(t *testing.T) error {
	t.Helper()
	p, _, _ := newRouterProcess(t)
	err := p.LoadRevision(context.Background(), LoadedRevision{
		RevisionID: "rev_oversize",
		DSLPath:    "/tmp/does-not-exist",
		LoadPlan: LoadPlan{
			EnvVars: []LoadEnv{{Key: "BIG", Value: strings.Repeat("a", ipcMaxFrameSize)}},
		},
	})
	require.Error(t, err)
	kind, ok := LoadFailureKindOf(err)
	require.True(t, ok)
	require.Equal(t, appdeploy.PreparationFailureInputInvalid, kind)
	return err
}

func TestRunTaskLocalSendFailureIsRequestLevel(t *testing.T) {
	tests := []struct {
		name    string
		payload Payload
		code    string
	}{
		{
			name:    "oversize",
			payload: Payload{Inputs: map[string]any{"text": strings.Repeat("a", ipcMaxFrameSize)}},
			code:    "request_too_large",
		},
		{
			name:    "unmarshalable",
			payload: Payload{Inputs: map[string]any{"nan": math.NaN()}},
			code:    "workflow_request_error",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _, _ := newRouterProcess(t)
			_, err := p.RunTask(context.Background(), LoadedRevision{RevisionID: "rev_1"}, RunTask{
				MaxExecutionTime: time.Hour,
				RequestID:        "run-local",
				TaskID:           "task_1",
				WorkflowID:       "wf_1",
				RevisionID:       "rev_1",
				Payload:          tt.payload,
			}, newEventQueue())
			require.Error(t, err)
			require.Empty(t, restartReasonForRunError(err), "a local send failure must not restart a healthy worker")
			require.Equal(t, tt.code, taskErrorCode(err))
			require.Equal(t, tt.code, taskErrorFromRunError(RunTask{MaxExecutionTime: time.Hour}, err).Error.Code)
		})
	}
}

func TestRouterEOFClosesAllPending(t *testing.T) {
	p, remote, exited := newRouterProcess(t)

	chA, ok := p.pending.register("req-a", controlBuffer, nil)
	require.True(t, ok)
	chB, ok := p.pending.register("req-b", runStreamBuffer, nil)
	require.True(t, ok)

	require.NoError(t, remote.Close())

	for _, ch := range []<-chan frameEnvelope{chA, chB} {
		select {
		case _, open := <-ch:
			require.False(t, open, "pending channel must be closed on EOF")
		case <-time.After(time.Second):
			t.Fatal("pending channel not closed on EOF")
		}
	}
	select {
	case <-exited:
	case <-time.After(time.Second):
		t.Fatal("onReaderExit not invoked on EOF")
	}
	require.Error(t, p.lastReaderErr())
}
