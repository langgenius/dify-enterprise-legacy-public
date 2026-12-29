package conv

import (
	"reflect"
	"testing"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
)

func newEndpoint(url, protocol string) *sysconf.OtelExporterEndpoint {
	return &sysconf.OtelExporterEndpoint{
		Enabled:     true,
		Endpoint:    url,
		Protocol:    protocol,
		Compression: sysconf.CompressionGzip,
		Timeout:     10 * time.Second,
	}
}

func TestBuildExporterConfig_HTTPNoPath(t *testing.T) {
	cfg := buildExporterConfig(
		newEndpoint("http://otel:4318", sysconf.ExporterProtocolHttpProtobuf),
		common.SignalTypeTrace,
	)
	if cfg["endpoint"] != "http://otel:4318" {
		t.Errorf("endpoint = %v, want base URL so collector appends /v1/traces", cfg["endpoint"])
	}
	if _, ok := cfg["traces_endpoint"]; ok {
		t.Errorf("traces_endpoint should not be set when path empty")
	}
}

func TestBuildExporterConfig_HTTPWithPath_ARMS(t *testing.T) {
	armsURL := "http://tracing-analysis-dc-sh.aliyuncs.com/adapt_xyz/api/otlp/traces"
	cfg := buildExporterConfig(
		newEndpoint(armsURL, sysconf.ExporterProtocolHttpProtobuf),
		common.SignalTypeTrace,
	)
	if cfg["traces_endpoint"] != armsURL {
		t.Errorf("traces_endpoint = %v, want %v (ARMS path must not be double-suffixed)", cfg["traces_endpoint"], armsURL)
	}
	if _, ok := cfg["endpoint"]; ok {
		t.Errorf("endpoint should not be set when path present")
	}
}

func TestBuildExporterConfig_HTTPMetricsWithPath(t *testing.T) {
	armsURL := "http://tracing-analysis-dc-sh.aliyuncs.com/adapt_xyz/api/otlp/metrics"
	cfg := buildExporterConfig(
		newEndpoint(armsURL, sysconf.ExporterProtocolHttpProtobuf),
		common.SignalTypeMetric,
	)
	if cfg["metrics_endpoint"] != armsURL {
		t.Errorf("metrics_endpoint = %v, want %v", cfg["metrics_endpoint"], armsURL)
	}
}

func TestBuildExporterConfig_GRPCStripsScheme(t *testing.T) {
	tests := []struct {
		name        string
		endpoint    string
		wantHost    string
		wantInsecur bool
	}{
		{"grpc strips and marks insecure", "grpc://otel:4317", "otel:4317", true},
		{"grpcs strips and keeps TLS", "grpcs://otel:4317", "otel:4317", false},
		{"http used as grpc passthrough", "http://otel:4317", "otel:4317", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := buildExporterConfig(
				newEndpoint(tt.endpoint, sysconf.ExporterProtocolGrpc),
				common.SignalTypeTrace,
			)
			if cfg["endpoint"] != tt.wantHost {
				t.Errorf("endpoint = %v, want %v (collector gRPC exporter rejects schemes)", cfg["endpoint"], tt.wantHost)
			}
			tls := cfg["tls"].(Json)
			if tls["insecure"] != tt.wantInsecur {
				t.Errorf("tls.insecure = %v, want %v", tls["insecure"], tt.wantInsecur)
			}
		})
	}
}

func TestBuildExporterConfig_HTTPRootPathTreatedAsEmpty(t *testing.T) {
	cfg := buildExporterConfig(
		newEndpoint("http://otel:4318/", sysconf.ExporterProtocolHttpProtobuf),
		common.SignalTypeTrace,
	)
	if _, ok := cfg["traces_endpoint"]; ok {
		t.Errorf("root-only path should fall through to base endpoint")
	}
}

