package db

import (
	"context"
	"fmt"
	"log/slog"
	"sync"

	"entgo.io/ent/dialect"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// instrumentedTx wraps an Ent dialect.Tx. Each statement within the
// transaction gets its own child span; the parent TX span lives from
// Tx() until Commit/Rollback.
type instrumentedTx struct {
	inner  dialect.Tx
	cfg    Config
	tracer trace.Tracer
	txSpan trace.Span // parent span covering the entire transaction lifetime
	endTx  sync.Once
}

func (t *instrumentedTx) Exec(ctx context.Context, query string, args, v any) error {
	return t.traced(ctx, query, func(ctx context.Context) error {
		return t.inner.Exec(ctx, query, args, v)
	})
}

func (t *instrumentedTx) Query(ctx context.Context, query string, args, v any) error {
	return t.traced(ctx, query, func(ctx context.Context) error {
		return t.inner.Query(ctx, query, args, v)
	})
}

func (t *instrumentedTx) Commit() error {
	err := t.inner.Commit()
	if err != nil {
		t.txSpan.SetStatus(codes.Error, err.Error())
		t.txSpan.RecordError(err)
		// Keep tx span open so caller can Rollback and keep all TX outcomes
		// correlated on the same parent span.
		return err
	}
	t.endTxSpan()
	return err
}

func (t *instrumentedTx) Rollback() error {
	err := t.inner.Rollback()
	t.txSpan.SetAttributes(attribute.Bool("db.tx.rollback", true))
	if err != nil {
		t.txSpan.SetStatus(codes.Error, err.Error())
		t.txSpan.RecordError(err)
	}
	t.endTxSpan()
	return err
}

func (t *instrumentedTx) traced(ctx context.Context, query string, fn func(context.Context) error) error {
	op := extractOp(query)
	ctx = trace.ContextWithSpan(ctx, t.txSpan)
	ctx, span := t.tracer.Start(ctx, fmt.Sprintf("DB %s", op),
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("db.system", t.cfg.DBSystem),
			attribute.String("db.name", t.cfg.DBName),
			attribute.String("db.operation", op),
			attribute.String("db.statement", sanitizeQuery(query)),
		),
	)
	defer span.End()

	start := timeNow()
	err := fn(ctx)
	elapsed := timeSince(start)
	span.SetAttributes(attribute.Int64("db.duration_ms", elapsed.Milliseconds()))

	if err != nil {
		span.SetStatus(codes.Error, err.Error())
		span.RecordError(err)
	}
	if t.cfg.SlowThreshold > 0 && elapsed >= t.cfg.SlowThreshold {
		span.AddEvent("slow_query", trace.WithAttributes(
			attribute.Int64("duration_ms", elapsed.Milliseconds()),
		))
		slog.WarnContext(ctx, "slow query detected",
			"operation", op,
			"duration_ms", elapsed.Milliseconds(),
			"threshold_ms", t.cfg.SlowThreshold.Milliseconds(),
			"statement", sanitizeQuery(query),
		)
	}
	return err
}

func (t *instrumentedTx) endTxSpan() {
	t.endTx.Do(func() {
		t.txSpan.End()
	})
}
