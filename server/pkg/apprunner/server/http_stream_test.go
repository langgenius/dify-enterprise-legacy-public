package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-kratos/kratos/v3/middleware"
	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"
	"github.com/stretchr/testify/require"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/langgenius/dify-enterprise/pkg/difyapi"
)

var errSSEWrite = errors.New("sse write failed")
var errSSEFlush = errors.New("sse flush failed")

var testStreamTarget = apprunner.WorkflowTarget{DeploymentID: "deployment-x", RevisionID: "revision-x"}

func newTestDelivery(runner *apprunner.Runner, reqCtx context.Context, mode string, session runSession) *runDelivery {
	return newRunDelivery(reqCtx, runner.Metrics(), testStreamTarget, mode, session, time.Now().Add(-time.Second))
}

func successTerminal(payload string) apprunner.RunTerminal {
	return apprunner.RunTerminal{
		WorkflowRunID: testRunID,
		Payload:       json.RawMessage(payload),
	}
}

func failureTerminal(code apprunner.RunFailureCode, message string) apprunner.RunTerminal {
	return apprunner.RunTerminal{
		WorkflowRunID: testRunID,
		Failure:       &apprunner.RunFailure{Code: code, Message: message},
	}
}

func TestStreamRunWritesWorkerPayloadsUnchanged(t *testing.T) {
	runner, _ := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	event := json.RawMessage(`{"event":"text_chunk","task_id":"task-1","data":{"text":"hello"}}`)
	terminal := json.RawMessage(`{"event":"workflow_finished","task_id":"task-1","data":{"status":"succeeded"}}`)
	session.emit(worker.Event{Kind: "text_chunk", PublicPayload: event})
	session.finish(successTerminal(string(terminal)), nil)
	recorder := httptest.NewRecorder()

	err := streamRun(
		newFakeStreamContext(recorder),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Equal(t, openingPing+"data: "+string(event)+"\n\ndata: "+string(terminal)+"\n\n", recorder.Body.String())
}

// Dify opens the stream with a ping before the run has produced anything, and
// writes its keepalive as a named event: a `data:` keepalive is a payload to
// Dify's browser client, which fails to parse it, calls the message truncated
// and forgets the turn's task id.
const openingPing = "event: ping\n\n"

func TestSSEStreamOpensWithANamedPingEvent(t *testing.T) {
	recorder := httptest.NewRecorder()

	require.NoError(t, writePing(recorder))
	require.Equal(t, openingPing, recorder.Body.String())
}

func TestStreamRunWritesRuntimeErrorEvent(t *testing.T) {
	runner, _ := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	session.finish(failureTerminal(apprunner.RunFailureServiceNotReady, "worker is unavailable"), nil)
	recorder := httptest.NewRecorder()

	err := streamRun(
		newFakeStreamContext(recorder),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t,
		openingPing+"data: {\"event\":\"error\",\"workflow_run_id\":\""+testRunID+"\",\"code\":\"service_not_ready\",\"status\":503,\"message\":\"worker is unavailable\"}\n\n",
		recorder.Body.String(),
	)
}

func TestStreamRunWritesTheHeldMessageEndBeforeTheTerminal(t *testing.T) {
	runner, _ := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	answer := json.RawMessage(`{"event":"message","answer":"hi"}`)
	messageEnd := json.RawMessage(`{"event":"message_end","message_id":"` + testMessageID + `"}`)
	finished := json.RawMessage(`{"event":"workflow_finished","data":{"status":"succeeded"}}`)
	session.emit(worker.Event{Kind: "message", PublicPayload: answer})
	terminal := successTerminal(string(finished))
	terminal.Preceding = messageEnd
	terminal.Chat = testTerminalChat()
	session.finish(terminal, nil)
	recorder := httptest.NewRecorder()

	err := streamRun(
		newFakeStreamContext(recorder),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Equal(t,
		openingPing+
			"data: "+string(answer)+"\n\n"+
			"data: "+string(messageEnd)+"\n\n"+
			"data: "+string(finished)+"\n\n",
		recorder.Body.String(),
		"message_end lands only once the turn is saved, and still before workflow_finished")
}

func TestStreamRunReportsAnUncommittedChatTurnWithTheChatEnvelope(t *testing.T) {
	runner, _ := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	terminal := failureTerminal(apprunner.RunFailureChatTurnNotPersisted, apprunner.DifyInternalErrorMessage)
	terminal.Preceding = json.RawMessage(`{"event":"message_end"}`)
	terminal.Chat = testTerminalChat()
	session.finish(terminal, nil)
	recorder := httptest.NewRecorder()

	err := streamRun(
		newFakeStreamContext(recorder),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Equal(t,
		openingPing+`data: {"event":"error","conversation_id":"`+testConversationID+
			`","message_id":"`+testMessageID+
			`","created_at":1723,"code":"internal_server_error","status":500,`+
			`"message":"Internal Server Error, please contact support."}`+"\n\n",
		recorder.Body.String(),
	)
	require.NotContains(t, recorder.Body.String(), "message_end",
		"a turn nothing kept must not announce a saved answer")
}

func testTerminalChat() *apprunner.RunTerminalChat {
	return &apprunner.RunTerminalChat{
		ConversationID: testConversationID,
		MessageID:      testMessageID,
		CreatedAt:      1723,
	}
}

func TestBlockRunReportsAFailedChatAsDifyDoes(t *testing.T) {
	runner := newTestRunner(t)
	session := newFakeRunSession()
	session.finish(failureTerminal(apprunner.RunFailureInvalidParam, "Run failed: model credentials are invalid"), nil)
	srv := kratoshttp.NewServer()
	srv.Route("/").POST("/blocking", func(ctx kratoshttp.Context) error {
		return serveRun(ctx, newTestDelivery(runner, ctx.Request().Context(), apprunner.ResponseModeBlocking, session))
	})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/blocking", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.JSONEq(t, `{"code":"invalid_param","message":"Run failed: model credentials are invalid","status":400}`, rec.Body.String())
}

func TestBlockRunReportsAnUncommittedChatTurnAsDifyDoes(t *testing.T) {
	runner := newTestRunner(t)
	session := newFakeRunSession()
	terminal := failureTerminal(apprunner.RunFailureChatTurnNotPersisted, apprunner.DifyInternalErrorMessage)
	terminal.Chat = testTerminalChat()
	session.finish(terminal, nil)

	srv := kratoshttp.NewServer()
	route := srv.Route("/")
	route.POST("/blocking", func(ctx kratoshttp.Context) error {
		return serveRun(ctx, newTestDelivery(runner, ctx.Request().Context(), apprunner.ResponseModeBlocking, session))
	})

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/blocking", nil))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.JSONEq(t,
		`{"code":"internal_server_error","message":"Internal Server Error, please contact support.","status":500}`,
		rec.Body.String(),
	)
}

func TestBlockRunWritesWorkerPayloadUnchanged(t *testing.T) {
	runner, _ := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	payload := `{"task_id":"task-1","workflow_run_id":"run-1","data":{"status":"succeeded"}}`
	session.finish(successTerminal(payload), nil)
	recorder := httptest.NewRecorder()

	err := blockRun(
		newFakeStreamContext(recorder),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeBlocking, session),
	)

	require.NoError(t, err)
	require.Equal(t, payload, recorder.Body.String())
}

func canceledRequestContext() context.Context {
	reqCtx, cancel := context.WithCancel(context.Background())
	cancel()
	return reqCtx
}

func TestServeRunRecordsDeliveryOutcome(t *testing.T) {
	cases := []struct {
		name            string
		mode            string
		terminal        *apprunner.RunTerminal
		terminalErr     error
		event           bool
		disconnected    bool
		writer          http.ResponseWriter
		wantDelivery    string
		wantCancelCause error
	}{
		{
			name:            "streaming delivered success",
			mode:            apprunner.ResponseModeStreaming,
			terminal:        ptr(successTerminal(`{"event":"workflow_finished"}`)),
			writer:          httptest.NewRecorder(),
			wantDelivery:    "completed",
			wantCancelCause: errResponseClosed,
		},
		{
			name:            "streaming delivered task error",
			mode:            apprunner.ResponseModeStreaming,
			terminal:        ptr(failureTerminal(apprunner.RunFailureExecutionFailed, "workflow failed")),
			writer:          httptest.NewRecorder(),
			wantDelivery:    "completed",
			wantCancelCause: errResponseClosed,
		},
		{
			name:            "streaming write failure cancels the run",
			mode:            apprunner.ResponseModeStreaming,
			event:           true,
			writer:          &failingSSEWriter{writeErr: errSSEWrite},
			wantDelivery:    "write_failed",
			wantCancelCause: errSSEWrite,
		},
		{
			name:            "streaming flush failure cancels the run",
			mode:            apprunner.ResponseModeStreaming,
			event:           true,
			writer:          &failingSSEWriter{flushErr: errSSEFlush},
			wantDelivery:    "write_failed",
			wantCancelCause: errSSEFlush,
		},
		{
			name:            "streaming disconnect cancels the run",
			mode:            apprunner.ResponseModeStreaming,
			disconnected:    true,
			writer:          httptest.NewRecorder(),
			wantDelivery:    "client_disconnected",
			wantCancelCause: errClientDisconnected,
		},
		{
			name:            "streaming terminal never sent",
			mode:            apprunner.ResponseModeStreaming,
			terminalErr:     apprunner.ErrRunNoTerminal,
			writer:          httptest.NewRecorder(),
			wantDelivery:    "completed",
			wantCancelCause: errResponseClosed,
		},
		{
			name:            "blocking delivered success",
			mode:            apprunner.ResponseModeBlocking,
			terminal:        ptr(successTerminal(`{"data":{"status":"succeeded"}}`)),
			writer:          httptest.NewRecorder(),
			wantDelivery:    "completed",
			wantCancelCause: errResponseClosed,
		},
		{
			name:            "blocking disconnect cancels the run",
			mode:            apprunner.ResponseModeBlocking,
			disconnected:    true,
			writer:          httptest.NewRecorder(),
			wantDelivery:    "client_disconnected",
			wantCancelCause: errClientDisconnected,
		},
		{
			name:            "blocking terminal never sent",
			mode:            apprunner.ResponseModeBlocking,
			terminalErr:     apprunner.ErrRunNoTerminal,
			writer:          httptest.NewRecorder(),
			wantDelivery:    "completed",
			wantCancelCause: errResponseClosed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner, reader := newTestRunnerWithMetrics(t)
			session := newFakeRunSession()
			if tc.event {
				session.emit(worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)})
			}
			switch {
			case tc.terminal != nil:
				session.finish(*tc.terminal, nil)
			case tc.terminalErr != nil:
				session.finish(apprunner.RunTerminal{}, tc.terminalErr)
			}
			reqCtx := context.Background()
			if tc.disconnected {
				reqCtx = canceledRequestContext()
			}

			err := serveRun(
				newFakeStreamContextWithRequest(
					httptest.NewRequest(http.MethodPost, "/v1/workflows/run", nil).WithContext(reqCtx),
					tc.writer),
				newTestDelivery(runner, reqCtx, tc.mode, session),
			)

			require.NoError(t, err)
			require.Equal(t, map[string]int64{tc.wantDelivery: 1}, deliveryOutcomes(t, reader))
			require.ErrorIs(t, session.cancelCause(), tc.wantCancelCause,
				"a run nothing reads any more must be told to stop delivering")
		})
	}
}

