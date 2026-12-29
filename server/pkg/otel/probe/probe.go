package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/langgenius/dify-enterprise/pkg/otel/common"
	"github.com/langgenius/dify-enterprise/pkg/sysconf"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
)

// Protocol defines the OTLP protocol type
type Protocol string

const (
	ProtocolHTTP Protocol = "http"
	ProtocolGRPC Protocol = "grpc"
)

const (
	SignalTrace  common.SignalType = "trace"
	SignalMetric common.SignalType = "metric"
	SignalLog    common.SignalType = "log"
)

const (
	probeMetricName = "dify_enterprise_probe"
	probeTraceName  = "dify_enterprise_probe"
	probeLogName    = "dify_enterprise_probe"
)

// TLSConfig contains TLS configuration for the probe
type TLSConfig struct {
	// CACert is the PEM-encoded CA certificate for server verification
	CACert []byte
	// ClientCert is the PEM-encoded client certificate for mutual TLS
	ClientCert []byte
	// ClientKey is the PEM-encoded client private key for mutual TLS
	ClientKey []byte
	// InsecureSkipVerify skips server certificate verification (not recommended for production)
	InsecureSkipVerify bool
}

// ProbeConfig contains configuration for the OTLP probe.
type ProbeConfig struct {
	// EndpointURL is the full OTLP target URL with scheme, host[:port], and
	// optional path.
	EndpointURL string
	Protocol    Protocol
	Signals     []common.SignalType
	Timeout     time.Duration
	// Insecure is derived from EndpointURL's scheme (http/grpc → true).
	Insecure  bool
	TLSConfig *TLSConfig
	Headers   map[string]string
	// JSONEncoding sends OTLP/JSON instead of protobuf for HTTP probes, matching
	// endpoints configured as http/json.
	JSONEncoding bool
}

// ProbeResult contains the result of a probe operation
type ProbeResult struct {
	// Success indicates if the probe was successful
	Success bool
	// Protocol used for the probe
	Protocol Protocol
	// SignalResults contains results for each signal type
	SignalResults map[common.SignalType]*SignalResult
	// Error contains any error that occurred during probing
	Error error
}

// SignalResult contains the result for a specific signal type
type SignalResult struct {
	// SignalType is the type of signal (trace or metric)
	SignalType common.SignalType
	// Success indicates if this signal probe was successful
	Success bool
	// Error contains any error specific to this signal
	Error error
	// ResponseTime is how long it took to probe this signal
	ResponseTime time.Duration
}

func NewProbeConfigFromEndpointConfig(endpoint *sysconf.OtelExporterEndpoint) (*ProbeConfig, error) {
	u, err := url.Parse(endpoint.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return nil, errors.New("endpoint URL must include scheme and host")
	}

	proto := strings.SplitN(endpoint.Protocol, "/", 2)[0]
	if proto != "http" && proto != "grpc" {
		return nil, errors.New("invalid protocol: " + endpoint.Protocol)
	}

	scheme := strings.ToLower(u.Scheme)
	insecure := scheme == "http" || scheme == "grpc"

	return &ProbeConfig{
		EndpointURL: endpoint.Endpoint,
		Protocol:    Protocol(proto),
		Timeout:     endpoint.Timeout,
		Insecure:    insecure,
		TLSConfig: &TLSConfig{
			CACert:             []byte(endpoint.TLS.CAPem),
			ClientCert:         []byte(endpoint.TLS.ClientCertPem),
			ClientKey:          []byte(endpoint.TLS.ClientKeyPem),
			InsecureSkipVerify: endpoint.TLS.InsecureSkipVerify,
		},
		Headers:      endpoint.Headers,
		JSONEncoding: endpoint.Protocol == sysconf.ExporterProtocolHttpJson,
	}, nil
}

// signalURL appends /v1/{signal} when the URL has no path; otherwise returns
// the URL verbatim so provider-specific paths (e.g. AliCloud ARMS) pass
// through.
func signalURL(rawURL string, signal common.SignalType) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	if u.Path != "" && u.Path != "/" {
		return rawURL, nil
	}
	switch signal {
	case common.SignalTypeTrace:
		u.Path = "/v1/traces"
	case common.SignalTypeMetric:
		u.Path = "/v1/metrics"
	case common.SignalTypeLog:
		u.Path = "/v1/logs"
	default:
		return "", fmt.Errorf("unsupported signal type: %s", signal)
	}
	return u.String(), nil
}

