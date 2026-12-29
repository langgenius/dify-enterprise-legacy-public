package conv

import (
	"fmt"
	"maps"
	"net/url"
	"os"
	"strings"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/otel/exporters/apprunnerlog"
	"github.com/langgenius/dify-enterprise/pkg/otel/exporters/logging"
	"github.com/langgenius/dify-enterprise/pkg/otel/exporters/tokenquota"
	"github.com/langgenius/dify-enterprise/pkg/otel/extensions/enterprise"
	"github.com/langgenius/dify-enterprise/pkg/otel/processors/enterprisereporter"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"go.yaml.in/yaml/v2"
)

type Json = map[string]any

// otel components
const (

	// exporters
	OtlpGrpcDelegateTraces  = "otlp_grpc/traces"
	OtlpHttpDelegateTraces  = "otlp_http/traces"
	OtlpGrpcDelegateMetrics = "otlp_grpc/metrics"
	OtlpHttpDelegateMetrics = "otlp_http/metrics"
	OtlpGrpcDelegateLogs    = "otlp_grpc/logs"
	OtlpHttpDelegateLogs    = "otlp_http/logs"
	LogExporter             = logging.TypeStr
	AppRunnerLogExporter    = apprunnerlog.TypeStr
	TokenQuotaExporter      = tokenquota.TypeStr
	// PrometheusExternal is the exporter ID for the Prometheus scrape endpoint (port 8889).
	// Use "prometheus" so the component ID has no slash and is reliably parsed by the collector.
	PrometheusExternal = "prometheus"

	// receivers
	OtlpRecv           = "otlp/receiver"
	PrometheusInternal = "prometheus/internal"

	// extensions
	BearerTokenAuthExtension = "bearertokenauth"
)

const (
	EnvTraceSendingQueueSize  = "TRACE_SENDING_QUEUE_SIZE"
	EnvMetricSendingQueueSize = "METRIC_SENDING_QUEUE_SIZE"
	EnvLogSendingQueueSize    = "LOG_SENDING_QUEUE_SIZE"
	EnvApiKey                 = "API_KEY"
	RedisDSN                  = "REDIS_DSN"
	EnterpriseDSN             = "ENTERPRISE_DSN"
)

func envRef(env string) string {
	return "${env:" + env + "}"
}
func envRefOrDefault(env string, defaultValue string) string {
	return "${env:" + env + ":-" + defaultValue + "}"
}

func enterpriseTraceExtension() string {
	return enterprise.Name + "/" + string(common.SignalTypeTrace)
}
func enterpriseMetricExtension() string {
	return enterprise.Name + "/" + string(common.SignalTypeMetric)
}
func enterpriseLogExtension() string {
	return enterprise.Name + "/" + string(common.SignalTypeLog)
}

const (
	Receivers  = "receivers"
	Exporters  = "exporters"
	Processors = "processors"
	Service    = "service"

	LocalReceiverPort   = 4317
	MetricsPort         = 8888
	MetricsExternalPort = 8889
)

type pipelineConfig struct {
	Traces  map[string][]string `yaml:"traces,omitempty"`
	Metrics map[string][]string `yaml:"metrics,omitempty"`
	Logs    map[string][]string `yaml:"logs,omitempty"`
}

type serviceConfig struct {
	Pipelines  pipelineConfig `yaml:"pipelines"`
	Extensions []string       `yaml:"extensions"`
	Telemetry  Json           `yaml:"telemetry"`
}

type OtelCollectorConfig struct {
	Receivers  Json          `yaml:"receivers"`
	Exporters  Json          `yaml:"exporters"`
	Service    serviceConfig `yaml:"service"`
	Extensions Json          `yaml:"extensions"`
	Processors Json          `yaml:"processors"`
}

func (c *OtelCollectorConfig) AsMap() (Json, error) {
	yamlBytes, err := yaml.Marshal(c)
	if err != nil {
		return nil, err
	}
	var out Json
	if err := yaml.Unmarshal(yamlBytes, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func buildTLSConfig(endpoint *sysconf.OtelExporterEndpoint) Json {
	tlsCfg := Json{
		"insecure":             sysconf.IsPlaintextEndpoint(endpoint.Endpoint),
		"insecure_skip_verify": endpoint.TLS.InsecureSkipVerify,
		"ca_pem":               endpoint.TLS.CAPem,
	}
	certPem := strings.TrimSpace(endpoint.TLS.ClientCertPem)
	keyPem := strings.TrimSpace(endpoint.TLS.ClientKeyPem)
	if certPem != "" && keyPem != "" {
		tlsCfg["cert_pem"] = endpoint.TLS.ClientCertPem
		tlsCfg["key_pem"] = endpoint.TLS.ClientKeyPem
	}
	return tlsCfg
}

// httpEndpointKey returns the otlphttpexporter config key/value pair for a
// given signal. When the configured URL has no path, the collector appends
// the standard /v1/{signal} suffix from `endpoint`. When a path is present
// (e.g. AliCloud ARMS' /api/otlp/traces), we set the per-signal override to
// stop the collector from double-appending.
func httpEndpointKey(rawURL string, signal common.SignalType) (string, string) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Path == "" || u.Path == "/" {
		return "endpoint", rawURL
	}
	switch signal {
	case common.SignalTypeTrace:
		return "traces_endpoint", rawURL
	case common.SignalTypeMetric:
		return "metrics_endpoint", rawURL
	case common.SignalTypeLog:
		return "logs_endpoint", rawURL
	}
	return "endpoint", rawURL
}

// grpcEndpoint strips the grpc:// or grpcs:// scheme prefix; the OTEL
// collector's gRPC exporter only accepts host:port and derives transport
// security from the tls.insecure flag.
func grpcEndpoint(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		switch strings.ToLower(u.Scheme) {
		case "grpc", "grpcs", "http", "https":
			return u.Host
		}
	}
	return rawURL
}

