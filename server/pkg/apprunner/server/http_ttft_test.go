package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	apprunner "github.com/langgenius/dify-enterprise/pkg/apprunner"
	"github.com/langgenius/dify-enterprise/pkg/apprunner/worker"
	"github.com/stretchr/testify/require"
)

func TestStreamRunWithoutAnswerTextRecordsNoTTFT(t *testing.T) {
	runner, reader := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	session.emit(worker.Event{Kind: "node_started", PublicPayload: json.RawMessage(`{}`)})
	session.finish(successTerminal(`{"event":"workflow_finished"}`), nil)

	err := streamRun(
		newFakeStreamContext(httptest.NewRecorder()),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
	)

	require.NoError(t, err)
	require.Zero(t, ttftObservationCount(t, reader), "a run with no answer text must not fall back to total duration")
}

func TestBlockRunRecordsNoTTFT(t *testing.T) {
	runner, reader := newTestRunnerWithMetrics(t)
	session := newFakeRunSession()
	session.finish(successTerminal(`{"data":{"status":"succeeded"}}`), nil)

	err := blockRun(
		newFakeStreamContext(httptest.NewRecorder()),
		newTestDelivery(runner, context.Background(), apprunner.ResponseModeBlocking, session),
	)

	require.NoError(t, err)
	require.Zero(t, ttftObservationCount(t, reader), "blocking has no first token to measure")
}

// A workflow run streams its answer as text_chunk and a chat turn as message.
func TestStreamRunAnswerFramesRecordOneTTFT(t *testing.T) {
	for _, kind := range []string{"text_chunk", "message"} {
		t.Run(kind, func(t *testing.T) {
			runner, reader := newTestRunnerWithMetrics(t)
			session := newFakeRunSession()
			session.emit(worker.Event{Kind: kind, PublicPayload: json.RawMessage(`{}`)})
			session.emit(worker.Event{Kind: kind, PublicPayload: json.RawMessage(`{}`)})
			session.finish(successTerminal(`{"event":"workflow_finished"}`), nil)

			err := streamRun(
				newFakeStreamContext(httptest.NewRecorder()),
				newTestDelivery(runner, context.Background(), apprunner.ResponseModeStreaming, session),
			)

			require.NoError(t, err)
			require.EqualValues(t, 1, ttftObservationCount(t, reader), "exactly one observation, at the first answer frame")
		})
	}
}
