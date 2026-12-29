package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/attribute"

	"github.com/langgenius/dify-enterprise/pkg/otel/difyid"
)

const eventNameNodeExecution = "dify.node.execution"

// A stdout record has no OTel envelope to carry the correlation ids, so they
// travel as ordinary fields.
const (
	attrLogTraceID  = "trace_id"
	attrLogSpanID   = "span_id"
	attrLogTenantID = "tenant_id"
	attrLogUserID   = "user_id"
)

const (
	attrNodeExecutionID = "dify.node.execution_id"
	attrNodeID          = "dify.node.id"
	attrNodeType        = "dify.node.type"
	attrNodeTitle       = "dify.node.title"
	attrNodeIndex       = "dify.node.index"
	attrNodeStatus      = "dify.node.status"
	attrNodeError       = "dify.node.error"
	attrNodeElapsedTime = "dify.node.elapsed_time"
	attrNodeInvokedBy   = "dify.node.invoked_by"

	attrNodePredecessorNodeID = "dify.node.predecessor_node_id"
	attrNodeIterationID       = "dify.node.iteration_id"
	attrNodeIterationIndex    = "dify.node.iteration_index"
	attrNodeLoopID            = "dify.node.loop_id"
	attrNodeLoopIndex         = "dify.node.loop_index"
	attrNodeParallelID        = "dify.node.parallel_id"

	attrNodeModelMode               = "dify.node.model_mode"
	attrNodeCompletionStartUnixNano = "dify.node.completion_start_unix_nano"
	attrNodeTotalPrice              = "dify.node.total_price"
	attrNodeCurrency                = "dify.node.currency"
	attrPluginName                  = "dify.plugin.name"

	attrNodeInputs      = "dify.node.inputs"
	attrNodeOutputs     = "dify.node.outputs"
	attrNodeProcessData = "dify.node.process_data"
)

const (
	attrGenAIModel        = "gen_ai.request.model"
	attrGenAIProvider     = "gen_ai.provider.name"
	attrGenAIInputTokens  = "gen_ai.usage.input_tokens"
	attrGenAIOutputTokens = "gen_ai.usage.output_tokens"
	attrGenAIFramework    = "gen_ai.framework"
	attrGenAISpanKind     = "gen_ai.span.kind"
	attrGenAIPrompt       = "gen_ai.prompt"
	attrGenAICompletion   = "gen_ai.completion"
	attrGenAIFinishReason = "gen_ai.response.finish_reason"
	attrGenAIToolName     = "gen_ai.tool.name"

	genAIFrameworkDify = "dify"
)

type NodeExecutionEvent struct {
	RunID      string
	TraceRunID string
	NodeExecID string
	NodeID     string
	NodeType   string
	NodeTitle  string
	NodeIndex  int
	Status     string
	Failed     bool
	Error      string

	StartUnixNano           int64
	EndUnixNano             int64
	CompletionStartUnixNano int64

	Model        string
	Provider     string
	ModelMode    string
	ToolName     string
	PluginName   string
	FinishReason string

	HasUsage         bool
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int

	TotalPrice string
	Currency   string

	PredecessorNodeID string

	IterationID    string
	IterationIndex *int
	LoopID         string
	LoopIndex      *int
	ParallelID     string

	AppID, AppName, TenantID, WorkspaceName         string
	RevisionID, EnvironmentID, DeploymentID, UserID string
	WorkflowID, DifyTraceID                         string
	ConversationID, MessageID, InvokedBy            string
	InvokeFrom                                      string

	IncludeContent               bool
	Prompt, Completion           string
	Inputs, Outputs, ProcessData map[string]any
}

// The companion log carries the detail the span omits (inputs, outputs, prompts)
// and goes to stdout rather than over OTLP: the collector's only log exporter
// writes the run-level interaction table, which node rows must not enter.
func (s OTelSink) EmitNodeExecutionEvent(ctx context.Context, ev NodeExecutionEvent) error {
	tid, sid, err := difyid.ChildSpanContext(ev.TraceRunID, ev.NodeExecID)
	if err != nil {
		return fmt.Errorf("%w: node execution span context: %w", errDropped, err)
	}

	spanAttrs := nodeExecutionSpanAttributes(ev)
	emitNodeExecutionSpan(ctx, ev, spanAttrs, sid)

	attrs := make([]slog.Attr, 0, len(spanAttrs)+16)
	attrs = append(attrs,
		slog.String(attrEventName, eventNameNodeExecution),
		slog.String(attrLogTraceID, tid.String()),
		slog.String(attrLogSpanID, sid.String()),
		slog.String(attrLogTenantID, ev.TenantID),
		slog.String(attrLogUserID, ev.UserID),
		slog.String(attrEventSignal, signalSpanDetail),
		slog.String(attrGenAIFramework, genAIFrameworkDify),
		slog.String(attrGenAISpanKind, nodeSpanKind(ev.NodeType)),
	)
	attrs = append(attrs, slogAttributes(spanAttrs)...)

	if ev.InvokeFrom != "" {
		attrs = append(attrs, slog.String(attrInvokeFrom, ev.InvokeFrom))
	}
	attrs = append(attrs,
		slog.String(attrAppName, ev.AppName),
		slog.String(attrWorkspaceName, ev.WorkspaceName),
	)
	if ev.IterationIndex != nil {
		attrs = append(attrs, slog.Int(attrNodeIterationIndex, *ev.IterationIndex))
	}
	if ev.LoopIndex != nil {
		attrs = append(attrs, slog.Int(attrNodeLoopIndex, *ev.LoopIndex))
	}
	if ev.ModelMode != "" {
		attrs = append(attrs, slog.String(attrNodeModelMode, ev.ModelMode))
	}
	if ev.FinishReason != "" {
		attrs = append(attrs, slog.String(attrGenAIFinishReason, ev.FinishReason))
	}
	if ev.CompletionStartUnixNano != 0 {
		attrs = append(attrs, slog.Int64(attrNodeCompletionStartUnixNano, ev.CompletionStartUnixNano))
	}
	if ev.TotalPrice != "" {
		attrs = append(attrs, slog.String(attrNodeTotalPrice, ev.TotalPrice))
	}
	if ev.Currency != "" {
		attrs = append(attrs, slog.String(attrNodeCurrency, ev.Currency))
	}
	if ev.ToolName != "" {
		attrs = append(attrs, slog.String(attrGenAIToolName, ev.ToolName))
	}
	if ev.PluginName != "" {
		attrs = append(attrs, slog.String(attrPluginName, ev.PluginName))
	}
	attrs = append(attrs, nodeContentAttributes(ev)...)

	if s.LogsStdoutEnabled {
		slog.LogAttrs(ctx, nodeLogLevel(ev.Failed), "telemetry.span_detail", attrs...)
	}
	return nil
}

