package probe

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
)

// otlpJSONProbeBody returns a minimal, valid OTLP/JSON export request for the
// given signal. The collector's otlphttp exporter sends the same encoding when
// an endpoint is configured as http/json, so probing with it keeps the
// connectivity test consistent with real exports.
func otlpJSONProbeBody(signal common.SignalType) ([]byte, error) {
	nowNano := fmt.Sprintf("%d", time.Now().UnixNano())
	resource := `{"attributes":[{"key":"service.name","value":{"stringValue":"dify-enterprise-probe"}}]}`
	switch signal {
	case common.SignalTypeTrace:
		return []byte(`{"resourceSpans":[{"resource":` + resource + `,"scopeSpans":[{"scope":{"name":"probe"},"spans":[{` +
			`"traceId":"5b8efff798038103d269b633813fc60c","spanId":"eee19b7ec3c1b174","name":"` + probeTraceName + `",` +
			`"kind":1,"startTimeUnixNano":"` + nowNano + `","endTimeUnixNano":"` + nowNano + `"}]}]}]}`), nil
	case common.SignalTypeMetric:
		return []byte(`{"resourceMetrics":[{"resource":` + resource + `,"scopeMetrics":[{"scope":{"name":"probe"},"metrics":[{` +
			`"name":"` + probeMetricName + `","sum":{"aggregationTemporality":2,"isMonotonic":true,"dataPoints":[{` +
			`"asInt":"1","timeUnixNano":"` + nowNano + `"}]}}]}]}]}`), nil
	case common.SignalTypeLog:
		return []byte(`{"resourceLogs":[{"resource":` + resource + `,"scopeLogs":[{"scope":{"name":"probe"},"logRecords":[{` +
			`"timeUnixNano":"` + nowNano + `","severityNumber":9,"severityText":"INFO","body":{"stringValue":"` + probeLogName + `"}}]}]}]}`), nil
	default:
		return nil, fmt.Errorf("unsupported signal type: %s", signal)
	}
}

// probeHTTPJSON posts an OTLP/JSON payload to the signal's HTTP endpoint.
func probeHTTPJSON(ctx context.Context, cfg *ProbeConfig, signal common.SignalType) (*SignalResult, error) {
	startTime := time.Now()
	result := &SignalResult{SignalType: signal}

	fail := func(err error) (*SignalResult, error) {
		result.Error = err
		result.ResponseTime = time.Since(startTime)
		return result, err
	}

	endpoint, err := signalURL(cfg.EndpointURL, signal)
	if err != nil {
		return fail(fmt.Errorf("failed to build %s endpoint URL: %w", signal, err))
	}
	body, err := otlpJSONProbeBody(signal)
	if err != nil {
		return fail(err)
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if !cfg.Insecure && cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return fail(fmt.Errorf("failed to build TLS config: %w", err))
		}
		transport.TLSClientConfig = tlsConfig
	}
	client := &http.Client{Transport: transport, Timeout: cfg.Timeout}
	defer client.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fail(fmt.Errorf("failed to create %s probe request: %w", signal, err))
	}
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fail(fmt.Errorf("failed to export %s probe: %w", signal, err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fail(fmt.Errorf("%s probe to %s responded with HTTP %d: %s", signal, endpoint, resp.StatusCode, string(respBody)))
	}

	result.Success = true
	result.ResponseTime = time.Since(startTime)
	return result, nil
}
