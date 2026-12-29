package data

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"google.golang.org/grpc/credentials"
)

const (
	auditOtelServiceName = "dify-enterprise-audit"
	auditOtelLoggerScope = "github.com/langgenius/dify-enterprise/pkg/audit"
	auditOtelEventName   = "dify.audit.log"

	auditOtelQueueSize       = 4096
	auditOtelShutdownTimeout = 5 * time.Second
)

const (
	attrEventName               = "dify.event.name"
	attrAuditID                 = "dify.audit.id"
	attrAuditOperatorID         = "dify.audit.operator.id"
	attrAuditOperatorType       = "dify.audit.operator.type"
	attrAuditOperatorName       = "dify.audit.operator.name"
	attrAuditWorkspaceID        = "dify.audit.workspace.id"
	attrAuditWorkspaceName      = "dify.audit.workspace.name"
	attrAuditResourceType       = "dify.audit.resource.type"
	attrAuditResourceID         = "dify.audit.resource.id"
	attrAuditResourceName       = "dify.audit.resource.name"
	attrAuditParentResourceID   = "dify.audit.parent_resource.id"
	attrAuditParentResourceName = "dify.audit.parent_resource.name"
	attrAuditOperationType      = "dify.audit.operation.type"
	attrClientAddress           = "client.address"
)

// AuditOtelEmitter asynchronously emits persisted audit logs as OpenTelemetry log records.
type AuditOtelEmitter interface {
	Emit(ctx context.Context, entry *biz.AuditLog)
}

type auditOtelEmitter struct {
	otelLogger otellog.Logger
	sysLogger  *slog.Logger
}

type noopAuditOtelEmitter struct{}

func (noopAuditOtelEmitter) Emit(context.Context, *biz.AuditLog) {}

type auditOtelPayload struct {
	ID                 string         `json:"id"`
	OperatorID         string         `json:"operator_id,omitempty"`
	OperatorType       string         `json:"operator_type"`
	OperatorName       string         `json:"operator_name,omitempty"`
	WorkspaceID        string         `json:"workspace_id,omitempty"`
	WorkspaceName      string         `json:"workspace_name,omitempty"`
	ResourceType       string         `json:"resource_type"`
	ResourceID         string         `json:"resource_id,omitempty"`
	ResourceName       string         `json:"resource_name,omitempty"`
	ParentResourceID   string         `json:"parent_resource_id,omitempty"`
	ParentResourceName string         `json:"parent_resource_name,omitempty"`
	OperationType      string         `json:"operation_type"`
	IPAddress          string         `json:"ip_address,omitempty"`
	Extras             map[string]any `json:"extras,omitempty"`
	OperatedAt         time.Time      `json:"operated_at"`
	CreatedAt          time.Time      `json:"created_at"`
}

// NewAuditOtelEmitter constructs an OTLP log emitter targeting the enterprise collector.
// When serverConf.Audit.OtelEndpoint is empty, it returns a no-op emitter.
func NewAuditOtelEmitter(info bootstrap.ServiceInfo, serverConf *conf.Server, logger *slog.Logger) (AuditOtelEmitter, func(), error) {
	var rawEndpoint, rawProtocol, rawAPIKey string
	if serverConf != nil && serverConf.Audit != nil {
		rawEndpoint = strings.TrimSpace(serverConf.Audit.OtelEndpoint)
		rawProtocol = strings.TrimSpace(serverConf.Audit.OtelProtocol)
		rawAPIKey = strings.TrimSpace(serverConf.Audit.OtelApiKey)
	}
	if rawEndpoint == "" {
		logger.Info("audit otel log emitter disabled (otel_endpoint is empty)")
		return noopAuditOtelEmitter{}, func() {}, nil
	}

	exp, err := newAuditOtlpLogExporter(rawProtocol, rawEndpoint, buildAuditOtelHeaders(rawAPIKey))
	if err != nil {
		return nil, nil, fmt.Errorf("init audit otel log exporter: %w", err)
	}

	version := info.Version
	if version == "" {
		version = "dev"
	}
	deployEnv := strings.TrimSpace(os.Getenv("DEPLOY_ENV"))
	if deployEnv == "" {
		deployEnv = "production"
	}

	res, err := resource.New(context.Background(),
		resource.WithFromEnv(),
		resource.WithHost(),
		resource.WithAttributes(
			semconv.ServiceName(auditOtelServiceName),
			semconv.ServiceVersion(version),
			semconv.DeploymentEnvironment(deployEnv),
		),
	)
	if err != nil {
		_ = exp.Shutdown(context.Background())
		return nil, nil, fmt.Errorf("create audit otel resource: %w", err)
	}

	lp := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(
			exp,
			sdklog.WithMaxQueueSize(auditOtelQueueSize),
		)),
	)

	cleanup := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), auditOtelShutdownTimeout)
		defer cancel()
		if err := lp.Shutdown(shutdownCtx); err != nil {
			logger.Error("failed to shut down audit otel log provider", "error", err)
		}
	}

	logger.Info("audit otel log emitter initialized",
		"endpoint", rawEndpoint,
		"protocol", normalizeAuditOtelProtocol(rawProtocol),
		"auth_configured", rawAPIKey != "",
	)

	return newAuditOtelEmitterFromProvider(lp, logger), cleanup, nil
}

