package difyid

import (
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"
)

const (
	traceIDBytesLen = 16
	spanIDBytesLen  = 8
)

func TraceIDHex(uuidStr string) string {
	if uuidStr == "" {
		return ""
	}
	if len(uuidStr) == traceIDBytesLen*2 && isHex(uuidStr) {
		return strings.ToLower(uuidStr)
	}
	u, err := parseBusinessUUID(uuidStr)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(u[:])
}

func SpanIDHex(uuidStr string) string {
	if uuidStr == "" {
		return ""
	}
	if len(uuidStr) == spanIDBytesLen*2 && isHex(uuidStr) {
		return strings.ToLower(uuidStr)
	}
	u, err := parseBusinessUUID(uuidStr)
	if err != nil {
		return ""
	}
	low := u[8:16]
	if allZero(low) {
		low[len(low)-1] = 1 // OTLP forbids an all-zero span id
	}
	return hex.EncodeToString(low)
}

func TraceIDHexBytes(hexStr string) (b []byte, ok bool) {
	return decodeHexLen(hexStr, traceIDBytesLen)
}

func SpanIDHexBytes(hexStr string) (b []byte, ok bool) {
	return decodeHexLen(hexStr, spanIDBytesLen)
}

func TraceID(uuidStr string) (trace.TraceID, error) {
	b, ok := TraceIDHexBytes(TraceIDHex(uuidStr))
	if !ok {
		return trace.TraceID{}, fmt.Errorf("difyid: cannot derive trace id from %q", uuidStr)
	}
	var tid trace.TraceID
	copy(tid[:], b)
	return tid, nil
}

func SpanID(uuidStr string) (trace.SpanID, error) {
	b, ok := SpanIDHexBytes(SpanIDHex(uuidStr))
	if !ok {
		return trace.SpanID{}, fmt.Errorf("difyid: cannot derive span id from %q", uuidStr)
	}
	var sid trace.SpanID
	copy(sid[:], b)
	return sid, nil
}

func SpanContext(uuidStr string) (trace.TraceID, trace.SpanID, error) {
	tid, err := TraceID(uuidStr)
	if err != nil {
		return trace.TraceID{}, trace.SpanID{}, err
	}
	var sid trace.SpanID
	copy(sid[:], tid[8:16])
	if sid == (trace.SpanID{}) {
		sid[len(sid)-1] = 1 // OTLP forbids an all-zero span id
	}
	return tid, sid, nil
}

func ChildSpanContext(parentUUID, childUUID string) (trace.TraceID, trace.SpanID, error) {
	tid, err := TraceID(parentUUID)
	if err != nil {
		return trace.TraceID{}, trace.SpanID{}, err
	}
	sid, err := SpanID(childUUID)
	if err != nil {
		return trace.TraceID{}, trace.SpanID{}, err
	}
	return tid, sid, nil
}

func decodeHexLen(s string, wantBytes int) (b []byte, ok bool) {
	if len(s) != wantBytes*2 {
		return nil, false
	}
	decoded, err := hex.DecodeString(s)
	if err != nil {
		return nil, false
	}
	return decoded, true
}

func parseBusinessUUID(s string) (uuid.UUID, error) {
	if u, err := uuid.Parse(s); err == nil {
		return u, nil
	}
	if i := strings.LastIndexByte(s, '_'); i >= 0 && i+1 < len(s) {
		if u, err := uuid.Parse(s[i+1:]); err == nil {
			return u, nil
		}
	}
	return uuid.UUID{}, fmt.Errorf("difyid: %q is not a business uuid", s)
}

func isHex(s string) bool {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

func allZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}