// Probe checks if the given OTLP endpoint is working properly
func Probe(ctx context.Context, cfg *ProbeConfig) (*ProbeResult, error) {
	if cfg.Timeout == 0 {
		cfg.Timeout = 10 * time.Second
	}

	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()

	result := &ProbeResult{
		Protocol:      cfg.Protocol,
		SignalResults: make(map[common.SignalType]*SignalResult),
		Success:       true,
	}

	// If no signals specified, probe all three
	if len(cfg.Signals) == 0 {
		cfg.Signals = []common.SignalType{common.SignalTypeTrace, common.SignalTypeMetric, common.SignalTypeLog}
	}

	for _, signal := range cfg.Signals {
		var signalResult *SignalResult
		var err error

		switch {
		case cfg.Protocol == ProtocolHTTP && cfg.JSONEncoding:
			signalResult, err = probeHTTPJSON(ctx, cfg, signal)
		case signal == common.SignalTypeTrace:
			signalResult, err = probeTrace(ctx, cfg)
		case signal == common.SignalTypeMetric:
			signalResult, err = probeMetric(ctx, cfg)
		case signal == common.SignalTypeLog:
			signalResult, err = probeLog(ctx, cfg)
		default:
			return nil, fmt.Errorf("unsupported signal type: %s", signal)
		}

		if err != nil {
			result.Success = false
			result.Error = err
			return result, err
		}

		result.SignalResults[signal] = signalResult
		if !signalResult.Success {
			result.Success = false
		}
	}

	return result, nil
}

