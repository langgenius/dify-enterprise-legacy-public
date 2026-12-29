package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func requestWith(target string, headers map[string]string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, nil)
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	return req
}

func TestResolveTraceIDPrefersHeaderThenQueryThenBody(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		target  string
		headers map[string]string
		body    string
		want    string
	}{
		{
			name:    "header wins over query and body",
			target:  "/v1/workflows/run?trace_id=from-query",
			headers: map[string]string{headerTraceID: "from-header"},
			body:    "from-body",
			want:    "from-header",
		},
		{
			name:   "query wins over body",
			target: "/v1/workflows/run?trace_id=from-query",
			body:   "from-body",
			want:   "from-query",
		},
		{
			name:   "body is the fallback",
			target: "/v1/workflows/run",
			body:   "from-body",
			want:   "from-body",
		},
		{
			name:   "absent everywhere",
			target: "/v1/workflows/run",
			want:   "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, resolveTraceID(requestWith(tt.target, tt.headers), tt.body))
		})
	}
}

func TestResolveTraceIDDropsInvalidValuesInsteadOfFailing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		value string
	}{
		{name: "spaces", value: "has space"},
		{name: "slash", value: "a/b"},
		{name: "too long", value: strings.Repeat("a", 129)},
		{name: "empty", value: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req := requestWith("/v1/workflows/run", map[string]string{headerTraceID: tt.value})
			require.Empty(t, resolveTraceID(req, ""))
		})
	}

	require.Equal(t, strings.Repeat("a", 128),
		resolveTraceID(requestWith("/v1/workflows/run", nil), strings.Repeat("a", 128)),
		"128 characters is the documented maximum")
	require.Equal(t, "a-b_C9", resolveTraceID(requestWith("/v1/workflows/run", nil), "a-b_C9"))
}

func TestResolveTraceIDFallsThroughWhenAHigherSourceIsInvalid(t *testing.T) {
	t.Parallel()

	req := requestWith("/v1/workflows/run?trace_id=good-query", map[string]string{
		headerTraceID: "bad value",
	})

	require.Equal(t, "good-query", resolveTraceID(req, ""))
}

func TestResolveTraceSessionIDPrecedence(t *testing.T) {
	t.Parallel()

	req := requestWith("/v1/workflows/run?trace_session_id=from-query", map[string]string{
		headerTraceSessionID: "from-header",
	})
	body := json.RawMessage(`"from-body"`)
	got, err := resolveTraceSessionID(req, body)
	require.NoError(t, err)
	require.Equal(t, "from-header", got)

	got, err = resolveTraceSessionID(requestWith("/v1/workflows/run?trace_session_id=from-query", nil), body)
	require.NoError(t, err)
	require.Equal(t, "from-query", got)

	got, err = resolveTraceSessionID(requestWith("/v1/workflows/run", nil), body)
	require.NoError(t, err)
	require.Equal(t, "from-body", got)

	got, err = resolveTraceSessionID(requestWith("/v1/workflows/run", nil), nil)
	require.NoError(t, err)
	require.Empty(t, got, "absent everywhere is not an error")
}

func TestResolveTraceSessionIDRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	for name, value := range map[string]string{
		"blank":    "   ",
		"too long": strings.Repeat("a", 201),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			req := requestWith("/v1/workflows/run", map[string]string{headerTraceSessionID: value})
			_, err := resolveTraceSessionID(req, nil)
			require.ErrorIs(t, err, errTraceSessionIDInvalidLength)
		})
	}

	req := requestWith("/v1/workflows/run", map[string]string{
		headerTraceSessionID: strings.Repeat("a", 200),
	})
	got, err := resolveTraceSessionID(req, nil)
	require.NoError(t, err, "200 characters is the documented maximum")
	require.Len(t, got, 200)
}

func TestResolveTraceSessionIDOnlyValidatesTheHighestPrioritySource(t *testing.T) {
	t.Parallel()

	body := json.RawMessage(`"valid-body-session"`)
	req := requestWith("/v1/workflows/run", map[string]string{headerTraceSessionID: "  "})

	_, err := resolveTraceSessionID(req, body)

	require.ErrorIs(t, err, errTraceSessionIDInvalidLength)
}

func TestResolveTraceSessionIDRejectsNonStringBodyValues(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]json.RawMessage{
		"null":    json.RawMessage(`null`),
		"number":  json.RawMessage(`42`),
		"object":  json.RawMessage(`{}`),
		"boolean": json.RawMessage(`true`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := resolveTraceSessionID(requestWith("/v1/workflows/run", nil), body)
			require.ErrorIs(t, err, errTraceSessionIDMustBeString)
		})
	}
}

func TestResolveTraceSessionIDIgnoresInvalidLowerPriorityBody(t *testing.T) {
	t.Parallel()

	body := json.RawMessage(`null`)
	got, err := resolveTraceSessionID(
		requestWith("/v1/workflows/run?trace_session_id=from-query", nil),
		body,
	)
	require.NoError(t, err)
	require.Equal(t, "from-query", got)

	got, err = resolveTraceSessionID(
		requestWith("/v1/workflows/run?trace_session_id=ignored", map[string]string{
			headerTraceSessionID: "from-header",
		}),
		body,
	)
	require.NoError(t, err)
	require.Equal(t, "from-header", got)
}

func TestInvokeFromIsNotReadableFromTheRequestBody(t *testing.T) {
	t.Parallel()

	var body workflowRunBody
	require.NoError(t, decodeJSON(`{"inputs":{},"invoke_from":"debugger"}`, &body))
	require.Equal(t, map[string]any{}, body.Inputs)
}

func decodeJSON(raw string, target any) error {
	return json.Unmarshal([]byte(raw), target)
}
