package metrics

import (
	"context"
	"strconv"
	"time"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/middleware"
	"github.com/go-kratos/kratos/v3/transport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

func REDMetrics() middleware.Middleware {
	m := otel.Meter("enterprise/server")
	requestCount, _ := m.Int64Counter("server.request.count",
		metric.WithDescription("Total number of requests"),
	)
	requestDuration, _ := m.Float64Histogram("server.request.duration",
		metric.WithDescription("Request duration in seconds"),
		metric.WithUnit("s"),
	)
	errorCount, _ := m.Int64Counter("server.request.error.count",
		metric.WithDescription("Total number of error requests"),
	)

	return func(handler middleware.Handler) middleware.Handler {
		return func(ctx context.Context, req any) (any, error) {
			var (
				method    string
				route     string
				startTime = time.Now()
			)

			if tr, ok := transport.FromServerContext(ctx); ok {
				method = tr.Kind().String()
				route = tr.Operation()
			}

			reply, err := handler(ctx, req)

			statusCode := 200
			if err != nil {
				if se := kratosErrors.FromError(err); se != nil {
					statusCode = int(se.Code)
				} else {
					statusCode = 500
				}
			}

			duration := time.Since(startTime).Seconds()

			attrs := metric.WithAttributes(
				attribute.String("transport.kind", method),
				attribute.String("rpc.method", route),
				attribute.String("status_code", strconv.Itoa(statusCode)),
			)

			requestCount.Add(ctx, 1, attrs)
			requestDuration.Record(ctx, duration, attrs)

			if statusCode >= 400 {
				errorCount.Add(ctx, 1, attrs)
			}

			return reply, err
		}
	}
}
