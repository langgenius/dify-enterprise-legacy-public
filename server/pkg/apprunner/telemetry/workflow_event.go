package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/log/global"
	"go.opentelemetry.io/otel/trace"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy/runtimeidentity"
	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

const (
	loggerScope = "github.com/langgenius/dify-enterprise/pkg/app-runner"
	tracerScope = loggerScope

	eventNameWorkflowRun = "dify.workflow.run"
)

const (
	attrEventSignal         = "dify.event.signal"
	attrEventName           = "dify.event.name"
	attrDifyRunner          = "dify.runner"
	attrDifyTraceID         = "dify.trace_id"
	attrTenantID            = "dify.tenant_id"
	attrAppID               = "dify.app_id"
	attrAppName             = "dify.app.name"
	attrWorkspaceName       = "dify.workspace.name"
	attrWorkflowID          = "dify.workflow.id"
	attrWorkflowRunID       = "dify.workflow.run_id"
	attrParentWorkflowRunID = "dify.parent.workflow.run_id"
	attrParentAppID         = "dify.parent.app.id"
	attrParentTraceID       = "dify.parent.trace_id"
	attrParentNodeExecID    = "dify.parent.node.execution_id"
	attrWorkflowVersion     = "dify.workflow.version"
	attrInvokeFrom          = "dify.invoke_from"
	attrInvokedBy           = "dify.invoked_by"
	attrCreatedByRole       = "dify.workflow.created_by_role"
	attrGenAIUserID         = "gen_ai.user.id"
	attrGenAITotalTokens    = "gen_ai.usage.total_tokens"

	attrRevisionID     = "apprunner.revision_id"
	attrEnvironmentID  = "apprunner.environment_id"
	attrDeploymentID   = "apprunner.deployment_id"
	attrConversationID = "dify.conversation.id"
	attrMessageID      = "dify.message.id"
)

const (
	attrWorkflowStatus      = "dify.workflow.status"
	attrWorkflowElapsedTime = "dify.workflow.elapsed_time"
	attrWorkflowTotalSteps  = "dify.workflow.total_steps"
	attrWorkflowError       = "dify.workflow.error"
	attrResponseMode        = "dify.response_mode"
	attrWorkflowInputs      = "dify.workflow.inputs"
	attrWorkflowOutputs     = "dify.workflow.outputs"
	attrWorkflowQuery       = "dify.workflow.query"
)

const (
	signalSpanDetail = "span_detail"
	runnerAppRunner  = "apprunner"
)

type WorkflowRunEvent struct {
	RunID, WorkflowID, Status string
	TraceRunID                string
	ParentNodeExecutionID     string
	ParentWorkflowRunID       string
	ParentAppID               string
	WorkflowVersion           string
	Failed                    bool
	DurationSeconds           float64
	TotalSteps, TotalTokens   int
	PromptTokens              int
	CompletionTokens          int
	// Zero means the worker never reported a terminal, and the emitter reconstructs
	// the boundaries from the duration instead.
	CreatedAtUnix, FinishedAtUnix           int64
	AppID, AppName, TenantID, WorkspaceName string
	RevisionID, EnvironmentID, DeploymentID string
	ResponseMode                            string
	CreatedBy, DifyTraceID                  string
	// ConversationID and MessageID are empty for a workflow run: only a chat
	// turn has a conversation to be part of.
	ConversationID, MessageID string
	CreatedByRole             CreatedByRole
	InvokedBy                 string
	InvokeFrom                runtimeidentity.InvokeFrom

	IncludeContent  bool
	Inputs, Outputs map[string]any
	Query           string
	Error           any
}

