package difyid

import (
	"encoding/hex"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

var goldenVectors = []struct {
	name     string
	uuid     string
	traceHex string
	spanHex  string
}{
	{
		name:     "standard uuid",
		uuid:     "123e4567-e89b-12d3-a456-426614174000",
		traceHex: "123e4567e89b12d3a456426614174000",
		spanHex:  "a456426614174000",
	},
	{
		name:     "zero lower 64 bits forced to one",
		uuid:     "00000000-0000-0001-0000-000000000000",
		traceHex: "00000000000000010000000000000000",
		spanHex:  "0000000000000001",
	},
}

func TestTraceIDHex(t *testing.T) {
	for _, v := range goldenVectors {
		t.Run(v.name, func(t *testing.T) {
			if got := TraceIDHex(v.uuid); got != v.traceHex {
				t.Fatalf("TraceIDHex(%q) = %q, want %q", v.uuid, got, v.traceHex)
			}
		})
	}
}

func TestSpanIDHex(t *testing.T) {
	for _, v := range goldenVectors {
		t.Run(v.name, func(t *testing.T) {
			if got := SpanIDHex(v.uuid); got != v.spanHex {
				t.Fatalf("SpanIDHex(%q) = %q, want %q", v.uuid, got, v.spanHex)
			}
		})
	}
}

func TestHex_AlreadyHexNormalizedToLowercase(t *testing.T) {
	if got := TraceIDHex("123E4567E89B12D3A456426614174000"); got != "123e4567e89b12d3a456426614174000" {
		t.Fatalf("TraceIDHex(upper) = %q, want lowercase", got)
	}
	if got := TraceIDHex("123e4567e89b12d3a456426614174000"); got != "123e4567e89b12d3a456426614174000" {
		t.Fatalf("TraceIDHex(lower passthrough) = %q", got)
	}
	if got := SpanIDHex("A456426614174000"); got != "a456426614174000" {
		t.Fatalf("SpanIDHex(upper) = %q, want lowercase", got)
	}
}

func TestHex_EmptyOrInvalidReturnsEmpty(t *testing.T) {
	for _, in := range []string{"", "not-a-uuid", "zzz"} {
		if got := TraceIDHex(in); got != "" {
			t.Fatalf("TraceIDHex(%q) = %q, want empty", in, got)
		}
		if got := SpanIDHex(in); got != "" {
			t.Fatalf("SpanIDHex(%q) = %q, want empty", in, got)
		}
	}
}

func TestPrefixedBusinessID_DerivesSameAsBareUUID(t *testing.T) {
	const bare = "aa7afc7d-0aba-4757-91cd-a2b725564bb1"
	for _, prefixed := range []string{"wr_" + bare, "task_" + bare, "req_" + bare} {
		if got, want := TraceIDHex(prefixed), TraceIDHex(bare); got != want || got == "" {
			t.Fatalf("TraceIDHex(%q) = %q, want %q (= bare uuid)", prefixed, got, want)
		}
		if got, want := SpanIDHex(prefixed), SpanIDHex(bare); got != want || got == "" {
			t.Fatalf("SpanIDHex(%q) = %q, want %q (= bare uuid)", prefixed, got, want)
		}
	}
	if got := TraceIDHex("wr_not-a-uuid"); got != "" {
		t.Fatalf("TraceIDHex(garbage tail) = %q, want empty", got)
	}
}

func TestOtelTypeOutletsMatchHex(t *testing.T) {
	u := "123e4567-e89b-12d3-a456-426614174000"

	tid, err := TraceID(u)
	if err != nil {
		t.Fatalf("TraceID(%q) error: %v", u, err)
	}
	if got := hex.EncodeToString(tid[:]); got != TraceIDHex(u) {
		t.Fatalf("TraceID bytes %q != TraceIDHex %q", got, TraceIDHex(u))
	}
	if want, _ := trace.TraceIDFromHex(TraceIDHex(u)); tid != want {
		t.Fatalf("TraceID %v != trace.TraceIDFromHex %v", tid, want)
	}

	sid, err := SpanID(u)
	if err != nil {
		t.Fatalf("SpanID(%q) error: %v", u, err)
	}
	if got := hex.EncodeToString(sid[:]); got != SpanIDHex(u) {
		t.Fatalf("SpanID bytes %q != SpanIDHex %q", got, SpanIDHex(u))
	}

	tb, ok := TraceIDHexBytes(TraceIDHex(u))
	if !ok || len(tb) != 16 || hex.EncodeToString(tb) != TraceIDHex(u) {
		t.Fatalf("TraceIDHexBytes round-trip failed: ok=%v bytes=%x", ok, tb)
	}
	sb, ok := SpanIDHexBytes(SpanIDHex(u))
	if !ok || len(sb) != 8 || hex.EncodeToString(sb) != SpanIDHex(u) {
		t.Fatalf("SpanIDHexBytes round-trip failed: ok=%v bytes=%x", ok, sb)
	}
}

func TestOtelTypeOutlets_ErrorOnEmptyOrInvalid(t *testing.T) {
	for _, in := range []string{"", "not-a-uuid"} {
		if _, err := TraceID(in); err == nil {
			t.Fatalf("TraceID(%q) want error", in)
		}
		if _, err := SpanID(in); err == nil {
			t.Fatalf("SpanID(%q) want error", in)
		}
	}
}

func TestHexBytes_RejectsWrongLength(t *testing.T) {
	if _, ok := TraceIDHexBytes("abcd"); ok {
		t.Fatal("TraceIDHexBytes should reject short input")
	}
	if _, ok := SpanIDHexBytes("123e4567e89b12d3a456426614174000"); ok {
		t.Fatal("SpanIDHexBytes should reject 32-hex (trace-length) input")
	}
}

func TestSpanContext_MatchesOutletsFromOneParse(t *testing.T) {
	for _, v := range goldenVectors {
		t.Run(v.name, func(t *testing.T) {
			tid, sid, err := SpanContext(v.uuid)
			if err != nil {
				t.Fatalf("SpanContext(%q): %v", v.uuid, err)
			}
			if got := hex.EncodeToString(tid[:]); got != v.traceHex {
				t.Fatalf("trace id = %q, want %q", got, v.traceHex)
			}
			if got := hex.EncodeToString(sid[:]); got != v.spanHex {
				t.Fatalf("span id = %q, want %q", got, v.spanHex)
			}
		})
	}
	for _, in := range []string{"", "not-a-uuid"} {
		if _, _, err := SpanContext(in); err == nil {
			t.Fatalf("SpanContext(%q) want error", in)
		}
	}
}
