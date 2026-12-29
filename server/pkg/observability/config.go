package observability

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

type Config struct {
	Endpoint              string
	Protocol              string
	Headers               map[string]string
	AuthHeader            string
	TracesSamplerRatio    float64
	DeploymentEnvironment string
	MetricExportInterval  time.Duration
	ServiceInstanceID     string
}

var sensitiveOTLPHeaderKeys = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"x-api-key":           {},
	"api-key":             {},
}

func isSensitiveOTLPHeaderKey(k string) bool {
	_, ok := sensitiveOTLPHeaderKeys[strings.ToLower(strings.TrimSpace(k))]
	return ok
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Endpoint) == "" {
		return errors.New("endpoint is required")
	}
	if _, err := url.Parse(c.Endpoint); err != nil {
		return fmt.Errorf("invalid endpoint URL: %w", err)
	}
	switch strings.TrimSpace(c.Protocol) {
	case "", "grpc", "http/protobuf":
	default:
		return fmt.Errorf("unsupported protocol %q", c.Protocol)
	}
	if c.TracesSamplerRatio < 0 || c.TracesSamplerRatio > 1 {
		return fmt.Errorf(
			"traces_sampler_ratio must be in [0,1]; got %v",
			c.TracesSamplerRatio,
		)
	}
	for k := range c.Headers {
		if isSensitiveOTLPHeaderKey(k) {
			return fmt.Errorf(
				"sensitive header %q must be passed via Config.AuthHeader, not Headers",
				k,
			)
		}
	}
	if strings.TrimSpace(c.Protocol) == "http/protobuf" {
		if u, err := url.Parse(c.Endpoint); err == nil {
			if p := strings.Trim(u.Path, "/"); p != "" {
				return fmt.Errorf(
					"endpoint path %q is not allowed; "+
						"OTLP signals share the endpoint and would all be routed to the same path, "+
						"silently breaking traces, metrics, or logs",
					u.Path,
				)
			}
		}
	}
	return nil
}

func (o *Observability) SetupFromConfig(serviceName, serviceVersion string, cfg Config) error {
	if o.shutdown != nil {
		return errors.New("observability: SetupFromConfig already initialized; refusing to overwrite (would leak previous provider goroutines)")
	}
	if err := cfg.Validate(); err != nil {
		return err
	}

	deployEnv := cfg.DeploymentEnvironment
	if strings.TrimSpace(deployEnv) == "" {
		deployEnv = deploymentEnvironment()
	}
	resourceAttributes := []attribute.KeyValue{
		semconv.ServiceName(serviceName),
		semconv.ServiceVersion(serviceVersion),
		semconv.DeploymentEnvironment(deployEnv),
	}
	if instanceID := strings.TrimSpace(cfg.ServiceInstanceID); instanceID != "" {
		resourceAttributes = append(resourceAttributes, semconv.ServiceInstanceID(instanceID))
	}
	res, err := resource.New(context.Background(),
		resource.WithFromEnv(),
		resource.WithProcess(),
		resource.WithHost(),
		resource.WithAttributes(resourceAttributes...),
	)
	if err != nil {
		return fmt.Errorf("create resource: %w", err)
	}

	headers := mergeHeaders(cfg.Headers, cfg.AuthHeader)

	traceExp, err := newTraceExporter(cfg.Protocol, cfg.Endpoint, headers)
	if err != nil {
		return fmt.Errorf("build trace exporter: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithBatcher(traceExp),
		// Business spans name themselves after the workflow run they describe;
		// see difyid.IDGenerator. Infrastructure spans fall through to random
		// ids exactly as before.
		sdktrace.WithIDGenerator(difyid.IDGenerator{}),
		sdktrace.WithSampler(sdktrace.ParentBased(
			sdktrace.TraceIDRatioBased(cfg.TracesSamplerRatio),
		)),
	)

	metricExp, err := newMetricExporter(cfg.Protocol, cfg.Endpoint, headers)
	if err != nil {
		_ = tp.Shutdown(context.Background())
		return fmt.Errorf("build metric exporter: %w", err)
	}
	readerOpts := []sdkmetric.PeriodicReaderOption{}
	if cfg.MetricExportInterval > 0 {
		readerOpts = append(readerOpts, sdkmetric.WithInterval(cfg.MetricExportInterval))
	}
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp, readerOpts...)),
	)

	logExp, err := newLogExporter(cfg.Protocol, cfg.Endpoint, headers)
	if err != nil {
		_ = tp.Shutdown(context.Background())
		_ = mp.Shutdown(context.Background())
		return fmt.Errorf("build log exporter: %w", err)
	}
	lp := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp,
			sdklog.WithMaxQueueSize(logBatchProcessorMaxQueueSize),
		)),
	)

	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	global.SetLoggerProvider(lp)

	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.Error("otel SDK error", "error", err)
	}))

	slog.Info("otel SDK initialized (from config)",
		"service", serviceName,
		"version", serviceVersion,
		"environment", deployEnv,
		"endpoint", cfg.Endpoint,
		"protocol", cmp.Or(strings.TrimSpace(cfg.Protocol), "grpc"),
		"sampler_ratio", cfg.TracesSamplerRatio,
		"auth_configured", cfg.AuthHeader != "",
		"log_queue_size", logBatchProcessorMaxQueueSize,
		"metric_export_interval", metricExportIntervalDisplay(cfg.MetricExportInterval),
	)

	o.shutdown = func(ctx context.Context) error {
		err := errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx), lp.Shutdown(ctx))
		o.shutdown = nil
		return err
	}
	return nil
}

