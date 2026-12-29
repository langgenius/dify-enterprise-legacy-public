package db

import (
	"context"
	"database/sql"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "enterprise/db"

// For testability.
var (
	timeNow   = time.Now
	timeSince = time.Since
)

// collectPoolStats registers OTel async instruments that report sql.DB
// connection pool statistics (open/in-use/idle counts, wait metrics).
// It blocks until ctx is cancelled.
func collectPoolStats(ctx context.Context, db *sql.DB, cfg Config) {
	m := otel.Meter(meterName)

	openConns, _ := m.Int64ObservableGauge("db.pool.open_connections",
		metric.WithDescription("Number of open connections"),
	)
	inUseConns, _ := m.Int64ObservableGauge("db.pool.in_use",
		metric.WithDescription("Number of connections in use"),
	)
	idleConns, _ := m.Int64ObservableGauge("db.pool.idle",
		metric.WithDescription("Number of idle connections"),
	)
	waitCount, _ := m.Int64ObservableCounter("db.pool.wait_count",
		metric.WithDescription("Total number of connections waited for"),
	)
	waitDuration, _ := m.Float64ObservableCounter("db.pool.wait_duration",
		metric.WithDescription("Total time blocked waiting for a new connection"),
		metric.WithUnit("s"),
	)

	attrs := metric.WithAttributes(
		attribute.String("db.system", cfg.DBSystem),
		attribute.String("db.name", cfg.DBName),
	)

	m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		stats := db.Stats()
		o.ObserveInt64(openConns, int64(stats.OpenConnections), attrs)
		o.ObserveInt64(inUseConns, int64(stats.InUse), attrs)
		o.ObserveInt64(idleConns, int64(stats.Idle), attrs)
		o.ObserveInt64(waitCount, stats.WaitCount, attrs)
		o.ObserveFloat64(waitDuration, stats.WaitDuration.Seconds(), attrs)
		return nil
	}, openConns, inUseConns, idleConns, waitCount, waitDuration)

	<-ctx.Done()
}
