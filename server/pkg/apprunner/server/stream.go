package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	kratoshttp "github.com/go-kratos/kratos/v3/transport/http"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/telemetry"
)

func streamRun(ctx kratoshttp.Context, delivery *runDelivery) error {
	resp := ctx.Response()
	resp.Header().Set("Content-Type", "text/event-stream")
	resp.Header().Set("Cache-Control", "no-cache")
	resp.Header().Set("Connection", "keep-alive")

	if !responseSupportsFlush(resp) {
		delivery.observeDelivery(telemetry.DeliveryWriteFailed)
		return writeWorkflowError(ctx, http.StatusInternalServerError,
			"stream_not_supported", "response writer does not support streaming")
	}
	session := delivery.session
	controller := http.NewResponseController(resp)
	// The server runs with no write timeout at all, so every write arms its own
	// rolling deadline: a client that stops reading fails the write instead of
	// pinning the handler forever.
	deadlineSupported := true
	defer func() {
		// A deadline left armed would poison the next response on a reused
		// keep-alive connection.
		if deadlineSupported {
			_ = controller.SetWriteDeadline(time.Time{})
		}
	}()
	armWriteDeadline := func() error {
		if !deadlineSupported {
			return nil
		}
		err := controller.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
		if errors.Is(err, http.ErrNotSupported) {
			deadlineSupported = false
			slog.Warn("apprunner sse stream cannot arm write deadlines",
				"deployment_id", delivery.target.DeploymentID,
				"revision_id", delivery.target.RevisionID,
				"workflow_run_id", session.WorkflowRunID(),
			)
			return nil
		}
		return err
	}
	// An SSE frame is only delivered once flushed, so the two always travel together.
	emit := func(payload json.RawMessage) error {
		if err := armWriteDeadline(); err != nil {
			return err
		}
		if err := writeSSE(resp, payload); err != nil {
			return err
		}
		return controller.Flush()
	}
	emitWorkflowError := func(event workflowErrorEvent) error {
		payload, err := json.Marshal(event)
		if err != nil {
			return err
		}
		return emit(payload)
	}
	emitPing := func() error {
		if err := armWriteDeadline(); err != nil {
			return err
		}
		if err := writePing(resp); err != nil {
			return err
		}
		return controller.Flush()
	}
	// Once any SSE bytes are written the response is committed to a 200: returning
	// err here would make kratos's error encoder append a raw JSON body to the
	// stream, so the failure is logged and swallowed instead.
	failStream := func(err error) error {
		session.Cancel(err)
		delivery.observeDelivery(telemetry.DeliveryWriteFailed)
		slog.Error("apprunner sse stream write failed",
			"deployment_id", delivery.target.DeploymentID,
			"revision_id", delivery.target.RevisionID,
			"workflow_run_id", session.WorkflowRunID(),
			"error", err,
		)
		return nil
	}

	reqCtx := ctx.Request().Context()
	// Dify opens every stream with a ping so the connection leaves the pending
	// state before the run has produced anything (apps/streaming_utils.py).
	if err := emitPing(); err != nil {
		return failStream(err)
	}
	pingTicker := time.NewTicker(difyPingInterval)
	defer pingTicker.Stop()

	events := session.Events()
	for events != nil {
		select {
		case <-reqCtx.Done():
			return delivery.clientGone()
		case <-pingTicker.C:
			if err := emitPing(); err != nil {
				return failStream(err)
			}
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if err := emit(event.PublicPayload); err != nil {
				return failStream(err)
			}
			if carriesAnswerText(event.Kind) {
				delivery.firstToken(reqCtx)
			}
		}
	}

	terminal, err := session.Wait(reqCtx)
	switch {
	case errors.Is(err, apprunner.ErrRunNoTerminal):
		slog.Error("apprunner stream ended without worker terminal",
			"deployment_id", delivery.target.DeploymentID,
			"revision_id", delivery.target.RevisionID,
			"workflow_run_id", session.WorkflowRunID(),
			"error", err,
		)
		if emitErr := emitWorkflowError(workflowErrorEvent{
			Event:         "error",
			WorkflowRunID: session.WorkflowRunID(),
			Code:          difyInternalErrorCode,
			Status:        http.StatusInternalServerError,
			Message:       apprunner.DifyInternalErrorMessage,
		}); emitErr != nil {
			return failStream(emitErr)
		}
		delivery.observeDelivery(telemetry.DeliveryCompleted)
		return nil
	case err != nil:
		return delivery.clientGone()
	}

	if terminal.Failure != nil {
		// The runtime failed, not the workflow: Dify reports that as a terminal error
		// frame, keeping workflow_finished for runs that actually executed.
		frame, err := runFailureFrame(terminal)
		if err != nil {
			return failStream(err)
		}
		if err := emit(frame); err != nil {
			return failStream(err)
		}
		delivery.observeDelivery(telemetry.DeliveryCompleted)
		return nil
	}

	if terminal.Preceding != nil {
		if err := emit(terminal.Preceding); err != nil {
			return failStream(err)
		}
	}
	if err := emit(terminal.Payload); err != nil {
		return failStream(err)
	}
	delivery.observeDelivery(telemetry.DeliveryCompleted)
	return nil
}

// writePing writes Dify's keepalive, a named event with no data. A `data: ping`
// frame instead reaches the browser client as a payload it cannot parse, which
// it reports as a truncated message and which costs the turn its task id.
func writePing(w io.Writer) error {
	_, err := io.WriteString(w, "event: ping\n\n")
	return err
}

// carriesAnswerText reports whether a frame delivers the first of the run's
// answer text. A workflow run streams it as text_chunk and a chat turn as
// message, so measuring only one of them leaves that mode without a TTFT.
func carriesAnswerText(kind string) bool {
	return kind == "text_chunk" || kind == "message"
}

func writeSSE(w http.ResponseWriter, payload json.RawMessage) error {
	_, err := fmt.Fprintf(w, "data: %s\n\n", payload)
	return err
}
