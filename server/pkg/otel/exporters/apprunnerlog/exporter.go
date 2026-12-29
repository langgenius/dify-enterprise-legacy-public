package apprunnerlog

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/apis/common"
	"github.com/langgenius/dify-enterprise/pkg/data"
	enterprise_ent "github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent"
	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

// The producer's attribute keys, restated here rather than imported: this
// exporter is linked into the collector binary, whose pdata stack must not drag
// in the app-runner's otel/log SDK. The producer-record round-trip test is what
// keeps the two spellings honest.
const (
	eventNameWorkflowRun = "dify.workflow.run"

	attrDifyRunner = "dify.runner"

	attrWorkflowRunID       = "dify.workflow.run_id"
	attrWorkflowStatus      = "dify.workflow.status"
	attrWorkflowElapsedTime = "dify.workflow.elapsed_time"
	attrGenAITotalTokens    = "gen_ai.usage.total_tokens"
	attrAppID               = "dify.app_id"
	attrTenantID            = "dify.tenant_id"
	attrRevisionID          = "apprunner.revision_id"
	attrEnvironmentID       = "apprunner.environment_id"
	attrDeploymentID        = "apprunner.deployment_id"
	attrGenAIUserID         = "gen_ai.user.id"
	attrCreatedByRole       = "dify.workflow.created_by_role"
	attrInvokeFrom          = "dify.invoke_from"
	attrWorkflowError       = "dify.workflow.error"
)

const runnerAppRunner = "apprunner"

type workflowRunEvent struct {
	Status          string
	DurationSeconds float64
	TotalTokens     int
	AppID           uuid.UUID
	TenantID        string
	RevisionID      string
	EnvironmentID   string
	DeploymentID    string
	CreatedBy       string
	CreatedByRole   string
	InvokeFrom      string
	WorkflowError   string
}

type appRunnerLogExporter struct {
	cfg    *Config
	logger *slog.Logger

	entClient *enterprise_ent.Client
}

func newAppRunnerLogExporter(cfg *Config, logger *slog.Logger) *appRunnerLogExporter {
	return &appRunnerLogExporter{
		cfg:    cfg,
		logger: logger,
	}
}

func (e *appRunnerLogExporter) start(_ context.Context, _ component.Host) error {
	if !e.cfg.Enabled {
		e.logger.Warn("app runner log exporter disabled")
		return nil
	}

	ds, err := common.DataSourceFromEnv()
	if err != nil {
		return fmt.Errorf("app runner log exporter: load DB config from env: %w", err)
	}
	client, err := data.NewEnterpriseClient(ds)
	if err != nil {
		return fmt.Errorf("app runner log exporter: create enterprise client: %w", err)
	}
	e.entClient = (*enterprise_ent.Client)(client)
	e.logger.Info("app runner log exporter started")
	return nil
}

func (e *appRunnerLogExporter) shutdown(context.Context) error {
	if e.entClient != nil {
		e.entClient.Close()
	}
	e.logger.Info("app runner log exporter shut down")
	return nil
}

func (e *appRunnerLogExporter) pushLogs(ctx context.Context, ld plog.Logs) error {
	if e.entClient == nil {
		return nil
	}

	now := time.Now().UTC()
	creates := make([]*enterprise_ent.AppRunnerLogCreate, 0, ld.LogRecordCount())

	resourceLogs := ld.ResourceLogs()
	for i := 0; i < resourceLogs.Len(); i++ {
		rl := resourceLogs.At(i)
		scopeLogs := rl.ScopeLogs()
		for j := 0; j < scopeLogs.Len(); j++ {
			sl := scopeLogs.At(j)
			records := sl.LogRecords()
			for k := 0; k < records.Len(); k++ {
				rec := records.At(k)
				if rec.EventName() != eventNameWorkflowRun {
					continue
				}
				if !isAppRunnerRecord(rec) {
					continue
				}
				timestamp := now
				if rec.Timestamp() != 0 {
					timestamp = rec.Timestamp().AsTime()
				}
				create, err := e.createLogRow(timestamp, rec)
				if err != nil {
					e.logger.ErrorContext(ctx, "app runner log exporter dropped invalid workflow run record",
						"trace_id", rec.TraceID().String(),
						"span_id", rec.SpanID().String(),
						"error", err,
					)
					continue
				}
				creates = append(creates, create)
			}
		}
	}

	if len(creates) == 0 {
		return nil
	}
	if err := e.entClient.AppRunnerLog.CreateBulk(creates...).Exec(ctx); err != nil {
		return fmt.Errorf("app runner log exporter: insert log rows: %w", err)
	}
	return nil
}

