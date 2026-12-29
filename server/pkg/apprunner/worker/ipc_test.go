package worker

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var sensitiveWorkerLogCases = []struct {
	name  string
	line  string
	value string
}{
	{"access_token", "access_token=placeholder-value-1", "placeholder-value-1"},
	{"authorization", "authorization=placeholder-value-2", "placeholder-value-2"},
	{"authorization bearer", "Authorization: Bearer placeholder-value-bearer", "placeholder-value-bearer"},
	{"authorization json", `{"authorization":"Bearer placeholder-value-auth-json"}`, "placeholder-value-auth-json"},
	{"bare bearer", "upstream rejected Bearer placeholder-value-raw", "placeholder-value-raw"},
	{"token", "token=placeholder-value-3", "placeholder-value-3"},
	{"api_key", "api_key=placeholder-value-4", "placeholder-value-4"},
	{"api-key hyphen", "api-key=placeholder-value-5", "placeholder-value-5"},
	{"apikey", "apikey=placeholder-value-6", "placeholder-value-6"},
	{"secret", "secret=placeholder-value-7", "placeholder-value-7"},
	{"password", "password=placeholder-value-8", "placeholder-value-8"},
	{"bearer", "bearer=placeholder-value-9", "placeholder-value-9"},
	{"grant", "grant=placeholder-value-grant", "placeholder-value-grant"},
	{"grant json", `{"grant":"placeholder-value-grant-json"}`, "placeholder-value-grant-json"},
	{"json", `{"api_key":"placeholder-value-json"}`, "placeholder-value-json"},
	{"escaped json prefix", `{\"api_key\":\"placeholder-value-escaped\\\"tail\"}`, "placeholder-value-escaped"},
	{"escaped json suffix", `{\"api_key\":\"placeholder-value-escaped\\\"tail\"}`, "tail"},
	{"python repr", `{'token': 'placeholder-value-python'}`, "placeholder-value-python"},
}

func TestSanitizeWorkerLogMessage(t *testing.T) {
	for _, tc := range sensitiveWorkerLogCases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeWorkerLogMessage(tc.line)
			require.Contains(t, got, "[REDACTED]")
			require.NotContains(t, got, tc.value)
			require.NotEqual(t, "[REDACTED]", got)
		})
	}
}

func TestSanitizeWorkerLogMessagePreservesNonSensitiveText(t *testing.T) {
	const line = "workflow_id=workflow-1 token_count=12 status=failed"
	require.Equal(t, line, sanitizeWorkerLogMessage(line))
}

func TestLogPipe_RedactsSensitiveTokens(t *testing.T) {
	for _, tc := range sensitiveWorkerLogCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&buf, nil))
			logPipe(logger, strings.NewReader(tc.line+"\n"), "stderr", 1)
			out := buf.String()
			require.Contains(t, out, "[REDACTED]")
			require.NotContains(t, out, tc.value)
		})
	}
}

func TestLogPipe_ContinuesAfterOversizedLine(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	input := strings.Repeat("x", processLogLineLimit) + "discarded-tail\nsentinel\n"

	logPipe(logger, strings.NewReader(input), "stderr", 1)

	out := buf.String()
	require.Contains(t, out, "sentinel")
	require.Contains(t, out, "process log line exceeded limit")
	require.NotContains(t, out, "discarded-tail")
}
