package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/langgenius/dify-enterprise/pkg/apis/enterprise/v1"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"github.com/langgenius/dify-enterprise/pkg/util/redact"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestEndpointToProto_RedactsSensitiveFields(t *testing.T) {
	tests := []struct {
		name     string
		endpoint *sysconf.OtelExporterEndpoint
	}{
		{
			name: "redacts TLS client key",
			endpoint: &sysconf.OtelExporterEndpoint{
				Endpoint:    "http://otel.example.com:4318",
				Compression: sysconf.CompressionGzip,
				Protocol:    sysconf.ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
				TLS: sysconf.OtelExporterTlsConfig{
					ClientKeyPem: "-----BEGIN PRIVATE KEY-----\nsecret-key-content\n-----END PRIVATE KEY-----",
				},
			},
		},
		{
			name: "redacts all header values",
			endpoint: &sysconf.OtelExporterEndpoint{
				Endpoint:    "http://otel.example.com:4318",
				Compression: sysconf.CompressionNone,
				Protocol:    sysconf.ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
				Headers: map[string]string{
					"Authorization": "Bearer tokensecret123",
					"X-API-Key":     "api-key-secret",
				},
			},
		},
		{
			name: "redacts both TLS client key and headers",
			endpoint: &sysconf.OtelExporterEndpoint{
				Endpoint:    "http://otel.example.com:4318",
				Compression: sysconf.CompressionGzip,
				Protocol:    sysconf.ExporterProtocolHttpProtobuf,
				Timeout:     30 * time.Second,
				TLS: sysconf.OtelExporterTlsConfig{
					ClientKeyPem: "-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----",
				},
				Headers: map[string]string{
					"Authorization": "Bearer token",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proto := endpointToProto(tt.endpoint)

			// TLS client key must always be redacted, never returned
			assert.Equal(t, redact.RedactedOutput, proto.TlsClientKeyPem,
				"TlsClientKeyPem must be redacted in API response")

			// All header values must be redacted
			for k, v := range proto.Headers {
				assert.Equal(t, redact.RedactedOutput, v,
					"Header %q must be redacted in API response, got %q", k, v)
			}
		})
	}
}

func TestEndpointToProto_PreservesNonSensitiveFields(t *testing.T) {
	endpoint := &sysconf.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
		Timeout:     30 * time.Second,
		TLS: sysconf.OtelExporterTlsConfig{
			CAPem:              "-----BEGIN CERTIFICATE-----\nca-content\n-----END CERTIFICATE-----",
			ClientCertPem:      "-----BEGIN CERTIFICATE-----\nclient-cert\n-----END CERTIFICATE-----",
			ClientKeyPem:       "secret-key-should-not-leak",
			Insecure:           true,
			InsecureSkipVerify: true,
		},
		Headers: map[string]string{
			"Authorization": "Bearer token",
		},
		Enabled: true,
	}

	proto := endpointToProto(endpoint)

	assert.Equal(t, endpoint.Endpoint, proto.Endpoint)
	assert.Equal(t, endpoint.Compression, proto.Compression)
	assert.Equal(t, v1.Protocol_HTTP_PROTOBUF, proto.Protocol)
	assert.Equal(t, endpoint.TLS.CAPem, proto.TlsCaPem)
	assert.Equal(t, endpoint.TLS.ClientCertPem, proto.TlsClientCertPem)
	assert.Equal(t, endpoint.TLS.Insecure, proto.TlsInsecure)
	assert.Equal(t, endpoint.TLS.InsecureSkipVerify, proto.TlsInsecureSkipVerify)
	assert.Equal(t, endpoint.Enabled, proto.Enabled)
	// Client key is redacted
	assert.Equal(t, redact.RedactedOutput, proto.TlsClientKeyPem)
	// Header keys preserved, values redacted
	assert.Equal(t, redact.RedactedOutput, proto.Headers["Authorization"])
}