func TestServeRunCancelsWhenTheResponseCannotStream(t *testing.T) {
	runner, reader := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()

	err := serveRun(
		newFakeStreamContext(&unflushableWriter{}),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.True(t, session.canceled())
	require.Equal(t, map[string]int64{"write_failed": 1}, deliveryOutcomes(t, reader))
}

func TestStreamRunStopsWritingAfterFailure(t *testing.T) {
	cases := []struct {
		name   string
		writer *failingSSEWriter
	}{
		{name: "write failure", writer: &failingSSEWriter{writeErr: errSSEWrite}},
		{name: "flush failure", writer: &failingSSEWriter{flushErr: errSSEFlush}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := newTestRunner(t)
			session := newFakeRunSession()
			session.emit(worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{}`)})

			err := streamRun(
				newFakeStreamContext(tc.writer),
				newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
			)

			require.NoError(t, err, "a post-commit stream failure must not surface as a handler error")
			require.Equal(t, 1, tc.writer.writes, "no further bytes may be attempted after the failure")
			require.LessOrEqual(t, tc.writer.flushes, 1, "no further flush may be attempted after the failure")
		})
	}
}

func TestStreamRunArmsRollingWriteDeadlinePerFrame(t *testing.T) {
	runner := newTestRunner(t)
	session := newFakeRunSession()
	session.emit(worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"a":1}`)})
	session.emit(worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"a":2}`)})
	session.finish(successTerminal(`{"event":"workflow_finished"}`), nil)
	writer := &deadlineRecordingWriter{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now()

	err := streamRun(
		newFakeStreamContext(writer),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Len(t, writer.deadlines, 5,
		"one armed deadline per frame, the opening ping included, plus the final clear")
	for _, deadline := range writer.deadlines[:4] {
		require.False(t, deadline.Before(start.Add(streamWriteTimeout)),
			"every frame must arm a fresh rolling deadline")
	}
	require.True(t, writer.deadlines[4].IsZero(), "the stream must clear the deadline before returning")
	require.Contains(t, writer.Body.String(), `"event":"workflow_finished"`)
}

func TestStreamRunContinuesWhenWriteDeadlineUnsupported(t *testing.T) {
	logs := captureServerLogs(t)
	runner := newTestRunner(t)
	session := newFakeRunSession()
	session.emit(worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"a":1}`)})
	session.emit(worker.Event{Kind: "text_chunk", PublicPayload: json.RawMessage(`{"a":2}`)})
	session.finish(successTerminal(`{"event":"workflow_finished"}`), nil)
	writer := &deadlineRecordingWriter{
		ResponseRecorder: httptest.NewRecorder(),
		deadlineErr:      http.ErrNotSupported,
	}

	err := streamRun(
		newFakeStreamContext(writer),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Equal(t, 1, writer.deadlineCalls, "an unsupported deadline is probed once, not per frame")
	require.Contains(t, writer.Body.String(), `"event":"workflow_finished"`,
		"the stream keeps delivering without deadlines")
	logRecord := requireSingleServerLog(t, logs)
	require.Equal(t, "WARN", logRecord["level"])
	require.Equal(t, "apprunner sse stream cannot arm write deadlines", logRecord["msg"])
}