// probeTrace probes the trace endpoint
func probeTrace(ctx context.Context, cfg *ProbeConfig) (*SignalResult, error) {
	startTime := time.Now()
	result := &SignalResult{
		SignalType: common.SignalTypeTrace,
		Success:    false,
	}

	var exporter trace.SpanExporter
	var err error

	switch cfg.Protocol {
	case ProtocolHTTP:
		exporter, err = createHTTPTraceExporter(ctx, cfg)
	case ProtocolGRPC:
		exporter, err = createGRPCTraceExporter(ctx, cfg)
	default:
		result.Error = fmt.Errorf("unsupported protocol: %s", cfg.Protocol)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	if err != nil {
		result.Error = fmt.Errorf("failed to create trace exporter: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}
	defer func() {
		_ = exporter.Shutdown(context.Background())
	}()

	// Create a simple trace provider
	tp := trace.NewTracerProvider(
		trace.WithBatcher(exporter),
	)
	defer func() {
		_ = tp.Shutdown(context.Background())
	}()

	// Try to create and export a test span
	tracer := tp.Tracer("probe")
	_, span := tracer.Start(ctx, probeTraceName)
	span.End()

	// Force flush to ensure the span is exported
	if err := tp.ForceFlush(ctx); err != nil {
		result.Error = fmt.Errorf("failed to flush trace provider: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	result.Success = true
	result.ResponseTime = time.Since(startTime)
	return result, nil
}

// probeMetric probes the metric endpoint
func probeMetric(ctx context.Context, cfg *ProbeConfig) (*SignalResult, error) {
	startTime := time.Now()
	result := &SignalResult{
		SignalType: common.SignalTypeMetric,
		Success:    false,
	}

	var exporter metric.Exporter
	var err error

	switch cfg.Protocol {
	case ProtocolHTTP:
		exporter, err = createHTTPMetricExporter(ctx, cfg)
	case ProtocolGRPC:
		exporter, err = createGRPCMetricExporter(ctx, cfg)
	default:
		result.Error = fmt.Errorf("unsupported protocol: %s", cfg.Protocol)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	if err != nil {
		result.Error = fmt.Errorf("failed to create metric exporter: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}
	defer func() {
		_ = exporter.Shutdown(context.Background())
	}()

	// Create a metric provider
	mp := metric.NewMeterProvider(
		metric.WithReader(metric.NewPeriodicReader(exporter)),
	)
	defer func() {
		_ = mp.Shutdown(context.Background())
	}()

	// Create a test metric
	meter := mp.Meter(probeMetricName)
	counter, err := meter.Int64Counter(probeMetricName)
	if err != nil {
		result.Error = fmt.Errorf("failed to create counter: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	counter.Add(ctx, 1)

	// Force flush to ensure the metric is exported
	if err := mp.ForceFlush(ctx); err != nil {
		result.Error = fmt.Errorf("failed to flush metric provider: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	result.Success = true
	result.ResponseTime = time.Since(startTime)
	return result, nil
}

// probeLog probes the log endpoint
func probeLog(ctx context.Context, cfg *ProbeConfig) (*SignalResult, error) {
	startTime := time.Now()
	result := &SignalResult{
		SignalType: common.SignalTypeLog,
		Success:    false,
	}

	var exporter sdklog.Exporter
	var err error

	switch cfg.Protocol {
	case ProtocolHTTP:
		exporter, err = createHTTPLogExporter(ctx, cfg)
	case ProtocolGRPC:
		exporter, err = createGRPCLogExporter(ctx, cfg)
	default:
		result.Error = fmt.Errorf("unsupported protocol: %s", cfg.Protocol)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	if err != nil {
		result.Error = fmt.Errorf("failed to create log exporter: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}
	defer func() {
		_ = exporter.Shutdown(context.Background())
	}()

	lp := sdklog.NewLoggerProvider(
		sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)),
	)
	defer func() {
		_ = lp.Shutdown(context.Background())
	}()

	logger := lp.Logger("probe")
	var rec otellog.Record
	rec.SetTimestamp(time.Now())
	rec.SetSeverity(otellog.SeverityInfo)
	rec.SetBody(attribute.StringValue(probeLogName))
	logger.Emit(ctx, rec)

	if err := lp.ForceFlush(ctx); err != nil {
		result.Error = fmt.Errorf("failed to flush log provider: %w", err)
		result.ResponseTime = time.Since(startTime)
		return result, result.Error
	}

	result.Success = true
	result.ResponseTime = time.Since(startTime)
	return result, nil
}

// buildTLSConfig creates a tls.Config from TLSConfig
func buildTLSConfig(cfg *TLSConfig) (*tls.Config, error) {
	if cfg == nil {
		return nil, nil
	}

	tlsConfig := &tls.Config{
		InsecureSkipVerify: cfg.InsecureSkipVerify,
	}

	// Load CA certificate if provided
	if len(cfg.CACert) > 0 {
		certPool := x509.NewCertPool()
		if !certPool.AppendCertsFromPEM(cfg.CACert) {
			return nil, fmt.Errorf("failed to append CA certificate")
		}
		tlsConfig.RootCAs = certPool
	}

	// Load client certificate if provided
	if len(cfg.ClientCert) > 0 && len(cfg.ClientKey) > 0 {
		cert, err := tls.X509KeyPair(cfg.ClientCert, cfg.ClientKey)
		if err != nil {
			return nil, fmt.Errorf("failed to load client certificate: %w", err)
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
	}

	return tlsConfig, nil
}

// createHTTPTraceExporter creates an HTTP trace exporter
func createHTTPTraceExporter(ctx context.Context, cfg *ProbeConfig) (trace.SpanExporter, error) {
	endpoint, err := signalURL(cfg.EndpointURL, common.SignalTypeTrace)
	if err != nil {
		return nil, fmt.Errorf("failed to build trace endpoint URL: %w", err)
	}
	opts := []otlptracehttp.Option{
		otlptracehttp.WithEndpointURL(endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlptracehttp.WithInsecure())
	} else if cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build TLS config: %w", err)
		}
		opts = append(opts, otlptracehttp.WithTLSClientConfig(tlsConfig))
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlptracehttp.WithHeaders(cfg.Headers))
	}
	opts = append(opts, otlptracehttp.WithTimeout(cfg.Timeout))

	return otlptracehttp.New(ctx, opts...)
}

// createGRPCTraceExporter creates a gRPC trace exporter
func createGRPCTraceExporter(ctx context.Context, cfg *ProbeConfig) (trace.SpanExporter, error) {
	opts := []otlptracegrpc.Option{
		otlptracegrpc.WithEndpointURL(cfg.EndpointURL),
	}

	if cfg.Insecure {
		opts = append(opts, otlptracegrpc.WithInsecure())
		opts = append(opts, otlptracegrpc.WithDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())))
	} else if cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build TLS config: %w", err)
		}
		opts = append(opts, otlptracegrpc.WithTLSCredentials(credentials.NewTLS(tlsConfig)))
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlptracegrpc.WithHeaders(cfg.Headers))
	}

	opts = append(opts, otlptracegrpc.WithTimeout(cfg.Timeout))

	return otlptracegrpc.New(ctx, opts...)
}

// createHTTPMetricExporter creates an HTTP metric exporter
func createHTTPMetricExporter(ctx context.Context, cfg *ProbeConfig) (metric.Exporter, error) {
	endpoint, err := signalURL(cfg.EndpointURL, common.SignalTypeMetric)
	if err != nil {
		return nil, fmt.Errorf("failed to build metric endpoint URL: %w", err)
	}
	opts := []otlpmetrichttp.Option{
		otlpmetrichttp.WithEndpointURL(endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlpmetrichttp.WithInsecure())
	} else if cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build TLS config: %w", err)
		}
		opts = append(opts, otlpmetrichttp.WithTLSClientConfig(tlsConfig))
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlpmetrichttp.WithHeaders(cfg.Headers))
	}

	opts = append(opts, otlpmetrichttp.WithTimeout(cfg.Timeout))

	return otlpmetrichttp.New(ctx, opts...)
}

// createGRPCMetricExporter creates a gRPC metric exporter
func createGRPCMetricExporter(ctx context.Context, cfg *ProbeConfig) (metric.Exporter, error) {
	opts := []otlpmetricgrpc.Option{
		otlpmetricgrpc.WithEndpointURL(cfg.EndpointURL),
	}

	if cfg.Insecure {
		opts = append(opts, otlpmetricgrpc.WithInsecure())
		opts = append(opts, otlpmetricgrpc.WithDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())))
	} else if cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build TLS config: %w", err)
		}
		opts = append(opts, otlpmetricgrpc.WithTLSCredentials(credentials.NewTLS(tlsConfig)))
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlpmetricgrpc.WithHeaders(cfg.Headers))
	}

	opts = append(opts, otlpmetricgrpc.WithTimeout(cfg.Timeout))

	return otlpmetricgrpc.New(ctx, opts...)
}