func TestUpdateEndpointFromProto_PreservesOldValueWhenNewIsRedacted(t *testing.T) {
	existingKey := "-----BEGIN PRIVATE KEY-----\nexisting-secret\n-----END PRIVATE KEY-----"
	existingHeader := "Bearer existing-token"

	dst := &sysconf.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
		Timeout:     30 * time.Second,
		TLS: sysconf.OtelExporterTlsConfig{
			Insecure:     true,
			ClientKeyPem: existingKey,
		},
		Headers: map[string]string{
			"Authorization": existingHeader,
		},
		Enabled: true,
	}

	src := &v1.OtelExporterEndpoint{
		Endpoint:        "http://otel.example.com:4318",
		Compression:     sysconf.CompressionGzip,
		Protocol:        v1.Protocol_HTTP_PROTOBUF,
		Timeout:         durationpb.New(30 * time.Second),
		TlsInsecure:     true,
		TlsClientKeyPem: redact.RedactedInput,
		Headers: map[string]string{
			"Authorization": redact.RedactedInput,
		},
		Enabled: true,
	}

	err := updateEndpointFromProto(dst, src)
	require.NoError(t, err)

	// When client sends redacted value, existing secret must be preserved
	assert.Equal(t, existingKey, dst.TLS.ClientKeyPem,
		"TlsClientKeyPem must be preserved when API sends redacted value")

	// When client sends redacted header value, existing value must be preserved
	assert.Equal(t, existingHeader, dst.Headers["Authorization"],
		"Header value must be preserved when API sends redacted value")
}

func TestUpdateEndpointFromProto_UpdatesWhenNewValueIsReal(t *testing.T) {
	newKey := "-----BEGIN PRIVATE KEY-----\nnew-secret\n-----END PRIVATE KEY-----"
	newHeader := "Bearer new-token"

	dst := &sysconf.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
		Timeout:     30 * time.Second,
		TLS: sysconf.OtelExporterTlsConfig{
			Insecure:     true,
			ClientKeyPem: "old-key",
		},
		Headers: map[string]string{
			"Authorization": "Bearer old-token",
		},
		Enabled: true,
	}

	src := &v1.OtelExporterEndpoint{
		Endpoint:        "http://otel.example.com:4318",
		Compression:     sysconf.CompressionGzip,
		Protocol:        v1.Protocol_HTTP_PROTOBUF,
		Timeout:         durationpb.New(30 * time.Second),
		TlsInsecure:     true,
		TlsClientKeyPem: newKey,
		Headers: map[string]string{
			"Authorization": newHeader,
		},
		Enabled: true,
	}

	err := updateEndpointFromProto(dst, src)
	require.NoError(t, err)

	assert.Equal(t, newKey, dst.TLS.ClientKeyPem,
		"TlsClientKeyPem must be updated when API sends real value")
	assert.Equal(t, newHeader, dst.Headers["Authorization"],
		"Header value must be updated when API sends real value")
}

func TestUpdateEndpointFromProto_NewHeaderKeyPreservesValue(t *testing.T) {
	dst := &sysconf.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
		Timeout:     30 * time.Second,
		Headers:     map[string]string{},
		Enabled:     true,
	}

	src := &v1.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    v1.Protocol_HTTP_PROTOBUF,
		Timeout:     durationpb.New(30 * time.Second),
		TlsInsecure: true,
		Headers: map[string]string{
			"X-New-Header": "new-value",
		},
		Enabled: true,
	}

	err := updateEndpointFromProto(dst, src)
	require.NoError(t, err)

	assert.Equal(t, "new-value", dst.Headers["X-New-Header"],
		"New header key must be added with its value")
}

func TestUpdateEndpointFromProto_RemovesHeaderWhenKeyMissingFromRequest(t *testing.T) {
	dst := &sysconf.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
		Timeout:     30 * time.Second,
		Headers: map[string]string{
			"Authorization": "Bearer token",
			"X-Keep":        "keep-value",
		},
		Enabled: true,
	}

	src := &v1.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    v1.Protocol_HTTP_PROTOBUF,
		Timeout:     durationpb.New(30 * time.Second),
		TlsInsecure: true,
		Headers: map[string]string{
			"X-Keep": redact.RedactedInput,
		},
		Enabled: true,
	}

	err := updateEndpointFromProto(dst, src)
	require.NoError(t, err)

	// Authorization not in src -> must be removed
	assert.NotContains(t, dst.Headers, "Authorization",
		"Header not in request must be removed from dst")
	// X-Keep in src with redacted value -> preserved
	assert.Equal(t, "keep-value", dst.Headers["X-Keep"],
		"X-Keep was in src with redacted value, should preserve existing value")
}