func TestBlockRunMissingTerminalReturnsInternalError(t *testing.T) {
	logs := captureServerLogs(t)
	runner := newTestRunner(t)
	session := newFakeRunSession()
	session.finish(apprunner.RunTerminal{}, apprunner.ErrRunNoTerminal)

	srv := kratoshttp.NewServer()
	route := srv.Route("/")
	route.POST("/blocking", func(ctx kratoshttp.Context) error {
		return serveRun(ctx, newTestDelivery(runner, ctx.Request().Context(), apprunner.ResponseModeBlocking, session))
	})

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/blocking", nil))

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	var body difyapi.Error
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, "internal_error", body.Code)
	require.Equal(t, internalErrorMessage, body.Message)
	require.NotContains(t, rec.Body.String(), apprunner.ErrRunNoTerminal.Error())

	logRecord := requireSingleServerLog(t, logs)
	require.Equal(t, "internal_error", logRecord["code"])
	require.Equal(t, float64(http.StatusInternalServerError), logRecord["status"])
	require.Equal(t, apprunner.ErrRunNoTerminal.Error(), logRecord["error"])
}

func TestStreamRunMissingTerminalEmitsDifyInternalError(t *testing.T) {
	runner, reader := newTestRunnerWithMetrics(t)
	logs := captureServerLogs(t)
	session := newFakeRunSession()
	session.finish(apprunner.RunTerminal{}, apprunner.ErrRunNoTerminal)
	writer := &deadlineRecordingWriter{ResponseRecorder: httptest.NewRecorder()}

	err := streamRun(
		newFakeStreamContext(writer),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Contains(t, writer.Body.String(), `"event":"error"`)
	require.Contains(t, writer.Body.String(), `"workflow_run_id":"`+testRunID+`"`)
	require.Contains(t, writer.Body.String(), `"code":"internal_server_error"`)
	require.Contains(t, writer.Body.String(), `"status":500`)
	require.Contains(t, writer.Body.String(), `"message":"Internal Server Error, please contact support."`)
	require.NotContains(t, writer.Body.String(), apprunner.ErrRunNoTerminal.Error())
	require.Equal(t, map[string]int64{"completed": 1}, deliveryOutcomes(t, reader))

	logRecord := requireSingleServerLog(t, logs)
	require.Equal(t, "ERROR", logRecord["level"])
	require.Equal(t, "apprunner stream ended without worker terminal", logRecord["msg"])
	require.Equal(t, apprunner.ErrRunNoTerminal.Error(), logRecord["error"])
}

func ptr[T any](value T) *T { return &value }

type fakeRunSession struct {
	events   chan apprunner.Event
	done     chan struct{}
	terminal apprunner.RunTerminal
	err      error

	mu         sync.Mutex
	canceledBy error
}

func newFakeRunSession() *fakeRunSession {
	return &fakeRunSession{
		events: make(chan apprunner.Event, 4),
		done:   make(chan struct{}),
	}
}

func (s *fakeRunSession) emit(event apprunner.Event) {
	s.events <- event
}

func (s *fakeRunSession) finish(terminal apprunner.RunTerminal, err error) {
	close(s.events)
	s.terminal, s.err = terminal, err
	close(s.done)
}

func (s *fakeRunSession) WorkflowRunID() string { return testRunID }

func (s *fakeRunSession) Events() <-chan apprunner.Event { return s.events }

func (s *fakeRunSession) Wait(ctx context.Context) (apprunner.RunTerminal, error) {
	select {
	case <-s.done:
		return s.terminal, s.err
	case <-ctx.Done():
		return apprunner.RunTerminal{}, ctx.Err()
	}
}

func (s *fakeRunSession) Cancel(cause error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.canceledBy == nil {
		s.canceledBy = cause
	}
}

func (s *fakeRunSession) canceled() bool {
	return s.cancelCause() != nil
}

func (s *fakeRunSession) cancelCause() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canceledBy
}

