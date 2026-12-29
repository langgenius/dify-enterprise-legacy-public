package sysconf

import (
	"testing"

	"github.com/langgenius/dify-enterprise/pkg/util/redact"
)

func TestMigrateLegacyEndpointSchemes(t *testing.T) {
	tests := []struct {
		name     string
		input    OtelExporterEndpoint
		expected string
	}{
		{
			name: "bare host with insecure flag becomes http",
			input: OtelExporterEndpoint{
				Endpoint: "otel.example.com:4318",
				TLS:      OtelExporterTlsConfig{Insecure: true},
			},
			expected: "http://otel.example.com:4318",
		},
		{
			name: "bare host without insecure flag becomes https",
			input: OtelExporterEndpoint{
				Endpoint: "otel.example.com:4318/v1/metrics",
				TLS:      OtelExporterTlsConfig{Insecure: false},
			},
			expected: "https://otel.example.com:4318/v1/metrics",
		},
		{
			name: "already-scheme'd URL untouched",
			input: OtelExporterEndpoint{
				Endpoint: "https://otel.example.com:4318",
				TLS:      OtelExporterTlsConfig{Insecure: true},
			},
			expected: "https://otel.example.com:4318",
		},
		{
			name: "empty endpoint untouched",
			input: OtelExporterEndpoint{
				Endpoint: "",
				TLS:      OtelExporterTlsConfig{Insecure: true},
			},
			expected: "",
		},
		{
			name: "ipv6 host migrates with brackets preserved",
			input: OtelExporterEndpoint{
				Endpoint: "[::1]:4318",
				TLS:      OtelExporterTlsConfig{Insecure: true},
			},
			expected: "http://[::1]:4318",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &OtelConfig{
				MetricsEndpoint: tt.input,
				TracesEndpoint:  tt.input,
				LogsEndpoint:    tt.input,
			}
			migrateLegacyEndpointSchemes(cfg)
			if cfg.MetricsEndpoint.Endpoint != tt.expected {
				t.Errorf("metrics endpoint: got %q, want %q", cfg.MetricsEndpoint.Endpoint, tt.expected)
			}
			if cfg.TracesEndpoint.Endpoint != tt.expected {
				t.Errorf("traces endpoint: got %q, want %q", cfg.TracesEndpoint.Endpoint, tt.expected)
			}
			if cfg.LogsEndpoint.Endpoint != tt.expected {
				t.Errorf("logs endpoint: got %q, want %q", cfg.LogsEndpoint.Endpoint, tt.expected)
			}
			if cfg.LogsEndpoint.Headers == nil {
				t.Errorf("logs endpoint headers should be initialized to non-nil map")
			}
			if cfg.LogsEndpoint.Compression == "" || cfg.LogsEndpoint.Protocol == "" || cfg.LogsEndpoint.Timeout == 0 {
				t.Errorf("logs endpoint defaults not initialized: %+v", cfg.LogsEndpoint)
			}
		})
	}
}

func TestMigrateLegacyEndpointSchemes_LegacyUnifiedSwitchesToDedicatedWithLogsDisabled(t *testing.T) {
	cfg := &OtelConfig{
		Mode: EndpointModeUnified,
		MetricsEndpoint: OtelExporterEndpoint{
			Enabled:     true,
			Endpoint:    "https://otel.example.com:4318",
			Protocol:    ExporterProtocolHttpProtobuf,
			Compression: CompressionGzip,
			Headers:     map[string]string{"Authorization": "Bearer secret"},
		},
		TracesEndpoint: OtelExporterEndpoint{
			Enabled:     true,
			Endpoint:    "https://otel.example.com:4318",
			Protocol:    ExporterProtocolHttpProtobuf,
			Compression: CompressionGzip,
			Headers:     map[string]string{"Authorization": "Bearer secret"},
		},
	}

	migrateLegacyEndpointSchemes(cfg)

	if cfg.Mode != EndpointModeDedicated {
		t.Errorf("Mode = %q, want %q", cfg.Mode, EndpointModeDedicated)
	}
	if !cfg.MetricsEndpoint.Enabled || !cfg.TracesEndpoint.Enabled {
		t.Errorf("existing metrics and traces endpoints must stay enabled")
	}
	if cfg.LogsEndpoint.Enabled {
		t.Errorf("LogsEndpoint.Enabled = true, want false on upgrade")
	}
	if cfg.LogsEndpoint.Endpoint != "" {
		t.Errorf("LogsEndpoint.Endpoint = %q, want empty string", cfg.LogsEndpoint.Endpoint)
	}
}

func TestMigrateLegacyEndpointSchemes_FreshUnconfiguredUnifiedStaysUnified(t *testing.T) {
	cfg := &OtelConfig{
		Mode: EndpointModeUnified,
	}

	migrateLegacyEndpointSchemes(cfg)

	if cfg.Mode != EndpointModeUnified {
		t.Errorf("fresh unconfigured Mode = %q, want %q", cfg.Mode, EndpointModeUnified)
	}
	if cfg.LogsEndpoint.Enabled {
		t.Errorf("LogsEndpoint.Enabled = true, want false")
	}
}

func TestMigrateLegacyEndpointSchemes_ClearsRedactedClientKey(t *testing.T) {
	cfg := &OtelConfig{
		Mode: EndpointModeDedicated,
		LogsEndpoint: OtelExporterEndpoint{
			Endpoint: "https://otel.example.com:4318",
			TLS:      OtelExporterTlsConfig{ClientKeyPem: redact.RedactedOutput},
		},
	}

	migrateLegacyEndpointSchemes(cfg)

	if cfg.LogsEndpoint.TLS.ClientKeyPem != "" {
		t.Errorf("ClientKeyPem = %q, want empty string", cfg.LogsEndpoint.TLS.ClientKeyPem)
	}
}
