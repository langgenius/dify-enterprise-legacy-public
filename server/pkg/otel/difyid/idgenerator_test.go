package difyid

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/trace"
)

func TestIDGenerator_ReturnsPinnedIDs(t *testing.T) {
	wantTrace, wantSpan, err := SpanContext("11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatalf("SpanContext: %v", err)
	}

	ctx := ContextWithIDs(context.Background(), wantTrace, wantSpan)
	gotTrace, gotSpan := IDGenerator{}.NewIDs(ctx)
	if gotTrace != wantTrace || gotSpan != wantSpan {
		t.Fatalf("NewIDs = %v/%v, want %v/%v", gotTrace, gotSpan, wantTrace, wantSpan)
	}

	childSpan, err := SpanID("22222222-2222-4222-8222-222222222222")
	if err != nil {
		t.Fatalf("SpanID: %v", err)
	}
	if got := (IDGenerator{}).NewSpanID(ContextWithSpanID(context.Background(), childSpan), wantTrace); got != childSpan {
		t.Fatalf("NewSpanID = %v, want %v", got, childSpan)
	}
}

func TestIDGenerator_FallsBackToRandom(t *testing.T) {
	ctx := context.Background()
	firstTrace, firstSpan := IDGenerator{}.NewIDs(ctx)
	secondTrace, secondSpan := IDGenerator{}.NewIDs(ctx)

	for _, id := range []trace.TraceID{firstTrace, secondTrace} {
		if !id.IsValid() {
			t.Fatalf("unpinned trace id %v is not valid", id)
		}
	}
	for _, id := range []trace.SpanID{firstSpan, secondSpan} {
		if !id.IsValid() {
			t.Fatalf("unpinned span id %v is not valid", id)
		}
	}
	if firstTrace == secondTrace || firstSpan == secondSpan {
		t.Fatal("unpinned ids must not repeat")
	}
	if got := (IDGenerator{}).NewSpanID(ctx, firstTrace); !got.IsValid() {
		t.Fatalf("unpinned NewSpanID = %v, want a valid id", got)
	}
}

// A half-pinned context must not produce an invalid root: NewIDs needs both ids.
func TestIDGenerator_IgnoresIncompletePin(t *testing.T) {
	spanID, err := SpanID("22222222-2222-4222-8222-222222222222")
	if err != nil {
		t.Fatalf("SpanID: %v", err)
	}
	traceID, gotSpan := IDGenerator{}.NewIDs(ContextWithSpanID(context.Background(), spanID))
	if !traceID.IsValid() {
		t.Fatalf("trace id %v is not valid", traceID)
	}
	if gotSpan == spanID {
		t.Fatal("NewIDs must not adopt a span-only pin; the trace id would be unrelated")
	}
}
