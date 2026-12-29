package probe

import (
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

func TestSignalURL(t *testing.T) {
	tests := []struct {
		name     string
		rawURL   string
		signal   common.SignalType
		expected string
	}{
		{
			name:     "empty path appends /v1/traces",
			rawURL:   "http://otel-collector:4318",
			signal:   common.SignalTypeTrace,
			expected: "http://otel-collector:4318/v1/traces",
		},
		{
			name:     "empty path appends /v1/metrics",
			rawURL:   "https://otel-collector:4318",
			signal:   common.SignalTypeMetric,
			expected: "https://otel-collector:4318/v1/metrics",
		},
		{
			name:     "empty path appends /v1/logs",
			rawURL:   "https://otel-collector:4318",
			signal:   common.SignalTypeLog,
			expected: "https://otel-collector:4318/v1/logs",
		},
		{
			name:     "root-only path appends suffix",
			rawURL:   "http://otel-collector:4318/",
			signal:   common.SignalTypeTrace,
			expected: "http://otel-collector:4318/v1/traces",
		},
		{
			name:     "ARMS-style full path passes through",
			rawURL:   "http://tracing-analysis-dc-sh.aliyuncs.com/adapt_xyz/api/otlp/traces",
			signal:   common.SignalTypeTrace,
			expected: "http://tracing-analysis-dc-sh.aliyuncs.com/adapt_xyz/api/otlp/traces",
		},
		{
			name:     "honeycomb-like base URL appends suffix when path empty",
			rawURL:   "https://api.honeycomb.io",
			signal:   common.SignalTypeTrace,
			expected: "https://api.honeycomb.io/v1/traces",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := signalURL(tt.rawURL, tt.signal)
			if err != nil {
				t.Fatalf("signalURL(%q) returned error: %v", tt.rawURL, err)
			}
			if got != tt.expected {
				t.Errorf("signalURL(%q) = %q, want %q", tt.rawURL, got, tt.expected)
			}
		})
	}
}

func TestNewProbeConfigFromEndpointConfig(t *testing.T) {
	tests := []struct {
		name         string
		endpoint     sysconf.OtelExporterEndpoint
		wantInsecure bool
		wantErr      bool
	}{
		{
			name: "http scheme produces insecure=true",
			endpoint: sysconf.OtelExporterEndpoint{
				Endpoint: "http://otel:4318",
				Protocol: sysconf.ExporterProtocolHttpProtobuf,
			},
			wantInsecure: true,
		},
		{
			name: "https scheme produces insecure=false",
			endpoint: sysconf.OtelExporterEndpoint{
				Endpoint: "https://otel:4318",
				Protocol: sysconf.ExporterProtocolHttpProtobuf,
			},
			wantInsecure: false,
		},
		{
			name: "grpc scheme produces insecure=true",
			endpoint: sysconf.OtelExporterEndpoint{
				Endpoint: "grpc://otel:4317",
				Protocol: sysconf.ExporterProtocolGrpc,
			},
			wantInsecure: true,
		},
		{
			name: "grpcs scheme produces insecure=false",
			endpoint: sysconf.OtelExporterEndpoint{
				Endpoint: "grpcs://otel:4317",
				Protocol: sysconf.ExporterProtocolGrpc,
			},
			wantInsecure: false,
		},
		{
			name: "missing scheme is rejected",
			endpoint: sysconf.OtelExporterEndpoint{
				Endpoint: "otel:4318",
				Protocol: sysconf.ExporterProtocolHttpProtobuf,
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := NewProbeConfigFromEndpointConfig(&tt.endpoint)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.Insecure != tt.wantInsecure {
				t.Errorf("Insecure = %v, want %v", cfg.Insecure, tt.wantInsecure)
			}
		})
	}
}