func newAuditOtelEmitterFromProvider(lp otellog.LoggerProvider, logger *slog.Logger) AuditOtelEmitter {
	return &auditOtelEmitter{
		otelLogger: lp.Logger(auditOtelLoggerScope),
		sysLogger:  logger,
	}
}

func (e *auditOtelEmitter) Emit(ctx context.Context, entry *biz.AuditLog) {
	if entry == nil || e.otelLogger == nil {
		return
	}
	rec := buildAuditOtelRecord(entry)
	e.otelLogger.Emit(context.WithoutCancel(ctx), rec)
}

func buildAuditOtelRecord(entry *biz.AuditLog) otellog.Record {
	operatedAt := entry.OperatedAt.UTC()
	if operatedAt.IsZero() {
		operatedAt = time.Now().UTC()
	}
	observedAt := entry.CreatedAt.UTC()
	if observedAt.IsZero() {
		observedAt = operatedAt
	}

	payload := auditOtelPayload{
		ID:                 uuidOrEmpty(entry.ID),
		OperatorID:         uuidOrEmpty(entry.OperatorID),
		OperatorType:       entry.OperatorType.String(),
		OperatorName:       entry.OperatorName,
		WorkspaceID:        uuidOrEmpty(entry.WorkspaceID),
		WorkspaceName:      entry.WorkspaceName,
		ResourceType:       entry.ResourceType.String(),
		ResourceID:         uuidOrEmpty(entry.ResourceID),
		ResourceName:       entry.ResourceName,
		ParentResourceID:   uuidOrEmpty(entry.ParentResourceID),
		ParentResourceName: entry.ParentResourceName,
		OperationType:      entry.OperationType.String(),
		IPAddress:          entry.IPAddress,
		Extras:             entry.Extras,
		OperatedAt:         operatedAt,
		CreatedAt:          observedAt,
	}

	var rec otellog.Record
	rec.SetTimestamp(operatedAt)
	rec.SetObservedTimestamp(observedAt)
	rec.SetEventName(auditOtelEventName)
	rec.SetSeverity(otellog.SeverityInfo)
	rec.SetSeverityText("INFO")

	if bodyBytes, err := json.Marshal(payload); err == nil {
		rec.SetBody(attribute.StringValue(string(bodyBytes)))
	}

	attrs := []attribute.KeyValue{
		attribute.String(attrEventName, auditOtelEventName),
		attribute.String(attrAuditID, payload.ID),
		attribute.String(attrAuditOperatorID, payload.OperatorID),
		attribute.String(attrAuditOperatorType, payload.OperatorType),
		attribute.String(attrAuditOperatorName, payload.OperatorName),
		attribute.String(attrAuditWorkspaceID, payload.WorkspaceID),
		attribute.String(attrAuditWorkspaceName, payload.WorkspaceName),
		attribute.String(attrAuditResourceType, payload.ResourceType),
		attribute.String(attrAuditResourceID, payload.ResourceID),
		attribute.String(attrAuditResourceName, payload.ResourceName),
		attribute.String(attrAuditOperationType, payload.OperationType),
		attribute.String(attrClientAddress, payload.IPAddress),
	}
	if payload.ParentResourceID != "" {
		attrs = append(attrs, attribute.String(attrAuditParentResourceID, payload.ParentResourceID))
	}
	if payload.ParentResourceName != "" {
		attrs = append(attrs, attribute.String(attrAuditParentResourceName, payload.ParentResourceName))
	}

	rec.AddAttributes(attrs...)
	return rec
}