func (s OTelSink) EmitWorkflowRunEvent(ctx context.Context, ev WorkflowRunEvent) error {
	if ev.TraceRunID == "" {
		return fmt.Errorf("telemetry: workflow trace run id is required")
	}
	if ev.CreatedBy == "" {
		return fmt.Errorf("telemetry: workflow run created_by is required")
	}
	if !ev.CreatedByRole.Valid() {
		return fmt.Errorf("telemetry: invalid workflow run created_by_role %q", ev.CreatedByRole)
	}
	if !ev.InvokeFrom.Valid() {
		return fmt.Errorf("telemetry: invalid workflow run invoke_from %q", ev.InvokeFrom)
	}
	if strings.TrimSpace(ev.WorkflowVersion) == "" {
		return fmt.Errorf("telemetry: workflow version is required")
	}

	start, end := runBoundaries(ev)
	spanAttrs := workflowRunSpanAttributes(ev)

	emitWorkflowRunSpan(ctx, ev, spanAttrs, start, end)

	var traceID, spanID string
	if tid, sid, err := difyid.ChildSpanContext(ev.TraceRunID, ev.RunID); err == nil {
		traceID = tid.String()
		spanID = sid.String()
		ctx = trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{
			TraceID:    tid,
			SpanID:     sid,
			TraceFlags: trace.FlagsSampled,
		}))
	}

	var rec log.Record
	rec.SetTimestamp(start)
	rec.SetObservedTimestamp(end)
	rec.SetEventName(eventNameWorkflowRun)
	rec.SetSeverity(workflowSeverity(ev.Failed))
	rec.AddAttributes(logAttributes(spanAttrs)...)
	rec.AddAttributes(
		attribute.String(attrEventName, eventNameWorkflowRun),
		attribute.String(attrEventSignal, signalSpanDetail),
		attribute.String(attrDifyRunner, runnerAppRunner),
		attribute.String(attrAppName, ev.AppName),
		attribute.String(attrWorkspaceName, ev.WorkspaceName),
		attribute.Int(attrWorkflowTotalSteps, ev.TotalSteps),
		attribute.String(attrWorkflowVersion, ev.WorkflowVersion),
		attribute.String(attrResponseMode, ev.ResponseMode),
	)

	ref := fmt.Sprintf("ref:workflow_run_id=%s", ev.RunID)
	if s, ok := contentOrRef(mapToJSON(ev.Inputs), ref, ev.IncludeContent); ok {
		rec.AddAttributes(attribute.String(attrWorkflowInputs, s))
	}
	if s, ok := contentOrRef(mapToJSON(ev.Outputs), ref, ev.IncludeContent); ok {
		rec.AddAttributes(attribute.String(attrWorkflowOutputs, s))
	}
	if s, ok := contentOrRef(ev.Query, ref, ev.IncludeContent); ok {
		rec.AddAttributes(attribute.String(attrWorkflowQuery, s))
	}

	global.GetLoggerProvider().Logger(loggerScope).Emit(ctx, rec)
	if s.LogsStdoutEnabled {
		attrs := append([]slog.Attr{
			slog.String(attrEventName, eventNameWorkflowRun),
			slog.String(attrEventSignal, signalSpanDetail),
			slog.String(attrLogTraceID, traceID),
			slog.String(attrLogSpanID, spanID),
			slog.String(attrLogTenantID, ev.TenantID),
			slog.String(attrLogUserID, ev.CreatedBy),
		}, slogAttributes(spanAttrs)...)
		attrs = append(attrs,
			slog.String(attrAppName, ev.AppName),
			slog.String(attrWorkspaceName, ev.WorkspaceName),
			slog.Int(attrWorkflowTotalSteps, ev.TotalSteps),
			slog.String(attrWorkflowVersion, ev.WorkflowVersion),
			slog.String(attrResponseMode, ev.ResponseMode),
		)
		if content, ok := contentOrRef(mapToJSON(ev.Inputs), ref, ev.IncludeContent); ok {
			attrs = append(attrs, slog.String(attrWorkflowInputs, content))
		}
		if content, ok := contentOrRef(mapToJSON(ev.Outputs), ref, ev.IncludeContent); ok {
			attrs = append(attrs, slog.String(attrWorkflowOutputs, content))
		}
		if content, ok := contentOrRef(ev.Query, ref, ev.IncludeContent); ok {
			attrs = append(attrs, slog.String(attrWorkflowQuery, content))
		}
		slog.LogAttrs(ctx, nodeLogLevel(ev.Failed), "telemetry.span_detail", attrs...)
	}
	return nil
}

