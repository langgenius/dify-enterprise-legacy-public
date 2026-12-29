package sysconf

import (
	"strings"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/util/redact"
)

// migrateLegacyEndpointSchemes upgrades legacy bare host:port endpoints into
// scheme'd URLs by reading the deprecated tls.Insecure flag, and backfills
// default fields for newly added signals (such as logs_endpoint on legacy rows).
// In-memory only; persists on the next save.
func migrateLegacyEndpointSchemes(cfg *OtelConfig) {
	if cfg == nil {
		return
	}
	migrateLegacyEndpointScheme(&cfg.MetricsEndpoint)
	migrateLegacyEndpointScheme(&cfg.TracesEndpoint)
	migrateLegacyEndpointScheme(&cfg.LogsEndpoint)

	// Legacy unified-mode rows saved before logs_endpoint existed only carry
	// metrics_endpoint and traces_endpoint. Switch them to Dedicated mode with
	// LogsEndpoint disabled (Enabled=false, Endpoint="") so upgrading never
	// starts pushing logs externally without explicit user opt-in and never
	// breaks backends that only accept metrics and traces.
	if cfg.Mode == EndpointModeUnified && strings.TrimSpace(cfg.LogsEndpoint.Endpoint) == "" {
		if strings.TrimSpace(cfg.MetricsEndpoint.Endpoint) != "" || strings.TrimSpace(cfg.TracesEndpoint.Endpoint) != "" {
			cfg.Mode = EndpointModeDedicated
			cfg.LogsEndpoint.Enabled = false
		}
	}

	normalizeOtelEndpointDefaults(&cfg.MetricsEndpoint)
	normalizeOtelEndpointDefaults(&cfg.TracesEndpoint)
	normalizeOtelEndpointDefaults(&cfg.LogsEndpoint)
}

func normalizeOtelEndpointDefaults(ep *OtelExporterEndpoint) {
	if ep == nil {
		return
	}
	if ep.Headers == nil {
		ep.Headers = make(map[string]string)
	}
	if ep.Compression == "" {
		ep.Compression = CompressionGzip
	}
	if ep.Protocol == "" {
		ep.Protocol = ExporterProtocolHttpProtobuf
	}
	if ep.Timeout == 0 {
		ep.Timeout = 10 * time.Second
	}
	if redact.IsRedacted(ep.TLS.ClientKeyPem) {
		ep.TLS.ClientKeyPem = ""
	}
}

func migrateLegacyEndpointScheme(ep *OtelExporterEndpoint) {
	if ep == nil || ep.Endpoint == "" {
		return
	}
	if strings.Contains(ep.Endpoint, "://") {
		return
	}
	if ep.TLS.Insecure {
		ep.Endpoint = "http://" + ep.Endpoint
	} else {
		ep.Endpoint = "https://" + ep.Endpoint
	}
}
