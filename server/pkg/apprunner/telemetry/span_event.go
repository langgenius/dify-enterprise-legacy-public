package telemetry

import (
	"context"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

// A root workflow is a new root even when a request span is active. A called
// workflow keeps that trace and attaches to its Workflow-as-Tool node.
func emitWorkflowRunSpan(
	ctx context.Context,
	ev WorkflowRunEvent,
	attrs []attribute.KeyValue,
	start, end time.Time,
) {
	traceID, spanID, err := difyid.ChildSpanContext(ev.TraceRunID, ev.RunID)
	if err != nil {
		return
	}
	options := []trace.SpanStartOption{
		trace.WithTimestamp(start),
		trace.WithAttributes(attrs...),
	}
	if ev.ParentNodeExecutionID == "" {
		ctx = difyid.ContextWithIDs(ctx, traceID, spanID)
		options = append(options, trace.WithNewRoot())
	} else {
		parentSpanID, parentErr := difyid.SpanID(ev.ParentNodeExecutionID)
		if parentErr != nil {
			return
		}
		parent := trace.NewSpanContext(trace.SpanContextConfig{
			TraceID:    traceID,
			SpanID:     parentSpanID,
			TraceFlags: trace.FlagsSampled,
			Remote:     true,
		})
		ctx = difyid.ContextWithSpanID(
			trace.ContextWithSpanContext(ctx, parent),
			spanID,
		)
	}
	_, span := otel.Tracer(tracerScope).Start(
		ctx,
		eventNameWorkflowRun,
		options...,
	)
	if ev.Failed {
		span.SetStatus(codes.Error, errToString(ev.Error))
	}
	span.End(trace.WithTimestamp(end))
}

// The parent is built from the run id rather than looked up, so a node span never
// waits for the run to reach a terminal. A node whose frame carries no usable
// boundaries gets no span: a 1970 timestamp is worse than a missing one.
func emitNodeExecutionSpan(
	ctx context.Context,
	ev NodeExecutionEvent,
	attrs []attribute.KeyValue,
	spanID trace.SpanID,
) {
	if ev.StartUnixNano <= 0 || ev.EndUnixNano < ev.StartUnixNano {
		return
	}
	runTraceID, err := difyid.TraceID(ev.TraceRunID)
	if err != nil {
		return
	}
	runSpanID, err := difyid.SpanID(ev.RunID)
	if err != nil {
		return
	}
	parent := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    runTraceID,
		SpanID:     runSpanID,
		TraceFlags: trace.FlagsSampled,
		Remote:     true,
	})
	ctx = difyid.ContextWithSpanID(trace.ContextWithSpanContext(ctx, parent), spanID)

	_, span := otel.Tracer(tracerScope).Start(
		ctx,
		eventNameNodeExecution,
		trace.WithTimestamp(time.Unix(0, ev.StartUnixNano)),
		trace.WithAttributes(attrs...),
	)
	if ev.Failed {
		span.SetStatus(codes.Error, ev.Error)
	}
	span.End(trace.WithTimestamp(time.Unix(0, ev.EndUnixNano)))
}

// Both signals are built from one slice, so the companion log is a superset of
// its span by construction rather than by two lists staying in sync.
func logAttributes(kvs []attribute.KeyValue) []attribute.KeyValue {
	out := make([]attribute.KeyValue, 0, len(kvs))
	for _, kv := range kvs {
		out = append(out, attribute.KeyValue{Key: kv.Key, Value: logValue(kv.Value)})
	}
	return out
}

func slogAttributes(kvs []attribute.KeyValue) []slog.Attr {
	out := make([]slog.Attr, 0, len(kvs))
	for _, kv := range kvs {
		out = append(out, slogAttr(kv))
	}
	return out
}

func slogAttr(kv attribute.KeyValue) slog.Attr {
	key := string(kv.Key)
	switch kv.Value.Type() {
	case attribute.BOOL:
		return slog.Bool(key, kv.Value.AsBool())
	case attribute.INT64:
		return slog.Int64(key, kv.Value.AsInt64())
	case attribute.FLOAT64:
		return slog.Float64(key, kv.Value.AsFloat64())
	case attribute.STRINGSLICE:
		return slog.Any(key, kv.Value.AsStringSlice())
	default:
		return slog.String(key, kv.Value.AsString())
	}
}

func logValue(v attribute.Value) attribute.Value {
	switch v.Type() {
	case attribute.BOOL:
		return attribute.BoolValue(v.AsBool())
	case attribute.INT64:
		return attribute.Int64Value(v.AsInt64())
	case attribute.FLOAT64:
		return attribute.Float64Value(v.AsFloat64())
	case attribute.STRINGSLICE:
		strs := v.AsStringSlice()
		values := make([]attribute.Value, len(strs))
		for i, s := range strs {
			values[i] = attribute.StringValue(s)
		}
		return attribute.SliceValue(values...)
	default:
		return attribute.StringValue(v.AsString())
	}
}
