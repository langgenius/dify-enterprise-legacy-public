package worker

import (
	"context"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type WorkerMetricsSink interface {
	RecordSubmit(ctx context.Context, result, reason, responseMode string)
	RecordQueueWait(ctx context.Context, duration time.Duration, responseMode string)
	RecordTaskDuration(ctx context.Context, duration time.Duration, result, reason, responseMode string)
	RecordTaskTimeout(ctx context.Context, responseMode string)
	RecordFrameDropped(ctx context.Context, frameType string)
	RecordStaleFrame(ctx context.Context)
	RecordCancel(ctx context.Context, outcome string)
	RecordRestart(ctx context.Context, reason string)
}

type otelWorkerMetrics struct {
	submitCount   metric.Int64Counter
	queueWait     metric.Float64Histogram
	taskDuration  metric.Float64Histogram
	taskTimeouts  metric.Int64Counter
	framesDropped metric.Int64Counter
	staleFrames   metric.Int64Counter
	cancels       metric.Int64Counter
	restarts      metric.Int64Counter
}

func newWorkerMetrics() otelWorkerMetrics {
	meter := otel.Meter(tracerScope)
	submitCount, _ := meter.Int64Counter(
		"apprunner.worker.submit.count",
		metric.WithDescription("Total number of worker submit attempts grouped by result and reason."),
	)
	queueWait, _ := meter.Float64Histogram(
		"apprunner.worker.queue_wait.duration",
		metric.WithDescription("Time a workflow task spent waiting in the worker queue."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30),
	)
	taskDuration, _ := meter.Float64Histogram(
		"apprunner.worker.task.duration",
		metric.WithDescription("Time spent executing a workflow task after a worker dequeues it."),
		metric.WithUnit("s"),
		metric.WithExplicitBucketBoundaries(0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600),
	)
	taskTimeouts, _ := meter.Int64Counter(
		"apprunner.worker.task.timeouts",
		metric.WithDescription("Total number of worker task executions that timed out."),
	)
	framesDropped, _ := meter.Int64Counter(
		"apprunner.ipc.frames_dropped",
		metric.WithDescription("Total number of IPC frames dropped under backpressure, grouped by frame type."),
	)
	staleFrames, _ := meter.Int64Counter(
		"apprunner.ipc.stale_frames",
		metric.WithDescription("Total number of IPC frames received for an unknown or deregistered request id."),
	)
	cancels, _ := meter.Int64Counter(
		"apprunner.ipc.cancels",
		metric.WithDescription("Total number of in-band run cancellations, grouped by outcome (graceful or escalated)."),
	)
	restarts, _ := meter.Int64Counter(
		"apprunner.worker.restarts",
		metric.WithDescription("Total number of worker restarts, grouped by reason (process_exit, load_failed, unload_failed, transport, cancel_timeout)."),
	)
	return otelWorkerMetrics{
		submitCount:   submitCount,
		queueWait:     queueWait,
		taskDuration:  taskDuration,
		taskTimeouts:  taskTimeouts,
		framesDropped: framesDropped,
		staleFrames:   staleFrames,
		cancels:       cancels,
		restarts:      restarts,
	}
}

func (m otelWorkerMetrics) RecordSubmit(ctx context.Context, result, reason, responseMode string) {
	m.submitCount.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", result),
		attribute.String("reason", reason),
		attribute.String("response_mode", responseMode),
	))
}

func (m otelWorkerMetrics) RecordQueueWait(ctx context.Context, duration time.Duration, responseMode string) {
	m.queueWait.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("response_mode", responseMode),
	))
}

func (m otelWorkerMetrics) RecordTaskDuration(ctx context.Context, duration time.Duration, result, reason, responseMode string) {
	m.taskDuration.Record(ctx, duration.Seconds(), metric.WithAttributes(
		attribute.String("result", result),
		attribute.String("reason", reason),
		attribute.String("response_mode", responseMode),
	))
}

func (m otelWorkerMetrics) RecordTaskTimeout(ctx context.Context, responseMode string) {
	m.taskTimeouts.Add(ctx, 1, metric.WithAttributes(
		attribute.String("response_mode", responseMode),
	))
}

func (m otelWorkerMetrics) RecordFrameDropped(ctx context.Context, frameType string) {
	m.framesDropped.Add(ctx, 1, metric.WithAttributes(
		attribute.String("type", frameType),
	))
}

func (m otelWorkerMetrics) RecordStaleFrame(ctx context.Context) {
	m.staleFrames.Add(ctx, 1)
}

func (m otelWorkerMetrics) RecordCancel(ctx context.Context, outcome string) {
	m.cancels.Add(ctx, 1, metric.WithAttributes(
		attribute.String("outcome", outcome),
	))
}

func (m otelWorkerMetrics) RecordRestart(ctx context.Context, reason string) {
	m.restarts.Add(ctx, 1, metric.WithAttributes(
		attribute.String("reason", reason),
	))
}

type noopWorkerMetrics struct{}

func (noopWorkerMetrics) RecordSubmit(context.Context, string, string, string)   {}
func (noopWorkerMetrics) RecordQueueWait(context.Context, time.Duration, string) {}
func (noopWorkerMetrics) RecordTaskDuration(context.Context, time.Duration, string, string, string) {
}
func (noopWorkerMetrics) RecordTaskTimeout(context.Context, string)  {}
func (noopWorkerMetrics) RecordFrameDropped(context.Context, string) {}
func (noopWorkerMetrics) RecordStaleFrame(context.Context)           {}
func (noopWorkerMetrics) RecordCancel(context.Context, string)       {}
func (noopWorkerMetrics) RecordRestart(context.Context, string)      {}
