package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

const (
	headerTraceID        = "X-Trace-Id"
	headerTraceSessionID = "X-Trace-Session-Id"

	queryTraceID        = "trace_id"
	queryTraceSessionID = "trace_session_id"

	traceSessionIDMaxLength = 200
)

var traceIDPattern = regexp.MustCompile(`^[a-zA-Z0-9\-_]{1,128}$`)

var (
	errTraceSessionIDMustBeString  = errors.New("trace_session_id must be a string")
	errTraceSessionIDInvalidLength = errors.New(
		"trace_session_id must be 1 to 200 characters after trimming",
	)
)

// Precedence: header, then query, then body. An id that fails validation is
// treated as absent rather than rejected.
func resolveTraceID(req *http.Request, bodyTraceID string) string {
	for _, candidate := range []string{
		req.Header.Get(headerTraceID),
		req.URL.Query().Get(queryTraceID),
		bodyTraceID,
	} {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" && traceIDPattern.MatchString(candidate) {
			return candidate
		}
	}
	return ""
}

// Only the highest-priority source present is considered, and an invalid value is
// a bad request instead of being silently dropped.
func resolveTraceSessionID(req *http.Request, body json.RawMessage) (string, error) {
	if values, ok := req.Header[http.CanonicalHeaderKey(headerTraceSessionID)]; ok {
		value := ""
		if len(values) > 0 {
			value = values[0]
		}
		return validateTraceSessionID(value)
	}
	if query := req.URL.Query(); query.Has(queryTraceSessionID) {
		return validateTraceSessionID(query.Get(queryTraceSessionID))
	}
	if body == nil {
		return "", nil
	}
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return "", errTraceSessionIDMustBeString
	}
	stringValue, ok := value.(string)
	if !ok {
		return "", errTraceSessionIDMustBeString
	}
	return validateTraceSessionID(stringValue)
}

func validateTraceSessionID(value string) (string, error) {
	normalized := strings.TrimSpace(value)
	if normalized == "" || len(normalized) > traceSessionIDMaxLength {
		return "", errTraceSessionIDInvalidLength
	}
	return normalized, nil
}