// createHTTPLogExporter creates an HTTP log exporter
func createHTTPLogExporter(ctx context.Context, cfg *ProbeConfig) (sdklog.Exporter, error) {
	endpoint, err := signalURL(cfg.EndpointURL, common.SignalTypeLog)
	if err != nil {
		return nil, fmt.Errorf("failed to build log endpoint URL: %w", err)
	}
	opts := []otlploghttp.Option{
		otlploghttp.WithEndpointURL(endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlploghttp.WithInsecure())
	} else if cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build TLS config: %w", err)
		}
		opts = append(opts, otlploghttp.WithTLSClientConfig(tlsConfig))
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlploghttp.WithHeaders(cfg.Headers))
	}

	opts = append(opts, otlploghttp.WithTimeout(cfg.Timeout))

	return otlploghttp.New(ctx, opts...)
}

// createGRPCLogExporter creates a gRPC log exporter
func createGRPCLogExporter(ctx context.Context, cfg *ProbeConfig) (sdklog.Exporter, error) {
	opts := []otlploggrpc.Option{
		otlploggrpc.WithEndpointURL(cfg.EndpointURL),
	}

	if cfg.Insecure {
		opts = append(opts, otlploggrpc.WithInsecure())
		opts = append(opts, otlploggrpc.WithDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())))
	} else if cfg.TLSConfig != nil {
		tlsConfig, err := buildTLSConfig(cfg.TLSConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to build TLS config: %w", err)
		}
		opts = append(opts, otlploggrpc.WithTLSCredentials(credentials.NewTLS(tlsConfig)))
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlploggrpc.WithHeaders(cfg.Headers))
	}

	opts = append(opts, otlploggrpc.WithTimeout(cfg.Timeout))

	return otlploggrpc.New(ctx, opts...)
}
