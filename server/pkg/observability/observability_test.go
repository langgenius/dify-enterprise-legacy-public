package observability

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel"
	logglobal "go.opentelemetry.io/otel/log/global"
)

func saveOTelGlobals(t *testing.T) func() {
	t.Helper()
	prevTP := otel.GetTracerProvider()
	prevMP := otel.GetMeterProvider()
	prevProp := otel.GetTextMapPropagator()
	prevLP := logglobal.GetLoggerProvider()
	return func() {
		otel.SetTracerProvider(prevTP)
		otel.SetMeterProvider(prevMP)
		otel.SetTextMapPropagator(prevProp)
		logglobal.SetLoggerProvider(prevLP)
	}
}

func TestObservability_Setup_NilOrDisabledConfig(t *testing.T) {
	t.Setenv("OTEL_SDK_DISABLED", "true")
	var obs Observability
	if err := obs.Setup("svc", "v1"); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestObservability_Shutdown_NilReceiver(t *testing.T) {
	t.Parallel()
	var obs *Observability
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown on nil *Observability: %v", err)
	}
}

func TestObservability_Setup_InvalidSampler_NoShutdownLeak(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	var err error

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4317")
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "grpc")
	t.Setenv("OTEL_TRACES_SAMPLER", "not_supported_sampler")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "0.5")
	t.Setenv("OTEL_TRACES_EXPORTER", "otlp")
	otel.SetErrorHandler(
		otel.ErrorHandlerFunc(func(e error) {
			err = errors.Join(err, e)
		}),
	)
	var obs Observability
	if obs.Setup("svc", "v1"); err == nil {
		t.Fatal("expected error from invalid sampler")
	}
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown after failed Setup should be no-op: %v", err)
	}
}

func TestObservability_Setup_SubsystemCombinations(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	tests := []struct {
		name     string
		protocol string
	}{
		{
			name:     "grpc",
			protocol: "grpc",
		},
		{
			name:     "http_protobuf",
			protocol: "http/protobuf",
		},
		{
			name:     "signal_specific_protocol_override",
			protocol: "grpc",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			innerCleanup := saveOTelGlobals(t)
			t.Cleanup(innerCleanup)

			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4317")
			t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", tt.protocol)
			t.Setenv("OTEL_TRACES_SAMPLER", "always_on")
			if tt.name == "signal_specific_protocol_override" {
				t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "grpc")
				t.Setenv("OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "grpc")
			}

			var obs Observability
			if err := obs.Setup("svc", "v1"); err != nil {
				t.Fatalf("Setup: %v", err)
			}
			_ = obs.Shutdown(context.Background())
		})
	}
}

func TestObservability_Setup_UnsupportedProtocol(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4317")
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/json")
	t.Setenv("OTEL_TRACES_SAMPLER", "always_on")
	t.Setenv("OTEL_TRACES_EXPORTER", "otlp")

	var obs Observability
	if err := obs.Setup("svc", "v1"); err == nil {
		t.Fatal("expected error from unsupported protocol")
	}
}

func TestObservability_Setup_PartialFailure_CleansUpTraceProvider(t *testing.T) {
	cleanup := saveOTelGlobals(t)
	t.Cleanup(cleanup)

	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:4317")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "grpc")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_PROTOCOL", "http/unsupported")
	t.Setenv("OTEL_TRACES_SAMPLER", "always_on")
	t.Setenv("OTEL_TRACES_EXPORTER", "otlp")
	t.Setenv("OTEL_METRICS_EXPORTER", "otlp")

	var obs Observability
	err := obs.Setup("svc", "v1")
	if err == nil {
		t.Fatal("expected error from unsupported metrics protocol")
	}
	if err := obs.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown after partial failure should be no-op: %v", err)
	}
}