type unflushableWriter struct {
	header http.Header
	status int
}

func (w *unflushableWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *unflushableWriter) Write(data []byte) (int, error) { return len(data), nil }

func (w *unflushableWriter) WriteHeader(statusCode int) { w.status = statusCode }

type failingSSEWriter struct {
	header   http.Header
	writeErr error
	flushErr error
	status   int
	writes   int
	flushes  int
}

func (w *failingSSEWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *failingSSEWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.writeErr != nil {
		return 0, w.writeErr
	}
	return len(data), nil
}

func (w *failingSSEWriter) WriteHeader(statusCode int) {
	w.status = statusCode
}

func (w *failingSSEWriter) Flush() {}

func (w *failingSSEWriter) FlushError() error {
	w.flushes++
	return w.flushErr
}

type deadlineRecordingWriter struct {
	*httptest.ResponseRecorder
	deadlineErr error

	deadlineCalls int
	deadlines     []time.Time
}

func (w *deadlineRecordingWriter) SetWriteDeadline(deadline time.Time) error {
	w.deadlineCalls++
	if w.deadlineErr != nil {
		return w.deadlineErr
	}
	w.deadlines = append(w.deadlines, deadline)
	return nil
}

type fakeStreamContext struct {
	context.Context
	req  *http.Request
	resp http.ResponseWriter
}