const logBatchProcessorMaxQueueSize = 16384

type endpointParts struct {
	host string
	tls  bool
}

func parseEndpoint(s string) endpointParts {
	out := endpointParts{host: s}
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		out.host = u.Host
		out.tls = u.Scheme == "https"
	}
	return out
}

func newTraceExporter(protocol, endpoint string, headers map[string]string) (sdktrace.SpanExporter, error) {
	ep := parseEndpoint(endpoint)
	switch strings.TrimSpace(protocol) {
	case "", "grpc":
		opts := []otlptracegrpc.Option{otlptracegrpc.WithEndpoint(ep.host)}
		if !ep.tls {
			opts = append(opts, otlptracegrpc.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlptracegrpc.WithHeaders(headers))
		}
		return otlptrace.New(context.Background(), otlptracegrpc.NewClient(opts...))
	case "http/protobuf":
		opts := []otlptracehttp.Option{otlptracehttp.WithEndpoint(ep.host)}
		if !ep.tls {
			opts = append(opts, otlptracehttp.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlptracehttp.WithHeaders(headers))
		}
		return otlptracehttp.New(context.Background(), opts...)
	default:
		return nil, fmt.Errorf("unsupported protocol %q", protocol)
	}
}

func newMetricExporter(protocol, endpoint string, headers map[string]string) (sdkmetric.Exporter, error) {
	ep := parseEndpoint(endpoint)
	switch strings.TrimSpace(protocol) {
	case "", "grpc":
		opts := []otlpmetricgrpc.Option{otlpmetricgrpc.WithEndpoint(ep.host)}
		if !ep.tls {
			opts = append(opts, otlpmetricgrpc.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlpmetricgrpc.WithHeaders(headers))
		}
		return otlpmetricgrpc.New(context.Background(), opts...)
	case "http/protobuf":
		opts := []otlpmetrichttp.Option{otlpmetrichttp.WithEndpoint(ep.host)}
		if !ep.tls {
			opts = append(opts, otlpmetrichttp.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlpmetrichttp.WithHeaders(headers))
		}
		return otlpmetrichttp.New(context.Background(), opts...)
	default:
		return nil, fmt.Errorf("unsupported protocol %q", protocol)
	}
}

func newLogExporter(protocol, endpoint string, headers map[string]string) (sdklog.Exporter, error) {
	ep := parseEndpoint(endpoint)
	switch strings.TrimSpace(protocol) {
	case "", "grpc":
		opts := []otlploggrpc.Option{otlploggrpc.WithEndpoint(ep.host)}
		if !ep.tls {
			opts = append(opts, otlploggrpc.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlploggrpc.WithHeaders(headers))
		}
		return otlploggrpc.New(context.Background(), opts...)
	case "http/protobuf":
		opts := []otlploghttp.Option{otlploghttp.WithEndpoint(ep.host)}
		if !ep.tls {
			opts = append(opts, otlploghttp.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlploghttp.WithHeaders(headers))
		}
		return otlploghttp.New(context.Background(), opts...)
	default:
		return nil, fmt.Errorf("unsupported protocol %q", protocol)
	}
}

func mergeHeaders(base map[string]string, authHeader string) map[string]string {
	if authHeader == "" && len(base) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+1)
	for k, v := range base {
		if strings.EqualFold(k, "Authorization") {
			continue
		}
		out[k] = v
	}
	if authHeader != "" {
		out["Authorization"] = authHeader
	}
	return out
}

func metricExportIntervalDisplay(d time.Duration) string {
	if d <= 0 {
		return "60s (SDK default)"
	}
	return d.String()
}