// Round-trip: GET returns redacted -> UPDATE with redacted values -> secrets stay unchanged
func TestUpdateEndpointFromProto_RoundTripPreservesSecrets(t *testing.T) {
	originalKey := "-----BEGIN PRIVATE KEY-----\nround-trip-secret\n-----END PRIVATE KEY-----"
	originalHeader := "Bearer round-trip-token"

	original := &sysconf.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
		Timeout:     30 * time.Second,
		TLS: sysconf.OtelExporterTlsConfig{
			Insecure:     true,
			ClientKeyPem: originalKey,
		},
		Headers: map[string]string{
			"Authorization": originalHeader,
		},
		Enabled: true,
	}

	// Simulate GET response: endpointToProto
	proto := &v1.OtelExporterEndpoint{
		TlsClientKeyPem:       redact.RedactedInput,
		TlsInsecure:           true,
		TlsInsecureSkipVerify: true,
		Enabled:               true,
		Endpoint:              original.Endpoint,
		Compression:           original.Compression,
		Protocol:              v1.Protocol_HTTP_PROTOBUF,
		Timeout:               durationpb.New(original.Timeout),
		Headers: map[string]string{
			"Authorization": redact.RedactedInput,
		},
	}

	// Simulate UPDATE: user sends back the redacted proto (no change)
	dst := &sysconf.OtelExporterEndpoint{
		Endpoint:    original.Endpoint,
		Compression: original.Compression,
		Protocol:    original.Protocol,
		Timeout:     original.Timeout,
		TLS: sysconf.OtelExporterTlsConfig{
			ClientKeyPem: originalKey,
		},
		Headers: map[string]string{
			"Authorization": originalHeader,
		},
		Enabled: original.Enabled,
	}

	err := updateEndpointFromProto(dst, proto)
	require.NoError(t, err)

	// Secrets must remain unchanged after round-trip
	assert.Equal(t, originalKey, dst.TLS.ClientKeyPem,
		"TlsClientKeyPem must survive round-trip when redacted")
	assert.Equal(t, originalHeader, dst.Headers["Authorization"],
		"Header value must survive round-trip when redacted")
}

func TestUpdateEndpointFromProto_NilHeadersInitialized(t *testing.T) {
	dst := &sysconf.OtelExporterEndpoint{}
	src := &v1.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    v1.Protocol_HTTP_PROTOBUF,
		Timeout:     durationpb.New(10 * time.Second),
		Headers: map[string]string{
			"X-Log-Source": "dify-audit",
		},
		Enabled: true,
	}

	err := updateEndpointFromProto(dst, src)
	require.NoError(t, err)
	assert.Equal(t, "dify-audit", dst.Headers["X-Log-Source"])
}

func TestAggregateEndpointStatus(t *testing.T) {
	assert.Equal(t, v1.EndpointStatus_ERROR, aggregateEndpointStatus(
		v1.EndpointStatus_RUNNING,
		v1.EndpointStatus_ERROR,
		v1.EndpointStatus_STOPPED,
	))
	assert.Equal(t, v1.EndpointStatus_RUNNING, aggregateEndpointStatus(
		v1.EndpointStatus_RUNNING,
		v1.EndpointStatus_STOPPED,
		v1.EndpointStatus_STOPPED,
	))
	assert.Equal(t, v1.EndpointStatus_STOPPED, aggregateEndpointStatus(
		v1.EndpointStatus_STOPPED,
		v1.EndpointStatus_STOPPED,
		v1.EndpointStatus_STOPPED,
	))
}