func workflowRunSpanAttributes(ev WorkflowRunEvent) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		attribute.String(attrDifyTraceID, resolvedDifyTraceID(ev.DifyTraceID, ev.RunID)),
		attribute.String(attrTenantID, ev.TenantID),
		attribute.String(attrAppID, ev.AppID),
		attribute.String(attrWorkflowID, ev.WorkflowID),
		attribute.String(attrWorkflowRunID, ev.RunID),
		attribute.String(attrWorkflowStatus, ev.Status),
		attribute.Float64(attrWorkflowElapsedTime, ev.DurationSeconds),
		attribute.Int(attrGenAIInputTokens, ev.PromptTokens),
		attribute.Int(attrGenAIOutputTokens, ev.CompletionTokens),
		attribute.Int64(attrGenAITotalTokens, int64(ev.TotalTokens)),
		attribute.String(attrGenAIUserID, ev.CreatedBy),
		attribute.String(attrInvokedBy, ev.InvokedBy),
		attribute.String(attrCreatedByRole, string(ev.CreatedByRole)),
		attribute.String(attrRevisionID, ev.RevisionID),
		attribute.String(attrEnvironmentID, ev.EnvironmentID),
		attribute.String(attrDeploymentID, ev.DeploymentID),
	}
	attrs = append(attrs, attribute.String(attrInvokeFrom, string(ev.InvokeFrom)))
	if ev.ParentWorkflowRunID != "" {
		attrs = append(attrs,
			attribute.String(attrParentWorkflowRunID, ev.ParentWorkflowRunID),
			attribute.String(attrParentAppID, ev.ParentAppID),
			attribute.String(attrParentTraceID, ev.TraceRunID),
			attribute.String(attrParentNodeExecID, ev.ParentNodeExecutionID),
		)
	}
	if ev.ConversationID != "" {
		attrs = append(attrs,
			attribute.String(attrConversationID, ev.ConversationID),
			attribute.String(attrMessageID, ev.MessageID),
		)
	}
	attrs = append(attrs, attribute.String(attrWorkflowError, errToString(ev.Error)))
	return attrs
}

func resolvedDifyTraceID(traceID, workflowRunID string) string {
	if traceID != "" {
		return traceID
	}
	return workflowRunID
}

// With content disabled the attribute still ships, carrying a pointer back to the
// record that holds the payload instead of the payload itself.
func contentOrRef(content, ref string, includeContent bool) (string, bool) {
	if !includeContent {
		return ref, true
	}
	if content == "" {
		return "", false
	}
	return content, true
}

// runBoundaries prefers the engine's own start and finish: a run that queued, or
// an emission delayed behind the worker channel, makes "now minus duration" drift
// away from the real start. A run with no reported terminal falls back to it.
func runBoundaries(ev WorkflowRunEvent) (start, end time.Time) {
	if ev.CreatedAtUnix > 0 && ev.FinishedAtUnix > 0 {
		return time.Unix(ev.CreatedAtUnix, 0).UTC(), time.Unix(ev.FinishedAtUnix, 0).UTC()
	}
	end = time.Now()
	return end.Add(-time.Duration(ev.DurationSeconds * float64(time.Second))), end
}

func workflowSeverity(failed bool) log.Severity {
	if failed {
		return log.SeverityError
	}
	return log.SeverityInfo
}

func mapToJSON(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

func errToString(e any) string {
	switch v := e.(type) {
	case nil:
		return ""
	case string:
		return v
	case *string:
		if v == nil {
			return ""
		}
		return *v
	case error:
		return v.Error()
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}
