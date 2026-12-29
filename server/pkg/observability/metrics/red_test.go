package metrics

import (
	"context"
	"errors"
	"testing"

	kratosErrors "github.com/go-kratos/kratos/v3/errors"
	"github.com/go-kratos/kratos/v3/transport"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func saveMeterProvider(t *testing.T) func() {
	t.Helper()
	prev := otel.GetMeterProvider()
	return func() { otel.SetMeterProvider(prev) }
}

func sumInt64Counter(rm *metricdata.ResourceMetrics, instrumentName string) int64 {
	var total int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != instrumentName {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				total += dp.Value
			}
		}
	}
	return total
}

func TestREDMetrics_NoTransport_DoesNotPanic(t *testing.T) {
	cleanup := saveMeterProvider(t)
	t.Cleanup(cleanup)

	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	otel.SetMeterProvider(mp)

	mw := REDMetrics()
	h := mw(func(ctx context.Context, req any) (any, error) {
		return "ok", nil
	})
	if _, err := h(context.Background(), nil); err != nil {
		t.Fatal(err)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	if sumInt64Counter(&rm, "server.request.count") < 1 {
		t.Fatal("expected at least one request count")
	}
	if sumInt64Counter(&rm, "server.request.error.count") != 0 {
		t.Fatal("expected no error count for success without kratos error")
	}
}

func TestREDMetrics_KratosErrorIncrementsErrorCounter(t *testing.T) {
	cleanup := saveMeterProvider(t)
	t.Cleanup(cleanup)

	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	otel.SetMeterProvider(mp)

	tr := &redMockTransport{kind: transport.KindHTTP, operation: "/api/x"}
	ctx := transport.NewServerContext(context.Background(), tr)

	mw := REDMetrics()
	h := mw(func(ctx context.Context, req any) (any, error) {
		return nil, kratosErrors.New(500, "internal", "boom")
	})
	if _, err := h(ctx, nil); err == nil {
		t.Fatal("expected error")
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	if sumInt64Counter(&rm, "server.request.error.count") < 1 {
		t.Fatal("expected error counter increment for 500")
	}
}

func TestREDMetrics_SuccessNoKratosError_NoErrorCounter(t *testing.T) {
	cleanup := saveMeterProvider(t)
	t.Cleanup(cleanup)

	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	otel.SetMeterProvider(mp)

	tr := &redMockTransport{kind: transport.KindHTTP, operation: "/api/ok"}
	ctx := transport.NewServerContext(context.Background(), tr)

	mw := REDMetrics()
	h := mw(func(ctx context.Context, req any) (any, error) {
		return "ok", nil
	})
	if _, err := h(ctx, nil); err != nil {
		t.Fatal(err)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	if sumInt64Counter(&rm, "server.request.error.count") != 0 {
		t.Fatalf("error count = %d, want 0", sumInt64Counter(&rm, "server.request.error.count"))
	}
}

func TestREDMetrics_PlainGoError_DefaultsTo500(t *testing.T) {
	cleanup := saveMeterProvider(t)
	t.Cleanup(cleanup)

	reader := metric.NewManualReader()
	mp := metric.NewMeterProvider(metric.WithReader(reader))
	otel.SetMeterProvider(mp)

	tr := &redMockTransport{kind: transport.KindHTTP, operation: "/api/plain-err"}
	ctx := transport.NewServerContext(context.Background(), tr)

	mw := REDMetrics()
	h := mw(func(ctx context.Context, req any) (any, error) {
		return nil, errors.New("plain go error")
	})
	if _, err := h(ctx, nil); err == nil {
		t.Fatal("expected error")
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}

	found500 := false
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != "server.request.count" {
				continue
			}
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				for _, a := range dp.Attributes.ToSlice() {
					if string(a.Key) == "status_code" && a.Value.AsString() == "500" {
						found500 = true
					}
				}
			}
		}
	}
	if !found500 {
		t.Fatal("expected status_code=500 attribute on request count for plain Go error")
	}
	if sumInt64Counter(&rm, "server.request.error.count") < 1 {
		t.Fatal("expected error counter increment for plain Go error")
	}
}

type redMockTransport struct {
	kind      transport.Kind
	operation string
}

func (r *redMockTransport) Kind() transport.Kind            { return r.kind }
func (r *redMockTransport) Endpoint() string                { return "http://127.0.0.1" }
func (r *redMockTransport) Operation() string               { return r.operation }
func (r *redMockTransport) RequestHeader() transport.Header { return nil }
func (r *redMockTransport) ReplyHeader() transport.Header   { return nil }