func nodeLogLevel(failed bool) slog.Level {
	if failed {
		return slog.LevelError
	}
	return slog.LevelInfo
}

func nodeContentAttributes(ev NodeExecutionEvent) []slog.Attr {
	fields := []struct {
		key     string
		content string
	}{
		{attrGenAIPrompt, ev.Prompt},
		{attrGenAICompletion, ev.Completion},
		{attrNodeInputs, mapToJSON(ev.Inputs)},
		{attrNodeOutputs, mapToJSON(ev.Outputs)},
		{attrNodeProcessData, mapToJSON(ev.ProcessData)},
	}
	ref := fmt.Sprintf("ref:node_execution_id=%s", ev.NodeExecID)
	out := make([]slog.Attr, 0, len(fields))
	for _, f := range fields {
		if s, ok := contentOrRef(f.content, ref, ev.IncludeContent); ok {
			out = append(out, slog.String(f.key, s))
		}
	}
	return out
}

func nodeExecutionSpanAttributes(ev NodeExecutionEvent) []attribute.KeyValue {
	attrs := []attribute.KeyValue{
		attribute.String(attrDifyTraceID, resolvedDifyTraceID(ev.DifyTraceID, ev.RunID)),
		attribute.String(attrTenantID, ev.TenantID),
		attribute.String(attrAppID, ev.AppID),
		attribute.String(attrWorkflowID, ev.WorkflowID),
		attribute.String(attrWorkflowRunID, ev.RunID),
		attribute.String(attrNodeExecutionID, ev.NodeExecID),
		attribute.String(attrNodeID, ev.NodeID),
		attribute.String(attrNodeType, ev.NodeType),
		attribute.Int(attrNodeIndex, ev.NodeIndex),
		attribute.String(attrNodeStatus, ev.Status),
		attribute.String(attrNodeInvokedBy, ev.InvokedBy),
		attribute.String(attrGenAIUserID, ev.UserID),
		attribute.String(attrRevisionID, ev.RevisionID),
		attribute.String(attrEnvironmentID, ev.EnvironmentID),
		attribute.String(attrDeploymentID, ev.DeploymentID),
	}
	if ev.ConversationID != "" {
		attrs = append(attrs,
			attribute.String(attrConversationID, ev.ConversationID),
			attribute.String(attrMessageID, ev.MessageID),
		)
	}
	if ev.NodeTitle != "" {
		attrs = append(attrs, attribute.String(attrNodeTitle, ev.NodeTitle))
	}
	if ev.Error != "" {
		attrs = append(attrs, attribute.String(attrNodeError, ev.Error))
	}
	if elapsed, ok := nodeElapsedSeconds(ev); ok {
		attrs = append(attrs, attribute.Float64(attrNodeElapsedTime, elapsed))
	}
	if ev.PredecessorNodeID != "" {
		attrs = append(attrs, attribute.String(attrNodePredecessorNodeID, ev.PredecessorNodeID))
	}
	if ev.IterationID != "" {
		attrs = append(attrs, attribute.String(attrNodeIterationID, ev.IterationID))
	}
	if ev.LoopID != "" {
		attrs = append(attrs, attribute.String(attrNodeLoopID, ev.LoopID))
	}
	if ev.ParallelID != "" {
		attrs = append(attrs, attribute.String(attrNodeParallelID, ev.ParallelID))
	}
	if ev.Model != "" {
		attrs = append(attrs, attribute.String(attrGenAIModel, ev.Model))
	}
	if ev.Provider != "" {
		attrs = append(attrs, attribute.String(attrGenAIProvider, ev.Provider))
	}
	if ev.HasUsage {
		attrs = append(attrs,
			attribute.Int(attrGenAIInputTokens, ev.PromptTokens),
			attribute.Int(attrGenAIOutputTokens, ev.CompletionTokens),
			attribute.Int(attrGenAITotalTokens, ev.TotalTokens),
		)
	}
	return attrs
}

func nodeElapsedSeconds(ev NodeExecutionEvent) (float64, bool) {
	if ev.StartUnixNano <= 0 || ev.EndUnixNano < ev.StartUnixNano {
		return 0, false
	}
	return float64(ev.EndUnixNano-ev.StartUnixNano) / float64(time.Second), true
}

func nodeSpanKind(nodeType string) string {
	switch nodeType {
	case "llm", "agent":
		return "LLM"
	case "knowledge-retrieval":
		return "RETRIEVER"
	case "tool":
		return "TOOL"
	default:
		return "TASK"
	}
}