func TestMergeLogLines_ThreeSignals(t *testing.T) {
	traceLog := `{"ts":"2026-12-17T01:02:00Z","path":"/v1/traces","status_code":500,"message":"trace err"}`
	metricLog := `{"ts":"2026-12-17T01:01:00Z","path":"/v1/metrics","status_code":502,"message":"metric err"}`
	logSignalLog := `{"ts":"2026-12-17T01:03:00Z","path":"/v1/logs","status_code":503,"message":"log err"}`

	merged := mergeLogLines(traceLog, metricLog, logSignalLog)
	require.Contains(t, merged, "metric err")
	require.Contains(t, merged, "trace err")
	require.Contains(t, merged, "log err")
	// Sorted ascending by timestamp: metric (01:01) -> trace (01:02) -> log (01:03)
	assert.Less(t, indexOf(merged, "metric err"), indexOf(merged, "trace err"))
	assert.Less(t, indexOf(merged, "trace err"), indexOf(merged, "log err"))
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestValidateToggleTarget_RejectsEmptyURLOnEnable(t *testing.T) {
	ep := &sysconf.OtelExporterEndpoint{
		Enabled:     false,
		Endpoint:    "",
		Compression: sysconf.CompressionGzip,
		Protocol:    sysconf.ExporterProtocolHttpProtobuf,
	}
	err := validateToggleTarget(ep, true)
	require.Error(t, err)
	assert.False(t, ep.Enabled)

	// Disabling an empty endpoint always succeeds (and cleans up stale Enabled=true)
	ep.Enabled = true
	require.NoError(t, validateToggleTarget(ep, false))
	assert.False(t, ep.Enabled)

	// Enabling a valid endpoint succeeds
	ep.Endpoint = "http://otel.example.com:4318"
	require.NoError(t, validateToggleTarget(ep, true))
	assert.True(t, ep.Enabled)
}

func TestUpdateEndpointFromProto_DropsRedactedPlaceholderOnNewHeaderKey(t *testing.T) {
	dst := &sysconf.OtelExporterEndpoint{
		Headers: map[string]string{},
	}
	src := &v1.OtelExporterEndpoint{
		Endpoint:    "http://otel.example.com:4318",
		Compression: sysconf.CompressionGzip,
		Protocol:    v1.Protocol_HTTP_PROTOBUF,
		Timeout:     durationpb.New(10 * time.Second),
		Headers: map[string]string{
			"Authorization": redact.RedactedOutput,
			"X-Hidden":      redact.RedactedInput,
			"X-Real":        "real-value",
		},
		Enabled: true,
	}

	require.NoError(t, updateEndpointFromProto(dst, src))
	assert.NotContains(t, dst.Headers, "Authorization")
	assert.NotContains(t, dst.Headers, "X-Hidden")
	assert.Equal(t, "real-value", dst.Headers["X-Real"])
}

func TestResolveUnifiedEndpointFromProto_DedicatedToUnifiedSyncsMetricsSecretsToLogs(t *testing.T) {
	existing := &sysconf.OtelConfig{
		Mode: sysconf.EndpointModeDedicated,
		MetricsEndpoint: sysconf.OtelExporterEndpoint{
			Enabled:     true,
			Endpoint:    "https://metrics.example.com:4318",
			Protocol:    sysconf.ExporterProtocolHttpProtobuf,
			Compression: sysconf.CompressionGzip,
			Timeout:     10 * time.Second,
			Headers: map[string]string{
				"Authorization": "Bearer metrics-real-token",
			},
			TLS: sysconf.OtelExporterTlsConfig{
				ClientCertPem:      "-----BEGIN CERTIFICATE-----\ncert\n-----END CERTIFICATE-----",
				ClientKeyPem:       "-----BEGIN PRIVATE KEY-----\nmetrics-real-key\n-----END PRIVATE KEY-----",
				InsecureSkipVerify: true,
			},
		},
		TracesEndpoint: sysconf.OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "https://traces.example.com:4318",
			Headers: map[string]string{
				"Authorization": "Bearer stale-traces-token",
			},
		},
		LogsEndpoint: sysconf.OtelExporterEndpoint{
			Enabled: false,
			Headers: map[string]string{},
		},
	}

	// Simulate UnifiedForm initialized from MetricsEndpoint and submitted back with redacted placeholders
	req := endpointToProto(&existing.MetricsEndpoint)
	req.Headers["Authorization"] = redact.RedactedInput
	req.TlsClientKeyPem = redact.RedactedInput

	resolved, err := resolveUnifiedEndpointFromProto(existing, req)
	require.NoError(t, err)
	assert.Equal(t, "Bearer metrics-real-token", resolved.Headers["Authorization"])
	assert.Equal(t, "-----BEGIN PRIVATE KEY-----\nmetrics-real-key\n-----END PRIVATE KEY-----", resolved.TLS.ClientKeyPem)
}
