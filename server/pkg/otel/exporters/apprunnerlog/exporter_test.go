package apprunnerlog

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/langgenius/dify-enterprise/pkg/data/enterprise/ent/enttest"
	"github.com/langgenius/dify-enterprise/test/testdb"
	_ "github.com/mattn/go-sqlite3"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
)

var workflowRunAppID = uuid.MustParse("11111111-1111-4111-8111-111111111111")

func TestAppRunnerLogExporterWritesCollectorLogsToDatabase(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	if err != nil {
		t.Fatalf("get test db source: %v", err)
	}
	client := enttest.Open(t, string(ds.GetDriver()), source)
	t.Cleanup(func() { client.Close() })

	exporter := newAppRunnerLogExporter(&Config{Enabled: true}, slog.Default())
	exporter.entClient = client

	if err := exporter.pushLogs(ctx, workflowRunLogs()); err != nil {
		t.Fatalf("push logs: %v", err)
	}

	row, err := client.AppRunnerLog.Query().Only(ctx)
	if err != nil {
		t.Fatalf("query app runner log: %v", err)
	}

	if row.WorkflowStatus != "succeeded" {
		t.Fatalf("workflow_status = %q, want succeeded", row.WorkflowStatus)
	}
	if row.WorkflowDurationSeconds != 1.25 {
		t.Fatalf("workflow_duration_seconds = %v, want 1.25", row.WorkflowDurationSeconds)
	}
	if row.WorkflowTotalTokens != 321 {
		t.Fatalf("workflow_total_tokens = %d, want 321", row.WorkflowTotalTokens)
	}
	if row.AppID != workflowRunAppID || row.TenantID != "tenant-1" {
		t.Fatalf("app/tenant = %q/%q, want %s/tenant-1", row.AppID, row.TenantID, workflowRunAppID)
	}
	if row.DeploymentID != "deployment-1" {
		t.Fatalf("deployment_id = %q, want deployment-1", row.DeploymentID)
	}
	if row.RevisionID != "revision-1" {
		t.Fatalf("revision_id = %q, want revision-1", row.RevisionID)
	}
	if row.CreatedBy != "end-user-1" || row.CreatedByRole != "end_user" {
		t.Fatalf("created_by/role = %q/%q, want end-user-1/end_user", row.CreatedBy, row.CreatedByRole)
	}
	if row.TraceID != "0102030405060708090a0b0c0d0e0f10" {
		t.Fatalf("trace_id = %q, want collector trace id", row.TraceID)
	}
	if row.WorkflowError != "node llm failed: rate limited" {
		t.Fatalf("workflow_error = %q, want node llm failed: rate limited", row.WorkflowError)
	}
}

func TestExporter_DropsInvalidRecordWithoutPoisoningBatch(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	if err != nil {
		t.Fatalf("get test db source: %v", err)
	}
	client := enttest.Open(t, string(ds.GetDriver()), source)
	t.Cleanup(func() { client.Close() })

	exporter := newAppRunnerLogExporter(&Config{Enabled: true}, slog.Default())
	exporter.entClient = client
	logs := workflowRunLogs()
	records := logs.ResourceLogs().At(0).ScopeLogs().At(0).LogRecords()
	invalid := records.AppendEmpty()
	records.At(0).CopyTo(invalid)
	invalid.Attributes().PutStr(attrWorkflowRunID, "invalid-run")
	invalid.Attributes().Remove(attrCreatedByRole)

	if err := exporter.pushLogs(ctx, logs); err != nil {
		t.Fatalf("push logs: %v", err)
	}
	rows, err := client.AppRunnerLog.Query().All(ctx)
	if err != nil {
		t.Fatalf("query app runner logs: %v", err)
	}
	if len(rows) != 1 || rows[0].TraceID != "0102030405060708090a0b0c0d0e0f10" {
		t.Fatalf("persisted rows = %+v, want only the valid record", rows)
	}
}

