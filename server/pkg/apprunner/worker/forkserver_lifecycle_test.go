package worker

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestScanForkServerStdout_RedactsSensitiveTokens(t *testing.T) {
	for _, tc := range sensitiveWorkerLogCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))
			ready := make(chan struct{}, 1)

			scanForkServerStdout(logger, strings.NewReader(tc.line+"\n"), ready)

			out := buf.String()
			require.Contains(t, out, "[REDACTED]")
			require.NotContains(t, out, tc.value)
		})
	}
}

func TestScanForkServerStdout_ReadySignalNotLogged(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	ready := make(chan struct{}, 1)

	scanForkServerStdout(logger, strings.NewReader("FORK_SERVER_READY\n"), ready)

	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("ready signal not sent for FORK_SERVER_READY line")
	}
	require.Empty(t, buf.String(), "the ready sentinel line must not be logged")
}

func TestScanForkServerStdout_NonSensitiveLinePassesThrough(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	ready := make(chan struct{}, 1)

	scanForkServerStdout(logger, strings.NewReader("worker started ok\n"), ready)

	require.Contains(t, buf.String(), "worker started ok")
}

func TestScanForkServerStdout_ContinuesAfterOversizedLine(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	ready := make(chan struct{}, 1)
	input := strings.Repeat("x", processLogLineLimit) + "discarded-tail\nFORK_SERVER_READY\n"

	scanForkServerStdout(logger, strings.NewReader(input), ready)

	select {
	case <-ready:
	default:
		t.Fatal("ready signal not sent after oversized line")
	}
	require.Contains(t, buf.String(), "process log line exceeded limit")
	require.NotContains(t, buf.String(), "discarded-tail")
}
