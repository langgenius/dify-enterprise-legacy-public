package biz

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const sandboxGatewayMeterName = "sandbox-gateway"

// lifecycleMetrics wraps the OTel instruments emitted by sandbox lifecycle
// transitions, cold archive transfers, keep-alive self-healing, and cold GC.
// All recording methods are nil-safe so tests constructing SandboxUsecase
// directly without Wire do not need to configure a MeterProvider.
type lifecycleMetrics struct {
	transitions      metric.Int64Counter
	coldOpDuration   metric.Float64Histogram
	coldArchiveBytes metric.Int64Histogram
	keepAliveHeals   metric.Int64Counter
	coldGCObjectsDel metric.Int64Counter
}

func newLifecycleMetrics(mp metric.MeterProvider) *lifecycleMetrics {
	var meter metric.Meter
	if mp != nil {
		meter = mp.Meter(sandboxGatewayMeterName)
	} else {
		meter = otel.Meter(sandboxGatewayMeterName)
	}

	transitions, _ := meter.Int64Counter(
		"sandbox_lifecycle_transitions_total",
		metric.WithDescription("Total sandbox lifecycle transitions by action, result, and reason"),
	)
	coldOpDuration, _ := meter.Float64Histogram(
		"sandbox_cold_operation_duration_seconds",
		metric.WithDescription("Duration of cold archive lifecycle operations in seconds"),
		metric.WithUnit("s"),
	)
	coldArchiveBytes, _ := meter.Int64Histogram(
		"sandbox_cold_archive_bytes",
		metric.WithDescription("Compressed byte size of cold archive transfers"),
		metric.WithUnit("By"),
	)
	keepAliveHeals, _ := meter.Int64Counter(
		"sandbox_keepalive_self_heals_total",
		metric.WithDescription("Total Redis inactivity lease self-heal SetNX recoveries"),
	)
	coldGCObjectsDel, _ := meter.Int64Counter(
		"sandbox_cold_gc_objects_deleted_total",
		metric.WithDescription("Total cold archive attempts deleted by garbage collection"),
	)

	return &lifecycleMetrics{
		transitions:      transitions,
		coldOpDuration:   coldOpDuration,
		coldArchiveBytes: coldArchiveBytes,
		keepAliveHeals:   keepAliveHeals,
		coldGCObjectsDel: coldGCObjectsDel,
	}
}

func (m *lifecycleMetrics) recordTransition(ctx context.Context, action, result, reason string) {
	if m == nil || m.transitions == nil {
		return
	}
	m.transitions.Add(ctx, 1, metric.WithAttributes(
		attribute.String("action", action),
		attribute.String("result", result),
		attribute.String("reason", reason),
	))
}

func (m *lifecycleMetrics) recordColdOpDuration(ctx context.Context, op string, d time.Duration) {
	if m == nil || m.coldOpDuration == nil {
		return
	}
	m.coldOpDuration.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("op", op),
	))
}

func (m *lifecycleMetrics) recordColdArchiveBytes(ctx context.Context, op string, n int64) {
	if m == nil || m.coldArchiveBytes == nil || n < 0 {
		return
	}
	m.coldArchiveBytes.Record(ctx, n, metric.WithAttributes(
		attribute.String("op", op),
	))
}

func (m *lifecycleMetrics) recordKeepAliveSelfHeal(ctx context.Context) {
	if m == nil || m.keepAliveHeals == nil {
		return
	}
	m.keepAliveHeals.Add(ctx, 1)
}

func (m *lifecycleMetrics) recordColdGCDeleted(ctx context.Context, kind string, count int64) {
	if m == nil || m.coldGCObjectsDel == nil || count <= 0 {
		return
	}
	m.coldGCObjectsDel.Add(ctx, count, metric.WithAttributes(
		attribute.String("kind", kind),
	))
}