func TestParseWorkflowRunEventRejectsInvalidAppID(t *testing.T) {
	tests := map[string]func(pcommon.Map){
		"missing": func(attrs pcommon.Map) { attrs.Remove(attrAppID) },
		"malformed": func(attrs pcommon.Map) {
			attrs.PutStr(attrAppID, "not-a-uuid")
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			attrs := workflowRunLogs().ResourceLogs().At(0).ScopeLogs().At(0).LogRecords().At(0).Attributes()
			mutate(attrs)

			_, err := parseWorkflowRunEvent(attrs)

			if err == nil {
				t.Fatal("parse workflow run event succeeded, want invalid app id error")
			}
		})
	}
}

func workflowRunLogs() plog.Logs {
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	sl := rl.ScopeLogs().AppendEmpty()

	rec := sl.LogRecords().AppendEmpty()
	rec.SetTimestamp(pcommon.NewTimestampFromTime(time.Date(2026, 5, 25, 8, 0, 0, 0, time.UTC)))
	rec.SetObservedTimestamp(pcommon.NewTimestampFromTime(time.Date(2026, 5, 25, 8, 0, 1, 0, time.UTC)))
	rec.SetEventName(eventNameWorkflowRun)
	rec.SetTraceID(pcommon.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})
	rec.SetSpanID(pcommon.SpanID{1, 2, 3, 4, 5, 6, 7, 8})

	// Literal dify-aligned keys app-runner emits, written independently of this
	// exporter's read-side constants — this pins that the exporter reads the
	// SAME keys app-runner writes, and that a span_detail record carrying
	// dify.runner=apprunner is still persisted (not excluded as dify-worker content).
	// (Sibling fixtures difyContentLog/workflowRunLogAt keep the attr* constants:
	// they exercise routing/late-guard, not key parity, so this literal pin isn't needed there.)
	attrs := rec.Attributes()
	attrs.PutStr("dify.runner", "apprunner")
	attrs.PutStr("dify.event.signal", "span_detail")
	attrs.PutStr("dify.workflow.id", "workflow-1")
	attrs.PutStr("dify.workflow.run_id", "run-1")
	attrs.PutStr("dify.workflow.status", "succeeded")
	attrs.PutDouble("dify.workflow.elapsed_time", 1.25)
	attrs.PutInt("dify.workflow.total_steps", 3)
	attrs.PutInt("gen_ai.usage.total_tokens", 321)
	attrs.PutStr("dify.app_id", workflowRunAppID.String())
	attrs.PutStr("dify.tenant_id", "tenant-1")
	attrs.PutStr("apprunner.revision_id", "revision-1")
	attrs.PutStr("apprunner.environment_id", "env-1")
	attrs.PutStr("apprunner.deployment_id", "deployment-1")
	attrs.PutStr("dify.response_mode", "streaming")
	attrs.PutStr("gen_ai.user.id", "end-user-1")
	attrs.PutStr("dify.workflow.created_by_role", "end_user")
	attrs.PutStr("dify.invoke_from", "web-app")
	attrs.PutStr("dify.trace_id", "dify-trace-1")
	attrs.PutStr("dify.workflow.error", "node llm failed: rate limited")
	attrs.PutStr("dify.query", "sensitive input")
	return ld
}

func difyContentLog(runID, signal string) plog.Logs {
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "dify-worker")
	sl := rl.ScopeLogs().AppendEmpty()
	sl.Scope().SetName("dify.enterprise.telemetry")

	rec := sl.LogRecords().AppendEmpty()
	rec.SetTimestamp(pcommon.NewTimestampFromTime(time.Date(2026, 5, 25, 8, 0, 0, 0, time.UTC)))
	rec.SetEventName(eventNameWorkflowRun)
	rec.Attributes().PutStr("dify.event.signal", signal)
	rec.Attributes().PutStr(attrWorkflowRunID, runID)
	return ld
}