func TestToConfig_LogsPipelineForAppRunner(t *testing.T) {
	cfg := ToConfig(&sysconf.OtelConfig{
		TracesEndpoint:  *newEndpoint("grpc://otel:4317", sysconf.ExporterProtocolGrpc),
		MetricsEndpoint: *newEndpoint("grpc://otel:4317", sysconf.ExporterProtocolGrpc),
	})

	logs := cfg.Service.Pipelines.Logs
	if logs == nil {
		t.Fatalf("Pipelines.Logs must always be present")
	}

	wantReceivers := []string{OtlpRecv}
	if got := logs[Receivers]; !reflect.DeepEqual(got, wantReceivers) {
		t.Errorf("logs receivers = %v, want %v", got, wantReceivers)
	}
	wantExporters := []string{AppRunnerLogExporter}
	if got := logs[Exporters]; !reflect.DeepEqual(got, wantExporters) {
		t.Errorf("logs exporters = %v, want %v", got, wantExporters)
	}
	if _, ok := logs[Processors]; ok {
		t.Errorf("logs pipeline should have no processors; got %v", logs[Processors])
	}
	if _, ok := cfg.Exporters[AppRunnerLogExporter]; !ok {
		t.Errorf("cfg.Exporters missing %q (must be registered top-level)", AppRunnerLogExporter)
	}
}

func TestToConfig_LogsPipelineWithExternalExporter(t *testing.T) {
	cfg := ToConfig(&sysconf.OtelConfig{
		TracesEndpoint:  *newEndpoint("grpc://otel:4317", sysconf.ExporterProtocolGrpc),
		MetricsEndpoint: *newEndpoint("grpc://otel:4317", sysconf.ExporterProtocolGrpc),
		LogsEndpoint:    *newEndpoint("http://otel:4318/custom/logs", sysconf.ExporterProtocolHttpJson),
	})

	logs := cfg.Service.Pipelines.Logs
	wantExporters := []string{AppRunnerLogExporter, OtlpHttpDelegateLogs}
	if got := logs[Exporters]; !reflect.DeepEqual(got, wantExporters) {
		t.Errorf("logs exporters = %v, want %v", got, wantExporters)
	}

	expCfg, ok := cfg.Exporters[OtlpHttpDelegateLogs].(Json)
	if !ok {
		t.Fatalf("cfg.Exporters missing %q", OtlpHttpDelegateLogs)
	}
	if expCfg["logs_endpoint"] != "http://otel:4318/custom/logs" {
		t.Errorf("logs_endpoint = %v, want http://otel:4318/custom/logs", expCfg["logs_endpoint"])
	}
	if expCfg["encoding"] != "json" {
		t.Errorf("encoding = %v, want json", expCfg["encoding"])
	}
	if _, ok := cfg.Extensions[enterpriseLogExtension()]; !ok {
		t.Errorf("cfg.Extensions missing %q", enterpriseLogExtension())
	}
}

func TestToConfig_SkipsEnabledEndpointWithEmptyURL(t *testing.T) {
	cfg := ToConfig(&sysconf.OtelConfig{
		LogsEndpoint: sysconf.OtelExporterEndpoint{
			Enabled:  true,
			Endpoint: "   ",
			Protocol: sysconf.ExporterProtocolHttpProtobuf,
		},
	})

	if _, ok := cfg.Exporters[OtlpHttpDelegateLogs]; ok {
		t.Errorf("OtlpHttpDelegateLogs must not be registered when endpoint URL is empty")
	}
	wantExporters := []string{AppRunnerLogExporter}
	if got := cfg.Service.Pipelines.Logs[Exporters]; !reflect.DeepEqual(got, wantExporters) {
		t.Errorf("logs exporters = %v, want %v", got, wantExporters)
	}
}

func TestBuildTLSConfig_OmitsIncompleteClientCertPair(t *testing.T) {
	ep := newEndpoint("https://otel:4318", sysconf.ExporterProtocolHttpProtobuf)
	ep.TLS.ClientCertPem = ""
	ep.TLS.ClientKeyPem = "-----BEGIN PRIVATE KEY-----\nkey\n-----END PRIVATE KEY-----"

	tlsCfg := buildTLSConfig(ep)
	if _, ok := tlsCfg["cert_pem"]; ok {
		t.Errorf("cert_pem must be omitted when cert/key pair is incomplete")
	}
	if _, ok := tlsCfg["key_pem"]; ok {
		t.Errorf("key_pem must be omitted when cert/key pair is incomplete")
	}
}
