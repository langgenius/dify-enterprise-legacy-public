// Package observability provides OTel SDK initialization for the enterprise process.
//
// Setup must be called before constructing any dependency that uses the global
// TracerProvider or MeterProvider (e.g. the instrumented DB driver in
// pkg/observability/db). The recommended pattern:
//
//	var obs observability.Observability
//	obs.Setup(Name, Version)        // before wireApp
//	wireApp(..., &obs)              // pass into DI graph
//	// newApp registers kratos.AfterStop(obs.Shutdown)
package observability

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	obsmetrics "github.com/langgenius/dify-enterprise/pkg/observability/metrics"
	obstrace "github.com/langgenius/dify-enterprise/pkg/observability/trace"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// Observability holds the OTel SDK state. Zero value is safe to use — Shutdown
// is a no-op until Setup succeeds.
type Observability struct {
	shutdown func(context.Context) error
}

// Setup initialises the OTel SDK (TracerProvider, MeterProvider, propagators)
// using standard OpenTelemetry environment variables.
func (o *Observability) Setup(serviceName, serviceVersion string) error {
	if isSDKDisabled() {
		slog.Info("otel disabled by OTEL_SDK_DISABLED")
		return nil
	}

	deployEnv := deploymentEnvironment()

	res, err := resource.New(context.Background(),
		resource.WithFromEnv(),
		resource.WithAttributes(
			semconv.ServiceName(serviceName),
			semconv.ServiceVersion(serviceVersion),
			semconv.DeploymentEnvironment(deployEnv),
		),
	)
	if err != nil {
		return fmt.Errorf("observability: create resource: %w", err)
	}

	prevProp := otel.GetTextMapPropagator()
	prevTP := otel.GetTracerProvider()

	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	var shutdowns []func(context.Context) error

	tp, err := obstrace.NewProvider(res)
	if err != nil {
		otel.SetTextMapPropagator(prevProp)
		return err
	}

	otel.SetTracerProvider(tp)
	shutdowns = append(shutdowns, tp.Shutdown)

	mp, err := obsmetrics.NewProvider(res)
	if err != nil {
		for _, fn := range shutdowns {
			_ = fn(context.Background())
		}
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
		return err
	}
	otel.SetMeterProvider(mp)
	shutdowns = append(shutdowns, mp.Shutdown)

	slog.Info("otel SDK initialized",
		"service", serviceName,
		"version", serviceVersion,
		"environment", deployEnv,
	)

	o.shutdown = func(ctx context.Context) error {
		var errs []error
		for _, fn := range shutdowns {
			errs = append(errs, fn(ctx))
		}
		return errors.Join(errs...)
	}
	return nil
}

// Shutdown flushes and shuts down all OTel exporters. Safe to call on a
// zero-value or failed-setup Observability (returns nil).
func (o *Observability) Shutdown(ctx context.Context) error {
	if o == nil || o.shutdown == nil {
		return nil
	}
	return o.shutdown(ctx)
}

func isSDKDisabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("OTEL_SDK_DISABLED")), "true")
}

func deploymentEnvironment() string {
	attrs := strings.TrimSpace(os.Getenv("OTEL_RESOURCE_ATTRIBUTES"))
	for pair := range strings.SplitSeq(attrs, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok {
			continue
		}
		if strings.TrimSpace(key) == "deployment.environment" {
			trimmed := strings.TrimSpace(value)
			if trimmed != "" {
				return trimmed
			}
		}
	}
	// Keep existing project fallback for local/dev parity.
	if env := strings.TrimSpace(os.Getenv("DEPLOY_ENV")); env != "" {
		return env
	}
	return "production"
}