func buildBaseExporterConfig(endpoint *sysconf.OtelExporterEndpoint, endpointType common.SignalType) Json {
	var queueSizePlaceholder string
	switch endpointType {
	case common.SignalTypeTrace:
		queueSizePlaceholder = envRefOrDefault(EnvTraceSendingQueueSize, "50")
	case common.SignalTypeMetric:
		queueSizePlaceholder = envRefOrDefault(EnvMetricSendingQueueSize, "50")
	case common.SignalTypeLog:
		queueSizePlaceholder = envRefOrDefault(EnvLogSendingQueueSize, "50")
	}
	return Json{
		"tls":         buildTLSConfig(endpoint),
		"compression": endpoint.Compression,
		"timeout":     endpoint.Timeout.String(),
		"headers":     endpoint.Headers,
		"middlewares": []Json{{"id": enterprise.Name + "/" + string(endpointType)}},
		"sending_queue": Json{
			"queue_size": queueSizePlaceholder,
		},
	}
}

func buildExporterConfig(endpoint *sysconf.OtelExporterEndpoint, endpointType common.SignalType) Json {
	protoAndEncoding := strings.Split(endpoint.Protocol, "/")
	baseConfig := buildBaseExporterConfig(endpoint, endpointType)

	switch protoAndEncoding[0] {
	case "grpc":
		baseConfig["endpoint"] = grpcEndpoint(endpoint.Endpoint)
		maps.Copy(baseConfig, endpoint.GrpcExtra)
		return baseConfig
	case "http":
		key, value := httpEndpointKey(endpoint.Endpoint, endpointType)
		baseConfig[key] = value
		encoding := "proto"
		if len(protoAndEncoding) > 1 {
			if protoAndEncoding[1] == "json" {
				encoding = "json"
			}
			if protoAndEncoding[1] == "protobuf" {
				encoding = "proto"
			}
		}
		baseConfig["encoding"] = encoding
		maps.Copy(baseConfig, endpoint.HttpExtra)
		return baseConfig
	default:
		return Json{}
	}
}

func buiildSelfTelemetryPull() Json {
	return Json{
		"prometheus": Json{
			"host": "0.0.0.0",
			"port": MetricsPort,
			"with_resource_constant_labels": Json{
				"included": []string{
					common.SelfTelemetryLabelKey,
				},
			},
		},
	}
}

func buildPrometheusExternalExporter() Json {
	return Json{
		"endpoint": fmt.Sprintf("0.0.0.0:%d", MetricsExternalPort),
	}
}

func getExporterName(protocol string, signal common.SignalType) string {
	if strings.HasPrefix(protocol, "grpc") {
		switch signal {
		case common.SignalTypeTrace:
			return OtlpGrpcDelegateTraces
		case common.SignalTypeLog:
			return OtlpGrpcDelegateLogs
		default:
			return OtlpGrpcDelegateMetrics
		}
	}
	if strings.HasPrefix(protocol, "http") {
		switch signal {
		case common.SignalTypeTrace:
			return OtlpHttpDelegateTraces
		case common.SignalTypeLog:
			return OtlpHttpDelegateLogs
		default:
			return OtlpHttpDelegateMetrics
		}
	}
	return ""
}

func isEndpointActive(endpoint *sysconf.OtelExporterEndpoint) bool {
	return endpoint != nil && endpoint.Enabled && strings.TrimSpace(endpoint.Endpoint) != ""
}

func buildExporterList(endpoint *sysconf.OtelExporterEndpoint, signal common.SignalType) []string {
	var exporters []string
	if signal == common.SignalTypeLog {
		exporters = []string{AppRunnerLogExporter}
	} else {
		exporters = []string{LogExporter}
	}
	if isEndpointActive(endpoint) {
		if name := getExporterName(endpoint.Protocol, signal); name != "" {
			exporters = append(exporters, name)
		}
	}
	if signal == common.SignalTypeMetric {
		exporters = append(exporters, PrometheusExternal, TokenQuotaExporter)
	}
	return exporters
}