func newFakeStreamContext(resp http.ResponseWriter) *fakeStreamContext {
	req := httptest.NewRequest(http.MethodPost, "/v1/workflows/run", nil)
	return newFakeStreamContextWithRequest(req, resp)
}

func newFakeStreamContextWithRequest(req *http.Request, resp http.ResponseWriter) *fakeStreamContext {
	return &fakeStreamContext{
		Context: req.Context(),
		req:     req,
		resp:    resp,
	}
}

func (c *fakeStreamContext) Vars() url.Values  { return nil }
func (c *fakeStreamContext) Query() url.Values { return nil }
func (c *fakeStreamContext) Form() url.Values  { return nil }
func (c *fakeStreamContext) Header() http.Header {
	return c.req.Header
}
func (c *fakeStreamContext) Request() *http.Request {
	return c.req
}
func (c *fakeStreamContext) Response() http.ResponseWriter {
	return c.resp
}
func (c *fakeStreamContext) Middleware(h middleware.Handler) middleware.Handler {
	return h
}
func (c *fakeStreamContext) Bind(any) error     { return nil }
func (c *fakeStreamContext) BindVars(any) error { return nil }
func (c *fakeStreamContext) BindQuery(any) error {
	return nil
}
func (c *fakeStreamContext) BindForm(any) error { return nil }
func (c *fakeStreamContext) Returns(any, error) error {
	return nil
}
func (c *fakeStreamContext) Result(int, any) error {
	return nil
}
func (c *fakeStreamContext) JSON(code int, _ any) error {
	c.resp.WriteHeader(code)
	return nil
}
func (c *fakeStreamContext) XML(int, any) error {
	return nil
}
func (c *fakeStreamContext) String(int, string) error {
	return nil
}
func (c *fakeStreamContext) Blob(code int, contentType string, data []byte) error {
	c.resp.Header().Set("Content-Type", contentType)
	c.resp.WriteHeader(code)
	_, err := c.resp.Write(data)
	return err
}
func (c *fakeStreamContext) Stream(code int, _ string, rd io.Reader) error {
	c.resp.WriteHeader(code)
	_, err := io.Copy(c.resp, rd)
	return err
}
func (c *fakeStreamContext) Reset(resp http.ResponseWriter, req *http.Request) {
	c.resp = resp
	c.req = req
	c.Context = req.Context()
}
