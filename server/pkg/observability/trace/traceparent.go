package trace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// W3C Trace Context headers
const (
	TraceparentHeader = "traceparent"
	TracestateHeader  = "tracestate"
)

var traceparentRegex = regexp.MustCompile(`^([0-9a-f]{2})-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$`)

const (
	traceparentVersion = "00"
	traceFlagSampled   = "01"
)

// TraceContext holds W3C trace context information.
type TraceContext struct {
	TraceID  string
	SpanID   string
	ParentID string // The span_id from incoming traceparent (parent of current span)
	Sampled  bool
}

// ParseTraceparent parses a W3C traceparent header value.
// Format: {version}-{trace_id}-{span_id}-{flags}
func ParseTraceparent(header string) (*TraceContext, error) {
	if header == "" {
		return nil, fmt.Errorf("empty traceparent header")
	}

	header = strings.ToLower(header)

	matches := traceparentRegex.FindStringSubmatch(header)
	if matches == nil {
		return nil, fmt.Errorf("invalid traceparent format: %s", header)
	}

	version := matches[1]
	if version == "ff" {
		return nil, fmt.Errorf("invalid traceparent version: %s", version)
	}

	traceID := matches[2]
	parentID := matches[3]
	flags := matches[4]

	if traceID == "00000000000000000000000000000000" {
		return nil, fmt.Errorf("invalid trace_id: all zeros")
	}
	if parentID == "0000000000000000" {
		return nil, fmt.Errorf("invalid parent_id: all zeros")
	}

	sampled := false
	if len(flags) == 2 {
		flagByte, err := hex.DecodeString(flags)
		if err == nil && len(flagByte) == 1 {
			sampled = (flagByte[0] & 0x01) == 0x01
		}
	}

	return &TraceContext{
		TraceID:  traceID,
		ParentID: parentID,
		SpanID:   GenerateSpanID(),
		Sampled:  sampled,
	}, nil
}

// FormatTraceparent formats a TraceContext as a W3C traceparent header value.
func FormatTraceparent(tc *TraceContext) string {
	if tc == nil {
		return ""
	}
	flags := "00"
	if tc.Sampled {
		flags = traceFlagSampled
	}
	return fmt.Sprintf("%s-%s-%s-%s", traceparentVersion, tc.TraceID, tc.SpanID, flags)
}

// GenerateTraceID generates a new random 32-character hex trace ID.
func GenerateTraceID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "00000000000000000000000000000001"
	}
	return hex.EncodeToString(b)
}

// GenerateSpanID generates a new random 16-character hex span ID.
func GenerateSpanID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "0000000000000001"
	}
	return hex.EncodeToString(b)
}

// NewTraceContext creates a new TraceContext with generated IDs.
func NewTraceContext() *TraceContext {
	return &TraceContext{
		TraceID: GenerateTraceID(),
		SpanID:  GenerateSpanID(),
		Sampled: true,
	}
}

// SetTraceparentHeader sets the traceparent header on an HTTP request if trace context exists.
func SetTraceparentHeader(ctx context.Context, header http.Header) {
	traceID := TraceIDFromContext(ctx)
	if traceID == "" {
		return
	}
	tc := &TraceContext{
		TraceID: traceID,
		SpanID:  GenerateSpanID(),
		Sampled: true,
	}
	header.Set(TraceparentHeader, FormatTraceparent(tc))
}

// SetTraceparentHeaderOnMap sets the traceparent header on a map[string]string if trace context exists.
func SetTraceparentHeaderOnMap(ctx context.Context, headers map[string]string) {
	traceID := TraceIDFromContext(ctx)
	if traceID == "" {
		return
	}
	tc := &TraceContext{
		TraceID: traceID,
		SpanID:  GenerateSpanID(),
		Sampled: true,
	}
	headers[TraceparentHeader] = FormatTraceparent(tc)
}