func isAuthEnabled() bool {
	return os.Getenv("API_KEY") != ""
}

func getServerAuth() Json {
	if isAuthEnabled() {
		return Json{
			"authenticator": BearerTokenAuthExtension,
		}
	}
	return nil
}

func defaultReceivers() Json {
	grpc := Json{
		"endpoint": "0.0.0.0:4317",
	}
	http := Json{
		"endpoint": "0.0.0.0:4318",
	}
	if isAuthEnabled() {
		grpc["auth"] = getServerAuth()
		http["auth"] = getServerAuth()
	}
	return Json{
		OtlpRecv: Json{
			"protocols": Json{
				"grpc": grpc,
				"http": http,
			},
		},
		PrometheusInternal: Json{
			"config": Json{
				"scrape_configs": []Json{
					{
						"job_name":        "self-telemetry",
						"scrape_interval": "15s",
						"static_configs": []Json{
							{
								"targets": []string{fmt.Sprintf("localhost:%d", MetricsPort)},
							},
						},
					},
				},
			},
		},
	}
}

func buildSelfTelemetryMetrics() Json {
	return Json{
		"resource": map[string]string{
			common.SelfTelemetryLabelKey: common.SelfTelemetryLabelValue,
		},
		"metrics": Json{
			"readers": []Json{
				{
					"pull": Json{
						"exporter": buiildSelfTelemetryPull(),
					},
				},
			},
		},
	}
}

func buildExtensions() Json {
	ret := Json{
		enterpriseTraceExtension(): Json{
			"redis_dsn":     envRef(RedisDSN),
			"endpoint_type": string(common.SignalTypeTrace),
		},
		enterpriseMetricExtension(): Json{
			"redis_dsn":     envRef(RedisDSN),
			"endpoint_type": string(common.SignalTypeMetric),
		},
		enterpriseLogExtension(): Json{
			"redis_dsn":     envRef(RedisDSN),
			"endpoint_type": string(common.SignalTypeLog),
		},
	}
	if isAuthEnabled() {
		ret[BearerTokenAuthExtension] = Json{
			"scheme": "Bearer",
			"tokens": []string{
				envRef(EnvApiKey),
			},
		}
	}
	return ret
}

func buildProcessors() Json {
	return Json{
		enterprisereporter.TypeStr: Json{},
	}
}

func ToConfig(config *sysconf.OtelConfig) *OtelCollectorConfig {
	exporters := Json{
		LogExporter:          Json{},
		AppRunnerLogExporter: Json{},
		PrometheusExternal:   buildPrometheusExternalExporter(),
		TokenQuotaExporter: Json{
			"runtime_redis_dsn": envRef(RedisDSN),
		},
	}

	if isEndpointActive(&config.TracesEndpoint) {
		exporterName := getExporterName(config.TracesEndpoint.Protocol, common.SignalTypeTrace)
		if exporterName != "" {
			exporters[exporterName] = buildExporterConfig(&config.TracesEndpoint, common.SignalTypeTrace)
		}
	}

	if isEndpointActive(&config.MetricsEndpoint) {
		exporterName := getExporterName(config.MetricsEndpoint.Protocol, common.SignalTypeMetric)
		if exporterName != "" {
			exporters[exporterName] = buildExporterConfig(&config.MetricsEndpoint, common.SignalTypeMetric)
		}
	}

	if isEndpointActive(&config.LogsEndpoint) {
		exporterName := getExporterName(config.LogsEndpoint.Protocol, common.SignalTypeLog)
		if exporterName != "" {
			exporters[exporterName] = buildExporterConfig(&config.LogsEndpoint, common.SignalTypeLog)
		}
	}

	extensionsList := []string{
		enterpriseTraceExtension(),
		enterpriseMetricExtension(),
		enterpriseLogExtension(),
	}
	if isAuthEnabled() {
		extensionsList = append(extensionsList, BearerTokenAuthExtension)
	}

	return &OtelCollectorConfig{
		Extensions: buildExtensions(),
		Receivers:  defaultReceivers(),
		Exporters:  exporters,
		Processors: buildProcessors(),
		Service: serviceConfig{
			Extensions: extensionsList,
			Pipelines: pipelineConfig{
				Traces: map[string][]string{
					Receivers: {OtlpRecv},
					Exporters: buildExporterList(&config.TracesEndpoint, common.SignalTypeTrace),
				},
				Metrics: map[string][]string{
					Receivers:  {OtlpRecv, PrometheusInternal},
					Exporters:  buildExporterList(&config.MetricsEndpoint, common.SignalTypeMetric),
					Processors: {enterprisereporter.TypeStr},
				},
				Logs: map[string][]string{
					Receivers: {OtlpRecv},
					Exporters: buildExporterList(&config.LogsEndpoint, common.SignalTypeLog),
				},
			},
			Telemetry: buildSelfTelemetryMetrics(),
		},
	}
}
