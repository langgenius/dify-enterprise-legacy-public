package data

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	conf "github.com/langgenius/dify-enterprise/pkg/apis/audit-conf/v1"
	auditv1 "github.com/langgenius/dify-enterprise/pkg/apis/audit/v1"
	"github.com/langgenius/dify-enterprise/pkg/audit/biz"
	"github.com/langgenius/dify-enterprise/pkg/util/bootstrap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

type recordingLogProcessor struct {
	mu      sync.Mutex
	records []sdklog.Record
}

func (p *recordingLogProcessor) OnEmit(_ context.Context, record *sdklog.Record) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.records = append(p.records, record.Clone())
	return nil
}

func (p *recordingLogProcessor) Enabled(context.Context, sdklog.EnabledParameters) bool {
	return true
}

func (p *recordingLogProcessor) Shutdown(context.Context) error   { return nil }
func (p *recordingLogProcessor) ForceFlush(context.Context) error { return nil }

func TestNewAuditOtelEmitter_DisabledWhenEmpty(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	emitter, cleanup, err := NewAuditOtelEmitter(
		bootstrap.ServiceInfo{Name: "audit", Version: "1.0.0"},
		&conf.Server{Audit: &conf.Server_Audit{}},
		logger,
	)
	require.NoError(t, err)
	defer cleanup()

	// Should safely no-op without panicking
	emitter.Emit(context.Background(), &biz.AuditLog{ID: uuid.New()})
}

func TestAuditOtelEmitter_EmitsStructuredRecord(t *testing.T) {
	proc := &recordingLogProcessor{}
	lp := sdklog.NewLoggerProvider(sdklog.WithProcessor(proc))
	defer func() { _ = lp.Shutdown(context.Background()) }()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	emitter := newAuditOtelEmitterFromProvider(lp, logger)

	auditID := uuid.New()
	operatorID := uuid.New()
	workspaceID := uuid.New()
	resourceID := uuid.New()
	parentID := uuid.New()
	operatedAt := time.Date(2026, 12, 17, 7, 30, 0, 0, time.UTC)
	createdAt := operatedAt.Add(2 * time.Second)

	entry := &biz.AuditLog{
		ID:                 auditID,
		OperatorID:         operatorID,
		OperatorType:       auditv1.AuditLogOperatorType_OPERATOR_TYPE_MEMBER,
		OperatorName:       "Alice",
		WorkspaceID:        workspaceID,
		WorkspaceName:      "Example Workspace",
		ResourceType:       auditv1.AuditResourceType_RESOURCE_TYPE_KNOWLEDGE_BASE_DOC,
		ResourceID:         resourceID,
		ResourceName:       "policy.pdf",
		ParentResourceID:   parentID,
		ParentResourceName: "Campus KB",
		OperationType:      auditv1.AuditOperationType_OPERATION_TYPE_UPLOAD,
		IPAddress:          "10.0.1.23",
		Extras:             map[string]any{"size_bytes": 1024},
		OperatedAt:         operatedAt,
		CreatedAt:          createdAt,
	}

	emitter.Emit(context.Background(), entry)

	require.Len(t, proc.records, 1)
	rec := proc.records[0]
	assert.Equal(t, auditOtelEventName, rec.EventName())
	assert.Equal(t, otellog.SeverityInfo, rec.Severity())
	assert.Equal(t, operatedAt, rec.Timestamp())
	assert.Equal(t, createdAt, rec.ObservedTimestamp())

	attrs := make(map[string]string)
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		attrs[string(kv.Key)] = kv.Value.AsString()
		return true
	})

	assert.Equal(t, auditOtelEventName, attrs[attrEventName])
	assert.Equal(t, auditID.String(), attrs[attrAuditID])
	assert.Equal(t, operatorID.String(), attrs[attrAuditOperatorID])
	assert.Equal(t, "OPERATOR_TYPE_MEMBER", attrs[attrAuditOperatorType])
	assert.Equal(t, "Alice", attrs[attrAuditOperatorName])
	assert.Equal(t, workspaceID.String(), attrs[attrAuditWorkspaceID])
	assert.Equal(t, "Example Workspace", attrs[attrAuditWorkspaceName])
	assert.Equal(t, "RESOURCE_TYPE_KNOWLEDGE_BASE_DOC", attrs[attrAuditResourceType])
	assert.Equal(t, resourceID.String(), attrs[attrAuditResourceID])
	assert.Equal(t, "policy.pdf", attrs[attrAuditResourceName])
	assert.Equal(t, parentID.String(), attrs[attrAuditParentResourceID])
	assert.Equal(t, "Campus KB", attrs[attrAuditParentResourceName])
	assert.Equal(t, "OPERATION_TYPE_UPLOAD", attrs[attrAuditOperationType])
	assert.Equal(t, "10.0.1.23", attrs[attrClientAddress])
	assert.NotContains(t, attrs, "dify.audit.extras")

	var payload auditOtelPayload
	require.NoError(t, json.Unmarshal([]byte(rec.Body().AsString()), &payload))
	assert.Equal(t, auditID.String(), payload.ID)
	assert.Equal(t, float64(1024), payload.Extras["size_bytes"])
	assert.Equal(t, "OPERATOR_TYPE_MEMBER", payload.OperatorType)
	assert.Equal(t, "OPERATION_TYPE_UPLOAD", payload.OperationType)
	assert.Equal(t, "RESOURCE_TYPE_KNOWLEDGE_BASE_DOC", payload.ResourceType)
}

func TestParseAuditOtelEndpointAndHeaders(t *testing.T) {
	ep, err := parseAuditOtelEndpoint("http://dify-enterprise-collector:4317")
	require.NoError(t, err)
	assert.Equal(t, "dify-enterprise-collector:4317", ep.host)
	assert.Equal(t, "http://dify-enterprise-collector:4317/v1/logs", ep.httpURL)
	assert.False(t, ep.tls)

	epTLS, err := parseAuditOtelEndpoint("grpcs://collector.internal:4317")
	require.NoError(t, err)
	assert.Equal(t, "collector.internal:4317", epTLS.host)
	assert.Equal(t, "https://collector.internal:4317/v1/logs", epTLS.httpURL)
	assert.True(t, epTLS.tls)

	epCustomPath, err := parseAuditOtelEndpoint("https://collector.internal:4318/tenant/v1/logs")
	require.NoError(t, err)
	assert.Equal(t, "https://collector.internal:4318/tenant/v1/logs", epCustomPath.httpURL)
	assert.True(t, epCustomPath.tls)

	epBare, err := parseAuditOtelEndpoint("localhost:4317")
	require.NoError(t, err)
	assert.Equal(t, "localhost:4317", epBare.host)
	assert.Equal(t, "http://localhost:4317/v1/logs", epBare.httpURL)
	assert.False(t, epBare.tls)

	assert.Nil(t, buildAuditOtelHeaders(""))
	assert.Equal(t, map[string]string{"Authorization": "Bearer secret-key"}, buildAuditOtelHeaders("secret-key"))
	assert.Equal(t, map[string]string{"Authorization": "Bearer secret-key"}, buildAuditOtelHeaders("Bearer secret-key"))
}