func (e *appRunnerLogExporter) createLogRow(
	timestamp time.Time,
	rec plog.LogRecord,
) (*enterprise_ent.AppRunnerLogCreate, error) {
	attrs := rec.Attributes()
	ev, err := parseWorkflowRunEvent(attrs)
	if err != nil {
		return nil, err
	}

	create := e.entClient.AppRunnerLog.Create().
		SetTimestamp(timestamp).
		SetTraceID(rec.TraceID().String()).
		SetWorkflowStatus(ev.Status).
		SetWorkflowDurationSeconds(ev.DurationSeconds).
		SetWorkflowTotalTokens(int64(ev.TotalTokens)).
		SetAppID(ev.AppID).
		SetTenantID(ev.TenantID).
		SetEnvironmentID(ev.EnvironmentID).
		SetDeploymentID(ev.DeploymentID).
		SetRevisionID(ev.RevisionID).
		SetCreatedBy(ev.CreatedBy).
		SetCreatedByRole(ev.CreatedByRole).
		SetInvokeFrom(ev.InvokeFrom).
		SetWorkflowError(ev.WorkflowError)
	return create, nil
}

func parseWorkflowRunEvent(attrs pcommon.Map) (workflowRunEvent, error) {
	if stringAttr(attrs, attrWorkflowRunID) == "" {
		return workflowRunEvent{}, fmt.Errorf("app runner log exporter: workflow run id is required")
	}
	appID, err := uuid.Parse(stringAttr(attrs, attrAppID))
	if err != nil {
		return workflowRunEvent{}, fmt.Errorf("app runner log exporter: invalid app id: %w", err)
	}
	ev := workflowRunEvent{
		Status:          stringAttr(attrs, attrWorkflowStatus),
		DurationSeconds: floatAttr(attrs, attrWorkflowElapsedTime),
		TotalTokens:     int(intAttr(attrs, attrGenAITotalTokens)),
		AppID:           appID,
		TenantID:        stringAttr(attrs, attrTenantID),
		RevisionID:      stringAttr(attrs, attrRevisionID),
		EnvironmentID:   stringAttr(attrs, attrEnvironmentID),
		DeploymentID:    stringAttr(attrs, attrDeploymentID),
		CreatedBy:       stringAttr(attrs, attrGenAIUserID),
		CreatedByRole:   stringAttr(attrs, attrCreatedByRole),
		InvokeFrom:      stringAttr(attrs, attrInvokeFrom),
		WorkflowError:   stringAttr(attrs, attrWorkflowError),
	}
	if ev.CreatedBy == "" {
		return workflowRunEvent{}, fmt.Errorf("app runner log exporter: workflow run created_by is required")
	}
	if ev.CreatedByRole != "account" && ev.CreatedByRole != "end_user" {
		return workflowRunEvent{}, fmt.Errorf("app runner log exporter: invalid workflow run created_by_role %q", ev.CreatedByRole)
	}
	if ev.InvokeFrom != "service-api" && ev.InvokeFrom != "web-app" {
		return workflowRunEvent{}, fmt.Errorf("app runner log exporter: invalid workflow run invoke_from %q", ev.InvokeFrom)
	}
	return ev, nil
}

// isAppRunnerRecord keeps dify's own workflow-run records out of the table:
// both producers emit the same event name, and only app-runner stamps the
// runner marker.
func isAppRunnerRecord(rec plog.LogRecord) bool {
	v, ok := rec.Attributes().Get(attrDifyRunner)
	return ok && v.AsString() == runnerAppRunner
}

func stringAttr(attrs pcommon.Map, key string) string {
	value, ok := attrs.Get(key)
	if !ok {
		return ""
	}
	return value.AsString()
}

func intAttr(attrs pcommon.Map, key string) int64 {
	value, ok := attrs.Get(key)
	if !ok {
		return 0
	}
	switch value.Type() {
	case pcommon.ValueTypeInt:
		return value.Int()
	case pcommon.ValueTypeDouble:
		return int64(value.Double())
	default:
		return 0
	}
}

func floatAttr(attrs pcommon.Map, key string) float64 {
	value, ok := attrs.Get(key)
	if !ok {
		return 0
	}
	switch value.Type() {
	case pcommon.ValueTypeDouble:
		return value.Double()
	case pcommon.ValueTypeInt:
		return float64(value.Int())
	default:
		return 0
	}
}
