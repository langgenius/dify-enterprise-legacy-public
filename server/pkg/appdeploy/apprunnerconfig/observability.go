package apprunnerconfig

import (
	"fmt"
	"strings"

	conf "github.com/langgenius/dify-enterprise/pkg/apis/enterprise-conf/v1"
)

type Observability struct {
	Enabled                    bool
	OTLPEndpoint               string
	OTLPProtocol               string
	TracesSamplerRatio         float64
	OTLPAuthHeader             string
	IncludeContent             bool
	RuntimeSignalsEnabled      bool
	TelemetryLogsStdoutEnabled bool
}

func ObservabilityFromConfig(input *conf.Server_AppRunner_Observability) (*Observability, error) {
	endpoint := strings.TrimSpace(input.GetOtlpEndpoint())
	if endpoint == "" {
		return nil, nil
	}
	ratio := input.GetTracesSamplerRatio()
	if ratio < 0 || ratio > 1 {
		return nil, fmt.Errorf("app-runner traces sampler ratio must be in [0,1], got %v", ratio)
	}
	return &Observability{
		Enabled:                    true,
		OTLPEndpoint:               endpoint,
		OTLPProtocol:               strings.TrimSpace(input.GetOtlpProtocol()),
		TracesSamplerRatio:         ratio,
		OTLPAuthHeader:             strings.TrimSpace(input.GetOtlpAuthHeader()),
		IncludeContent:             input.GetIncludeContent(),
		RuntimeSignalsEnabled:      input.GetRuntimeSignalsEnabled(),
		TelemetryLogsStdoutEnabled: input.GetTelemetryLogsStdoutEnabled(),
	}, nil
}