func uuidOrEmpty(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func buildAuditOtelHeaders(rawAPIKey string) map[string]string {
	key := strings.TrimSpace(rawAPIKey)
	if key == "" {
		return nil
	}
	if !strings.HasPrefix(strings.ToLower(key), "bearer ") {
		key = "Bearer " + key
	}
	return map[string]string{
		"Authorization": key,
	}
}

func normalizeAuditOtelProtocol(protocol string) string {
	p := strings.ToLower(strings.TrimSpace(protocol))
	switch p {
	case "", "grpc":
		return "grpc"
	case "http", "http/protobuf", "http/proto":
		return "http/protobuf"
	default:
		return p
	}
}

type auditOtelEndpoint struct {
	host    string
	httpURL string
	tls     bool
}

func buildAuditHTTPEndpointURL(u *url.URL, scheme string) string {
	cloned := *u
	cloned.Scheme = scheme
	if cloned.Path == "" || cloned.Path == "/" {
		cloned.Path = "/v1/logs"
	}
	return cloned.String()
}

func parseAuditOtelEndpoint(raw string) (auditOtelEndpoint, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return auditOtelEndpoint{}, fmt.Errorf("empty endpoint")
	}
	if !strings.Contains(trimmed, "://") {
		u, err := url.Parse("http://" + trimmed)
		if err != nil || u.Host == "" {
			return auditOtelEndpoint{}, fmt.Errorf("invalid endpoint %q", raw)
		}
		return auditOtelEndpoint{
			host:    u.Host,
			httpURL: buildAuditHTTPEndpointURL(u, "http"),
			tls:     false,
		}, nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return auditOtelEndpoint{}, fmt.Errorf("invalid endpoint URL %q: %w", raw, err)
	}
	if u.Host == "" {
		return auditOtelEndpoint{}, fmt.Errorf("endpoint URL %q missing host", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "grpc":
		return auditOtelEndpoint{
			host:    u.Host,
			httpURL: buildAuditHTTPEndpointURL(u, "http"),
			tls:     false,
		}, nil
	case "https", "grpcs":
		return auditOtelEndpoint{
			host:    u.Host,
			httpURL: buildAuditHTTPEndpointURL(u, "https"),
			tls:     true,
		}, nil
	default:
		return auditOtelEndpoint{}, fmt.Errorf("unsupported endpoint scheme %q", u.Scheme)
	}
}

func newAuditOtlpLogExporter(protocol, rawEndpoint string, headers map[string]string) (sdklog.Exporter, error) {
	ep, err := parseAuditOtelEndpoint(rawEndpoint)
	if err != nil {
		return nil, err
	}
	switch normalizeAuditOtelProtocol(protocol) {
	case "grpc":
		opts := []otlploggrpc.Option{otlploggrpc.WithEndpoint(ep.host)}
		if ep.tls {
			opts = append(opts, otlploggrpc.WithTLSCredentials(credentials.NewTLS(&tls.Config{})))
		} else {
			opts = append(opts, otlploggrpc.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlploggrpc.WithHeaders(headers))
		}
		return otlploggrpc.New(context.Background(), opts...)
	case "http/protobuf":
		opts := []otlploghttp.Option{otlploghttp.WithEndpointURL(ep.httpURL)}
		if ep.tls {
			opts = append(opts, otlploghttp.WithTLSClientConfig(&tls.Config{}))
		} else {
			opts = append(opts, otlploghttp.WithInsecure())
		}
		if len(headers) > 0 {
			opts = append(opts, otlploghttp.WithHeaders(headers))
		}
		return otlploghttp.New(context.Background(), opts...)
	default:
		return nil, fmt.Errorf("unsupported audit otel protocol %q", protocol)
	}
}
