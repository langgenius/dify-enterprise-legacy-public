package apprunnerconfig

import (
	"fmt"
	"testing"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
)

func TestObservabilityFromConfig_DisabledWithoutEndpoint(t *testing.T) {
	got, err := ObservabilityFromConfig(&conf.Server_AppRunner_Observability{})
	if err != nil {
		t.Fatalf("ObservabilityFromConfig() error = %v", err)
	}
	if got != nil {
		t.Fatalf("ObservabilityFromConfig() = %+v, want nil", got)
	}
}

func TestObservabilityFromConfig_CopiesConfiguredValues(t *testing.T) {
	got, err := ObservabilityFromConfig(&conf.Server_AppRunner_Observability{
		OtlpEndpoint:               " enterprise-collector:4317 ",
		OtlpProtocol:               " grpc ",
		TracesSamplerRatio:         0.2,
		OtlpAuthHeader:             " Bearer token ",
		IncludeContent:             true,
		RuntimeSignalsEnabled:      true,
		TelemetryLogsStdoutEnabled: true,
	})
	if err != nil {
		t.Fatalf("ObservabilityFromConfig() error = %v", err)
	}
	if got == nil {
		t.Fatal("ObservabilityFromConfig() = nil, want config")
	}
	if !got.Enabled {
		t.Error("Enabled = false, want true")
	}
	if got.OTLPEndpoint != "enterprise-collector:4317" {
		t.Errorf("OTLPEndpoint = %q", got.OTLPEndpoint)
	}
	if got.OTLPProtocol != "grpc" {
		t.Errorf("OTLPProtocol = %q", got.OTLPProtocol)
	}
	if got.TracesSamplerRatio != 0.2 {
		t.Errorf("TracesSamplerRatio = %v, want 0.2", got.TracesSamplerRatio)
	}
	if got.OTLPAuthHeader != "Bearer token" {
		t.Errorf("OTLPAuthHeader = %q", got.OTLPAuthHeader)
	}
	if !got.IncludeContent {
		t.Error("IncludeContent = false, want true")
	}
	if !got.RuntimeSignalsEnabled {
		t.Error("RuntimeSignalsEnabled = false, want true")
	}
	if !got.TelemetryLogsStdoutEnabled {
		t.Error("TelemetryLogsStdoutEnabled = false, want true")
	}
}

func TestObservabilityFromConfig_RejectsSamplingRateOutsideRange(t *testing.T) {
	for _, ratio := range []float64{-0.1, 1.1} {
		t.Run(fmt.Sprintf("%g", ratio), func(t *testing.T) {
			_, err := ObservabilityFromConfig(&conf.Server_AppRunner_Observability{
				OtlpEndpoint:       "enterprise-collector:4317",
				TracesSamplerRatio: ratio,
			})
			if err == nil {
				t.Fatalf("ObservabilityFromConfig() accepted sampling ratio %v", ratio)
			}
		})
	}
}
