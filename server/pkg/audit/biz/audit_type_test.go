package biz

import (
	"bytes"
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/util/log"
	"github.com/stretchr/testify/require"
)

func TestLogEntryLoggingMasksUserName(t *testing.T) {
	const token = "test-admin-key-0123456789"
	var output bytes.Buffer

	log.NewLogger(log.WithWriter(&output)).Error("failed", "entry", &LogEntry{Path: "/console/api/apps", UserName: token})

	require.NotContains(t, output.String(), token)
	require.Contains(t, output.String(), `"UserName":"test****6789"`)
	require.Contains(t, output.String(), `"Path":"/console/api/apps"`)
}

func TestMaskedUserName(t *testing.T) {
	for name, tc := range map[string]struct{ token, want string }{
		"empty":            {"", "************"},
		"short":            {"short-key", "************"},
		"longest hidden":   {"123456789012", "************"},
		"shortest partial": {"1234567890123", "1234****0123"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.want, (&LogEntry{UserName: tc.token}).MaskedUserName())
		})
	}
}