func TestExporter_ExcludesRecordsWithoutTheAppRunnerMarker(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	if err != nil {
		t.Fatalf("get test db source: %v", err)
	}
	client := enttest.Open(t, string(ds.GetDriver()), source)
	t.Cleanup(func() { client.Close() })

	exporter := newAppRunnerLogExporter(&Config{Enabled: true}, slog.Default())
	exporter.entClient = client

	if err := exporter.pushLogs(ctx, difyContentLog("dify-run", "span_detail")); err != nil {
		t.Fatalf("push dify content logs: %v", err)
	}
	difyCount, err := client.AppRunnerLog.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count dify rows: %v", err)
	}
	if difyCount != 0 {
		t.Fatalf("dify content row count = %d, want 0", difyCount)
	}

	if err := exporter.pushLogs(ctx, workflowRunLogAt(time.Now().UTC(), "apprunner-run")); err != nil {
		t.Fatalf("push app runner logs: %v", err)
	}

	appCount, err := client.AppRunnerLog.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count app runner rows: %v", err)
	}
	if appCount != 1 {
		t.Fatalf("app runner row count = %d, want 1", appCount)
	}

	if err := exporter.pushLogs(ctx, difyContentLog("dify-metric", "metric_only")); err != nil {
		t.Fatalf("push dify metric logs: %v", err)
	}
	metricCount, err := client.AppRunnerLog.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count dify metric rows: %v", err)
	}
	if metricCount != 1 {
		t.Fatalf("row count after dify metric_only = %d, want 1", metricCount)
	}
}

func workflowRunLogAt(ts time.Time, runID string) plog.Logs {
	ld := plog.NewLogs()
	rl := ld.ResourceLogs().AppendEmpty()
	rl.Resource().Attributes().PutStr("service.name", "app-runner")
	sl := rl.ScopeLogs().AppendEmpty()
	sl.Scope().SetName("github.com/langgenius/dify-enterprise/pkg/app-runner")

	rec := sl.LogRecords().AppendEmpty()
	rec.SetTimestamp(pcommon.NewTimestampFromTime(ts))
	rec.SetObservedTimestamp(pcommon.NewTimestampFromTime(ts))
	rec.SetEventName(eventNameWorkflowRun)
	rec.Attributes().PutStr(attrDifyRunner, runnerAppRunner)
	rec.Attributes().PutStr(attrWorkflowRunID, runID)
	rec.Attributes().PutStr(attrAppID, workflowRunAppID.String())
	rec.Attributes().PutStr(attrGenAIUserID, "user-1")
	rec.Attributes().PutStr(attrCreatedByRole, "end_user")
	rec.Attributes().PutStr(attrInvokeFrom, "service-api")
	return ld
}

func TestExporter_AcceptsLateWrites(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	if err != nil {
		t.Fatalf("get test db source: %v", err)
	}
	client := enttest.Open(t, string(ds.GetDriver()), source)
	t.Cleanup(func() { client.Close() })

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	exporter := newAppRunnerLogExporter(&Config{Enabled: true}, slog.Default())
	exporter.entClient = client

	lateTs := now.AddDate(0, 0, -31)
	if err := exporter.pushLogs(ctx, workflowRunLogAt(lateTs, "late-run")); err != nil {
		t.Fatalf("push logs: %v", err)
	}

	count, err := client.AppRunnerLog.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("late row count = %d, want 1", count)
	}
}

func TestExporter_AcceptsRecentWrites(t *testing.T) {
	ctx := context.Background()
	ds := testdb.NewUniqueTestDataSource()
	source, err := ds.GetSource()
	if err != nil {
		t.Fatalf("get test db source: %v", err)
	}
	client := enttest.Open(t, string(ds.GetDriver()), source)
	t.Cleanup(func() { client.Close() })

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	exporter := newAppRunnerLogExporter(&Config{Enabled: true}, slog.Default())
	exporter.entClient = client

	recentTs := now.Add(-time.Hour)
	if err := exporter.pushLogs(ctx, workflowRunLogAt(recentTs, "recent-run")); err != nil {
		t.Fatalf("push logs: %v", err)
	}

	count, err := client.AppRunnerLog.Query().Count(ctx)
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("recent row count = %d, want 1", count)
	}
}
