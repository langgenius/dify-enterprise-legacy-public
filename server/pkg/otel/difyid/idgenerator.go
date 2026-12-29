package difyid

import (
	"context"
	"crypto/rand"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// IDGenerator lets a caller decide the ids of the span it is about to start.
//
// Dify names a workflow-run span by the run's own UUID (see SpanContext) so
// that the API, app-runner, and any later backfill all describe the same run
// with the same trace and span id. The OTel Go SDK assigns those ids inside
// StartSpan and exposes exactly one seam for overriding them: the tracer
// provider's IDGenerator. So the emitter pins the wanted ids on the context
// with ContextWithIDs / ContextWithSpanID, and this generator hands them back.
// Every span started without a pin gets a random id, as before.
//
// The pin lives on a context the emitter creates and discards, never on a
// request context, so it cannot bleed into unrelated spans.
type IDGenerator struct{}

var _ sdktrace.IDGenerator = IDGenerator{}

type pinnedIDs struct {
	traceID trace.TraceID
	spanID  trace.SpanID
}

type pinnedIDsKey struct{}

// ContextWithIDs pins both ids, for a span started as a new root.
func ContextWithIDs(ctx context.Context, traceID trace.TraceID, spanID trace.SpanID) context.Context {
	return context.WithValue(ctx, pinnedIDsKey{}, pinnedIDs{traceID: traceID, spanID: spanID})
}

// ContextWithSpanID pins only the span id, for a span that inherits its trace
// id from a parent.
func ContextWithSpanID(ctx context.Context, spanID trace.SpanID) context.Context {
	return context.WithValue(ctx, pinnedIDsKey{}, pinnedIDs{spanID: spanID})
}

func (IDGenerator) NewIDs(ctx context.Context) (trace.TraceID, trace.SpanID) {
	if p, ok := ctx.Value(pinnedIDsKey{}).(pinnedIDs); ok && p.traceID.IsValid() && p.spanID.IsValid() {
		return p.traceID, p.spanID
	}
	return randomTraceID(), randomSpanID()
}

func (IDGenerator) NewSpanID(ctx context.Context, _ trace.TraceID) trace.SpanID {
	if p, ok := ctx.Value(pinnedIDsKey{}).(pinnedIDs); ok && p.spanID.IsValid() {
		return p.spanID
	}
	return randomSpanID()
}

func randomTraceID() trace.TraceID {
	var tid trace.TraceID
	for !tid.IsValid() {
		_, _ = rand.Read(tid[:])
	}
	return tid
}

func randomSpanID() trace.SpanID {
	var sid trace.SpanID
	for !sid.IsValid() {
		_, _ = rand.Read(sid[:])
	}
	return sid
}
